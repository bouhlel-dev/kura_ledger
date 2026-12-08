// Package service implements Kura's money operations on top of the ledger.
//
// Every method takes a store.Repo: handlers pass a transaction for mutations
// (so the effect and the idempotency record commit together) and the pool for
// reads. Validation happens here so that store errors are only a safety net,
// which keeps error messages precise and fully localisable.
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/money"
	"github.com/kura-project/kura/api/internal/store"
)

// Account types accepted by CreateAccount.
var accountTypes = map[string]bool{
	"ASSET": true, "LIABILITY": true, "EQUITY": true, "REVENUE": true, "EXPENSE": true,
}

// Service holds Kura's business operations. It is stateless apart from its clock.
type Service struct {
	now func() time.Time
}

// New returns a Service.
func New() *Service { return &Service{now: time.Now} }

// Balance is a derived account balance. HoldsMinorUnits is the money reserved
// by open holds, so AvailableMinorUnits is what the account can actually spend.
type Balance struct {
	AccountID       string
	Currency        string
	MinorUnits      int64
	HoldsMinorUnits int64
}

// AvailableMinorUnits is the derived balance minus the funds reserved by open
// holds. It is the number the overdraft check uses.
func (b Balance) AvailableMinorUnits() int64 { return b.MinorUnits - b.HoldsMinorUnits }

// Formatted renders the balance using the currency's exponent.
func (b Balance) Formatted() string {
	c, err := money.Lookup(b.Currency)
	if err != nil {
		return fmt.Sprintf("%d", b.MinorUnits)
	}
	return c.Format(b.MinorUnits)
}

// AvailableFormatted renders the available balance using the currency's
// exponent.
func (b Balance) AvailableFormatted() string {
	c, err := money.Lookup(b.Currency)
	if err != nil {
		return fmt.Sprintf("%d", b.AvailableMinorUnits())
	}
	return c.Format(b.AvailableMinorUnits())
}

// CreateAccountRequest creates one account.
type CreateAccountRequest struct {
	AccountID     string // optional client-supplied id (AIP-133)
	Type          string
	Currency      string
	OwnerID       string
	AllowNegative bool
	Actor         string
	RequestID     string
}

// CreateAccount opens an account in a single currency.
func (s *Service) CreateAccount(ctx context.Context, q store.Repo, req CreateAccountRequest) (*store.Account, error) {
	if req.Type == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "type")
	}
	if !accountTypes[req.Type] {
		return nil, aip.New(aip.CodeInvalidArgument, "INVALID_FIELD_VALUE", "type", req.Type)
	}
	if req.Currency == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "currencyCode")
	}
	cur, err := money.Lookup(req.Currency)
	if err != nil {
		return nil, aip.New(aip.CodeInvalidArgument, "UNKNOWN_CURRENCY", req.Currency)
	}

	accountID, err := resourceID(req.AccountID, "acct", "accountId")
	if err != nil {
		return nil, err
	}

	account := &store.Account{
		ID:            accountID,
		Type:          req.Type,
		Currency:      cur.Code,
		AllowNegative: req.AllowNegative,
	}
	if req.OwnerID != "" {
		account.OwnerID = &req.OwnerID
	}
	if err := q.CreateAccount(ctx, account); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, aip.New(aip.CodeAlreadyExists, "DUPLICATE_ACCOUNT", accountID)
		}
		return nil, internal(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "accounts.create", "accounts/"+accountID, req.RequestID, nil,
		map[string]any{"type": account.Type, "currency": account.Currency, "ownerId": req.OwnerID})
	if err := s.emit(ctx, q, "account", accountID, store.EventAccountCreated, map[string]any{
		"accountId": accountID, "type": account.Type, "currency": account.Currency,
		"ownerId": req.OwnerID, "requestId": req.RequestID,
	}); err != nil {
		return nil, err
	}
	return account, nil
}

// GetAccount returns one account.
func (s *Service) GetAccount(ctx context.Context, q store.Repo, accountID string) (*store.Account, error) {
	a, err := q.GetAccount(ctx, accountID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "ACCOUNT_NOT_FOUND", accountID)
		}
		return nil, internal(ctx, err)
	}
	return a, nil
}

// ListAccounts returns one page of accounts together with the next page token.
func (s *Service) ListAccounts(ctx context.Context, q store.Repo, where string, args []any, page aip.Page) ([]*store.Account, string, error) {
	rows, err := q.ListAccounts(ctx, where, args, page.After, page.Size)
	if err != nil {
		return nil, "", internal(ctx, err)
	}
	token := ""
	if len(rows) > page.Size {
		rows, token = rows[:page.Size], aip.EncodeToken(rows[page.Size-1].ID)
	}
	return rows, token, nil
}

