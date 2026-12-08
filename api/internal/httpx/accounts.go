package httpx

import (
	"net/http"
	"strconv"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/service"
	"github.com/kura-project/kura/api/internal/store"
)

// accountFilterFields maps AIP-160 field names onto their SQL columns. Only
// fields listed here can be filtered, so a typo fails loudly.
var accountFilterFields = map[string]string{
	"type":         "type",
	"status":       "status",
	"currencyCode": "currency",
	"ownerId":      "owner_id",
}

// accountList is the list response envelope (AIP-132).
type accountList struct {
	Accounts      []accountView `json:"accounts"`
	NextPageToken string        `json:"nextPageToken,omitempty"`
}

// handleListAccounts serves GET /v1/accounts.
func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	page, err := aip.ParsePage(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filter, err := aip.ParseFilter(r.URL.Query().Get("filter"), accountFilterFields)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var args []any
	where := filter.WhereSQL(&args)

	rows, token, err := s.svc.ListAccounts(r.Context(), s.repo(r), where, args, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := accountList{Accounts: make([]accountView, 0, len(rows)), NextPageToken: token}
	for _, a := range rows {
		out.Accounts = append(out.Accounts, newAccountView(a))
	}
	s.writeJSON(w, r, http.StatusOK, out, readMask(r))
}

type createAccountBody struct {
	AccountID     string `json:"accountId"`
	Type          string `json:"type"`
	CurrencyCode  string `json:"currencyCode"`
	OwnerID       string `json:"ownerId"`
	AllowNegative bool   `json:"allowNegative"`
}

// handleCreateAccount serves POST /v1/accounts (AIP-133).
func (s *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	var body createAccountBody
	if err := decodeJSON(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	account, err := s.svc.CreateAccount(r.Context(), s.repo(r), service.CreateAccountRequest{
		AccountID:     body.AccountID,
		Type:          body.Type,
		Currency:      body.CurrencyCode,
		OwnerID:       body.OwnerID,
		AllowNegative: body.AllowNegative,
		Actor:         actor.id,
		RequestID:     aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "accounts/"+account.ID)
	s.writeJSON(w, r, http.StatusCreated, newAccountView(account), readMask(r))
}

// handleGetAccount serves GET /v1/accounts/{account} (AIP-131).
func (s *Server) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	account, err := s.svc.GetAccount(r.Context(), s.repo(r), r.PathValue("account"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newAccountView(account), readMask(r))
}

// handleGetBalance serves GET /v1/accounts/{account}/balance (AIP-156).
func (s *Server) handleGetBalance(w http.ResponseWriter, r *http.Request) {
	balance, err := s.svc.GetBalance(r.Context(), s.repo(r), r.PathValue("account"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newBalanceView(balance), readMask(r))
}

type amountBody struct {
	CurrencyCode string     `json:"currencyCode"`
	MinorUnits   minorUnits `json:"minorUnits"`
}

// handleAccountAction dispatches the AIP-136 custom methods that hang off an
// account: :deposit, :withdraw, :freeze, :unfreeze and :close.
func (s *Server) handleAccountAction(w http.ResponseWriter, r *http.Request) {
	accountID, verb := splitVerb(r.PathValue("account"))
	switch verb {
	case "deposit", "withdraw":
		s.handleSettlement(w, r, accountID, verb)
	case "freeze", "unfreeze", "close":
		s.handleSetStatus(w, r, accountID, verb)
	default:
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
	}
}

type settlementBody struct {
	Amount amountBody `json:"amount"`
}

// handleSettlement implements the :deposit and :withdraw custom methods, which
// move money between a wallet and Kura's cash account.
func (s *Server) handleSettlement(w http.ResponseWriter, r *http.Request, accountID, verb string) {
	var body settlementBody
	if err := decodeJSONOpt(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	req := service.SettlementRequest{
		AccountID:   accountID,
		AmountMinor: int64(body.Amount.MinorUnits),
		Currency:    body.Amount.CurrencyCode,
		Actor:       actor.id,
		RequestID:   aip.RequestIDFrom(r.Context()),
	}

	var (
		transfer *store.Transfer
		err      error
	)
	if verb == "deposit" {
		transfer, err = s.svc.Deposit(r.Context(), s.repo(r), req)
	} else {
		transfer, err = s.svc.Withdraw(r.Context(), s.repo(r), req)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "transfers/"+transfer.ID)
	s.writeJSON(w, r, http.StatusCreated, newTransferView(transfer), readMask(r))
}

type setStatusBody struct {
	ETag string `json:"etag"`
}

// handleSetStatus implements :freeze, :unfreeze and :close. The etag makes the
// change conditional, so two clients cannot clobber each other silently.
func (s *Server) handleSetStatus(w http.ResponseWriter, r *http.Request, accountID, verb string) {
	var body setStatusBody
	if err := decodeJSONOpt(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	etag, err := strconv.ParseInt(body.ETag, 10, 64)
	if err != nil || etag <= 0 {
		s.fail(w, r, aip.New(aip.CodeInvalidArgument, "INVALID_ETAG", body.ETag))
		return
	}
	status := map[string]string{"freeze": "FROZEN", "unfreeze": "ACTIVE", "close": "CLOSED"}[verb]
	actor, _ := actorFrom(r.Context())
	updated, err := s.svc.SetAccountStatus(r.Context(), s.repo(r), service.SetAccountStatusRequest{
		AccountID: accountID,
		Status:    status,
		ETag:      etag,
		Actor:     actor.id,
		RequestID: aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "accounts/"+updated.ID)
	s.writeJSON(w, r, http.StatusOK, newAccountView(updated), readMask(r))
}