// Balances returns the derived balances of the given accounts.
func (s *Service) Balances(ctx context.Context, q store.Repo, ids []string) (map[string]int64, error) {
	balances, err := q.BalancesFor(ctx, ids)
	if err != nil {
		return nil, internal(ctx, err)
	}
	return balances, nil
}

// GetBalance returns one account's derived balance, the funds reserved by open
// holds, and therefore the spendable amount.
func (s *Service) GetBalance(ctx context.Context, q store.Repo, accountID string) (*Balance, error) {
	a, err := s.GetAccount(ctx, q, accountID)
	if err != nil {
		return nil, err
	}
	balances, err := q.BalancesFor(ctx, []string{accountID})
	if err != nil {
		return nil, internal(ctx, err)
	}
	held, err := q.HoldsHeldFor(ctx, []string{accountID})
	if err != nil {
		return nil, internal(ctx, err)
	}
	return &Balance{
		AccountID:       accountID,
		Currency:        a.Currency,
		MinorUnits:      balances[accountID],
		HoldsMinorUnits: held[accountID],
	}, nil
}

// SetAccountStatusRequest freezes, unfreezes or closes an account.
type SetAccountStatusRequest struct {
	AccountID string
	Status    string // FROZEN, ACTIVE (unfreeze) or CLOSED
	ETag      int64
	Actor     string
	RequestID string
}

// SetAccountStatus applies an optimistic-concurrency status change. Closing an
// account that still holds a balance is refused.
func (s *Service) SetAccountStatus(ctx context.Context, q store.Repo, req SetAccountStatusRequest) (*store.Account, error) {
	if req.ETag <= 0 {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "etag")
	}
	current, err := s.GetAccount(ctx, q, req.AccountID)
	if err != nil {
		return nil, err
	}
	if req.Status == "CLOSED" {
		balances, err := q.BalancesFor(ctx, []string{req.AccountID})
		if err != nil {
			return nil, internal(ctx, err)
		}
		if bal := balances[req.AccountID]; bal != 0 {
			formatted := money.MustLookup(current.Currency).Format(bal)
			return nil, aip.New(aip.CodeFailedPrecondition, "ACCOUNT_NOT_EMPTY",
				req.AccountID, formatted, current.Currency)
		}
	}

	updated, err := q.UpdateAccountStatus(ctx, req.AccountID, req.Status, req.ETag)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrVersionMismatch):
			return nil, aip.New(aip.CodeAborted, "INVALID_FIELD_VALUE", "etag", "stale etag; re-read the account").
				WithMeta("current_etag", fmt.Sprint(current.ETag))
		case errors.Is(err, store.ErrNotFound):
			return nil, aip.New(aip.CodeNotFound, "ACCOUNT_NOT_FOUND", req.AccountID)
		default:
			return nil, internal(ctx, err)
		}
	}
	s.audit(ctx, q, req.Actor, "accounts.status", "accounts/"+req.AccountID, req.RequestID,
		map[string]any{"status": current.Status, "etag": current.ETag},
		map[string]any{"status": updated.Status, "etag": updated.ETag})
	if err := s.emit(ctx, q, "account", req.AccountID, store.EventAccountStatus, map[string]any{
		"accountId": req.AccountID, "status": updated.Status,
		"etag": strconv.FormatInt(updated.ETag, 10), "requestId": req.RequestID,
	}); err != nil {
		return nil, err
	}
	return updated, nil
}

// GetJournal returns a journal and its entries, which is what the dashboard's
// double-entry detail view renders.
func (s *Service) GetJournal(ctx context.Context, q store.Repo, journalID string) (*store.Journal, []store.Entry, error) {
	j, err := q.GetJournal(ctx, journalID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, aip.New(aip.CodeNotFound, "JOURNAL_NOT_FOUND", journalID)
		}
		return nil, nil, internal(ctx, err)
	}
	entries, err := q.ListEntries(ctx, journalID)
	if err != nil {
		return nil, nil, internal(ctx, err)
	}
	return j, entries, nil
}

// GetTransfer returns one transfer.
func (s *Service) GetTransfer(ctx context.Context, q store.Repo, transferID string) (*store.Transfer, error) {
	t, err := q.GetTransfer(ctx, transferID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "TRANSFER_NOT_FOUND", transferID)
		}
		return nil, internal(ctx, err)
	}
	return t, nil
}

// ListTransfers returns one page of transfers.
func (s *Service) ListTransfers(ctx context.Context, q store.Repo, where string, args []any, page aip.Page) ([]*store.Transfer, string, error) {
	rows, err := q.ListTransfers(ctx, where, args, page.After, page.Size)
	if err != nil {
		return nil, "", internal(ctx, err)
	}
	token := ""
	if len(rows) > page.Size {
		rows, token = rows[:page.Size], aip.EncodeToken(rows[page.Size-1].ID)
	}
	return rows, token, nil
}

// cashAccount is the Kura-owned settlement account for a currency. Deposits and
// withdrawals move money between a customer wallet and this account, whose id
// matches the chart of accounts in the seed data.
func cashAccount(currency string) string {
	return "kura-cash-" + strings.ToLower(currency)
}

// TransferRequest moves money between two accounts in the same currency.
type TransferRequest struct {
	TransferID    string // optional client-supplied id (AIP-133)
	SourceID      string
	DestinationID string
	AmountMinor   int64
	Currency      string
	Actor         string
	RequestID     string
}

// Transfer posts an internal transfer between two accounts denominated in the
// same currency. The journal and the transfer are written in the caller's
// transaction, so the idempotency middleware can commit them together with the
// idempotency record. Cross-currency transfers (FX) are a separate operation.
func (s *Service) Transfer(ctx context.Context, q store.Repo, req TransferRequest) (*store.Transfer, error) {
	if req.SourceID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "sourceId")
	}
	if req.DestinationID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "destinationId")
	}
	if req.SourceID == req.DestinationID {
		return nil, aip.New(aip.CodeInvalidArgument, "INVALID_FIELD_VALUE", "destinationId",
			"must differ from sourceId")
	}
	if req.AmountMinor <= 0 {
		return nil, aip.New(aip.CodeInvalidArgument, "AMOUNT_NOT_POSITIVE")
	}
	cur, err := money.Lookup(req.Currency)
	if err != nil {
		return nil, aip.New(aip.CodeInvalidArgument, "UNKNOWN_CURRENCY", req.Currency)
	}
	transferID, err := resourceID(req.TransferID, "tr", "transferId")
	if err != nil {
		return nil, err
	}
	journalID := id.New("jr")

	t := &store.Transfer{
		ID:            transferID,
		Kind:          "INTERNAL",
		Status:        "COMPLETED",
		SourceID:      &req.SourceID,
		DestinationID: &req.DestinationID,
		AmountMinor:   req.AmountMinor,
		Currency:      cur.Code,
		JournalID:     &journalID,
		RequestID:     req.RequestID,
	}
	journal := &store.JournalPost{
		ID:        journalID,
		Kind:      "TRANSFER",
		Currency:  cur.Code,
		RequestID: req.RequestID,
		Entries: []store.PostEntry{
			{AccountID: req.SourceID, Direction: "DEBIT", Amount: req.AmountMinor},
			{AccountID: req.DestinationID, Direction: "CREDIT", Amount: req.AmountMinor},
		},
	}
	if err := q.PostJournal(ctx, journal); err != nil {
		return nil, translate(ctx, err)
	}
	if err := q.CreateTransfer(ctx, t); err != nil {
		return nil, translate(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "transfers.create", "transfers/"+t.ID, req.RequestID, nil,
		map[string]any{"kind": t.Kind, "sourceId": req.SourceID, "destinationId": req.DestinationID,
			"amountMinor": req.AmountMinor, "currency": cur.Code})
	if err := s.emit(ctx, q, "transfer", t.ID, store.EventTransferCompleted, transferEventData(t)); err != nil {
		return nil, err
	}
	return t, nil
}

// SettlementRequest funds a wallet from, or drains it to, Kura's cash account.
type SettlementRequest struct {
	AccountID   string
	AmountMinor int64
	Currency    string // optional; when set it must match the account's currency
	Actor       string
	RequestID   string
}

// Deposit credits a customer wallet from Kura's cash account: the cash account
// (an asset) is debited while the wallet (a liability) is credited.
func (s *Service) Deposit(ctx context.Context, q store.Repo, req SettlementRequest) (*store.Transfer, error) {
	return s.settle(ctx, q, req, "DEPOSIT")
}

// Withdraw debits a customer wallet into Kura's cash account.
func (s *Service) Withdraw(ctx context.Context, q store.Repo, req SettlementRequest) (*store.Transfer, error) {
	return s.settle(ctx, q, req, "WITHDRAWAL")
}

func (s *Service) settle(ctx context.Context, q store.Repo, req SettlementRequest, kind string) (*store.Transfer, error) {
	if req.AccountID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "accountId")
	}
	if req.AmountMinor <= 0 {
		return nil, aip.New(aip.CodeInvalidArgument, "AMOUNT_NOT_POSITIVE")
	}
	account, err := s.GetAccount(ctx, q, req.AccountID)
	if err != nil {
		return nil, err
	}
	if req.Currency != "" {
		cur, err := money.Lookup(req.Currency)
		if err != nil {
			return nil, aip.New(aip.CodeInvalidArgument, "UNKNOWN_CURRENCY", req.Currency)
		}
		if cur.Code != account.Currency {
			return nil, aip.New(aip.CodeFailedPrecondition, "CURRENCY_MISMATCH",
				account.ID, account.Currency, cur.Code).WithMeta("account_id", account.ID)
		}
	}

	cash := cashAccount(account.Currency)
	journalID := id.New("jr")
	transferID := id.New("tr")

	var sourceID, destinationID string
	var entries []store.PostEntry
	if kind == "DEPOSIT" {
		sourceID, destinationID = cash, account.ID
		entries = []store.PostEntry{
			{AccountID: cash, Direction: "DEBIT", Amount: req.AmountMinor},
			{AccountID: account.ID, Direction: "CREDIT", Amount: req.AmountMinor},
		}
	} else {
		sourceID, destinationID = account.ID, cash
		entries = []store.PostEntry{
			{AccountID: account.ID, Direction: "DEBIT", Amount: req.AmountMinor},
			{AccountID: cash, Direction: "CREDIT", Amount: req.AmountMinor},
		}
	}

	t := &store.Transfer{
		ID:            transferID,
		Kind:          kind,
		Status:        "COMPLETED",
		SourceID:      &sourceID,
		DestinationID: &destinationID,
		AmountMinor:   req.AmountMinor,
		Currency:      account.Currency,
		JournalID:     &journalID,
		RequestID:     req.RequestID,
	}
	if err := q.PostJournal(ctx, &store.JournalPost{
		ID: journalID, Kind: kind, Currency: account.Currency, RequestID: req.RequestID, Entries: entries,
	}); err != nil {
		return nil, translate(ctx, err)
	}
	if err := q.CreateTransfer(ctx, t); err != nil {
		return nil, translate(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "transfers."+strings.ToLower(kind), "transfers/"+t.ID, req.RequestID, nil,
		map[string]any{"kind": kind, "accountId": account.ID, "amountMinor": req.AmountMinor,
			"currency": account.Currency})
	if err := s.emit(ctx, q, "transfer", t.ID, store.EventTransferCompleted, transferEventData(t)); err != nil {
		return nil, err
	}
	return t, nil
}

// resourceID validates an optional client-supplied resource id, or mints one
// with the given prefix when the field is empty.
func resourceID(supplied, prefix, field string) (string, error) {
	if supplied == "" {
		return id.New(prefix), nil
	}
	if !id.Valid(supplied) {
		return "", aip.New(aip.CodeInvalidArgument, "INVALID_FIELD_VALUE", field,
			"must match [a-z]([a-z0-9-]{0,61}[a-z0-9])?")
	}
	return supplied, nil
}

func (s *Service) audit(ctx context.Context, q store.Repo, actor, action, resource, requestID string, before, after any) {
	if actor == "" {
		actor = "anonymous"
	}
	// Audit failures must not fail the operation; the ledger is already durable.
	_ = q.InsertAudit(ctx, &store.AuditEntry{
		Actor: actor, Action: action, Resource: resource,
		RequestID: requestID, Before: before, After: after,
	})
}

func internal(ctx context.Context, err error) error {
	return aip.New(aip.CodeInternal, "INTERNAL", aip.RequestIDFrom(ctx)).WithCause(err)
}

// translate maps a persistence error onto the AIP error model. Anything not
// recognised becomes INTERNAL with the original error attached as a cause, so
// the client sees a stable message plus a request id while the log keeps detail.
func translate(ctx context.Context, err error) error {
	var aipErr *aip.Error
	if errors.As(err, &aipErr) {
		return err
	}

	var insufficient *store.InsufficientFundsError
	if errors.As(err, &insufficient) {
		cur := money.MustLookup(insufficient.Currency)
		return aip.New(aip.CodeFailedPrecondition, "INSUFFICIENT_FUNDS", insufficient.AccountID,
			cur.Format(insufficient.Balance), cur.Format(insufficient.Required)).
			WithMeta("account_id", insufficient.AccountID).
			WithMeta("currency", insufficient.Currency)
	}

	var frozen *store.FrozenError
	if errors.As(err, &frozen) {
		return aip.New(aip.CodeFailedPrecondition, "ACCOUNT_FROZEN", frozen.AccountID).
			WithMeta("account_id", frozen.AccountID).
			WithMeta("account_status", frozen.Status)
	}

	var mismatch *store.CurrencyMismatchError
	if errors.As(err, &mismatch) {
		return aip.New(aip.CodeFailedPrecondition, "CURRENCY_MISMATCH", mismatch.AccountID,
			mismatch.AccountCurrency, mismatch.EntryCurrency).
			WithMeta("account_id", mismatch.AccountID)
	}

	switch {
	case errors.Is(err, store.ErrNotFound):
		return aip.New(aip.CodeNotFound, "ACCOUNT_NOT_FOUND", "").WithCause(err)
	case errors.Is(err, store.ErrConflict):
		return aip.New(aip.CodeAlreadyExists, "DUPLICATE_ACCOUNT", "").WithCause(err)
	default:
		return internal(ctx, err)
	}
}
