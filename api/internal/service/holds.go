package service

import (
	"context"
	"errors"
	"time"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/money"
	"github.com/kura-project/kura/api/internal/store"
)

// HoldRequest reserves funds on an account without moving them.
type HoldRequest struct {
	HoldID      string // optional client-supplied id (AIP-133)
	AccountID   string
	AmountMinor int64
	Currency    string // optional; when set it must match the account's currency
	ExpiresAt   *time.Time
	Actor       string
	RequestID   string
}

// CreateHold reserves funds on an account.
//
// The account row is locked first, so the available-balance check and the
// insert cannot interleave with a transfer or another hold on the same account:
// PostJournal takes the same account lock, which is what makes a reserved
// amount un-spendable. Available balance is the derived ledger balance minus
// the funds already reserved by open holds.
func (s *Service) CreateHold(ctx context.Context, q store.Repo, req HoldRequest) (*store.Hold, error) {
	if req.AccountID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "accountId")
	}
	if req.AmountMinor <= 0 {
		return nil, aip.New(aip.CodeInvalidArgument, "AMOUNT_NOT_POSITIVE")
	}
	holdID, err := resourceID(req.HoldID, "hold", "holdId")
	if err != nil {
		return nil, err
	}

	account, err := q.LockAccount(ctx, req.AccountID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "ACCOUNT_NOT_FOUND", req.AccountID)
		}
		return nil, internal(ctx, err)
	}
	if account.Status != "ACTIVE" {
		return nil, aip.New(aip.CodeFailedPrecondition, "ACCOUNT_FROZEN", account.ID).
			WithMeta("account_id", account.ID).
			WithMeta("account_status", account.Status)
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

	available, err := q.AvailableFor(ctx, []string{account.ID})
	if err != nil {
		return nil, internal(ctx, err)
	}
	if available[account.ID] < req.AmountMinor {
		cur := money.MustLookup(account.Currency)
		return nil, aip.New(aip.CodeFailedPrecondition, "HOLD_EXCEEDS_BALANCE", account.ID,
			cur.Format(available[account.ID]), cur.Format(req.AmountMinor)).
			WithMeta("account_id", account.ID).
			WithMeta("currency", account.Currency)
	}

	hold := &store.Hold{
		ID:          holdID,
		AccountID:   account.ID,
		AmountMinor: req.AmountMinor,
		Currency:    account.Currency,
		ExpiresAt:   req.ExpiresAt,
		RequestID:   req.RequestID,
	}
	if err := q.CreateHold(ctx, hold); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, aip.New(aip.CodeAlreadyExists, "DUPLICATE_HOLD", holdID)
		}
		return nil, internal(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "holds.create", "holds/"+holdID, req.RequestID, nil,
		map[string]any{"accountId": account.ID, "amountMinor": req.AmountMinor, "currency": account.Currency})
	if err := s.emit(ctx, q, "hold", holdID, store.EventHoldCreated, holdEventData(hold)); err != nil {
		return nil, err
	}
	return hold, nil
}

// GetHold returns one hold.
func (s *Service) GetHold(ctx context.Context, q store.Repo, holdID string) (*store.Hold, error) {
	h, err := q.GetHold(ctx, holdID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "HOLD_NOT_FOUND", holdID)
		}
		return nil, internal(ctx, err)
	}
	return h, nil
}

// ListHolds returns one page of holds.
func (s *Service) ListHolds(ctx context.Context, q store.Repo, where string, args []any, page aip.Page) ([]*store.Hold, string, error) {
	rows, err := q.ListHolds(ctx, where, args, page.After, page.Size)
	if err != nil {
		return nil, "", internal(ctx, err)
	}
	token := ""
	if len(rows) > page.Size {
		rows, token = rows[:page.Size], aip.EncodeToken(rows[page.Size-1].ID)
	}
	return rows, token, nil
}

// CaptureHoldRequest settles a hold, fully or partially.
type CaptureHoldRequest struct {
	HoldID      string
	AmountMinor int64 // 0 captures the whole hold
	Actor       string
	RequestID   string
}

// CaptureHold turns a reservation into a real movement: the captured amount
// leaves the held account for Kura's cash account, and any uncaptured
// remainder is released.
//
// The hold is marked CAPTURED before the journal is posted so the ledger's
// available-balance check stops counting this reservation; the two writes share
// one transaction, so a failed journal rolls the hold back to OPEN.
func (s *Service) CaptureHold(ctx context.Context, q store.Repo, req CaptureHoldRequest) (*store.Hold, error) {
	if req.HoldID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "holdId")
	}
	if req.AmountMinor < 0 {
		return nil, aip.New(aip.CodeInvalidArgument, "AMOUNT_NOT_POSITIVE")
	}

	hold, err := q.LockHold(ctx, req.HoldID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "HOLD_NOT_FOUND", req.HoldID)
		}
		return nil, internal(ctx, err)
	}
	if hold.Status != "OPEN" {
		return nil, aip.New(aip.CodeFailedPrecondition, "HOLD_NOT_OPEN", hold.ID, hold.Status).
			WithMeta("hold_id", hold.ID).
			WithMeta("hold_status", hold.Status)
	}
	captured := req.AmountMinor
	if captured == 0 {
		captured = hold.AmountMinor
	}
	if captured > hold.AmountMinor {
		cur := money.MustLookup(hold.Currency)
		return nil, aip.New(aip.CodeFailedPrecondition, "CAPTURE_EXCEEDS_HOLD",
			cur.Format(captured), cur.Format(hold.AmountMinor)).
			WithMeta("hold_id", hold.ID)
	}

	journalID := id.New("jr")
	updated, err := q.CaptureHold(ctx, hold.ID, captured, journalID)
	if err != nil {
		return nil, translate(ctx, err)
	}
	if err := q.PostJournal(ctx, &store.JournalPost{
		ID:        journalID,
		Kind:      "HOLD_CAPTURE",
		Currency:  hold.Currency,
		RequestID: req.RequestID,
		Entries: []store.PostEntry{
			{AccountID: hold.AccountID, Direction: "DEBIT", Amount: captured},
			{AccountID: cashAccount(hold.Currency), Direction: "CREDIT", Amount: captured},
		},
	}); err != nil {
		return nil, translate(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "holds.capture", "holds/"+hold.ID, req.RequestID,
		map[string]any{"status": "OPEN"},
		map[string]any{"status": "CAPTURED", "capturedMinor": captured, "journalId": journalID})
	if err := s.emit(ctx, q, "hold", hold.ID, store.EventHoldCaptured, holdEventData(updated)); err != nil {
		return nil, err
	}
	return updated, nil
}

// ReleaseHold frees a reservation without moving any money, so it posts no
// journal: the derived balance never changed while the hold was open.
func (s *Service) ReleaseHold(ctx context.Context, q store.Repo, holdID, actor, requestID string) (*store.Hold, error) {
	if holdID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "holdId")
	}
	hold, err := q.LockHold(ctx, holdID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "HOLD_NOT_FOUND", holdID)
		}
		return nil, internal(ctx, err)
	}
	if hold.Status != "OPEN" {
		return nil, aip.New(aip.CodeFailedPrecondition, "HOLD_NOT_OPEN", hold.ID, hold.Status).
			WithMeta("hold_id", hold.ID).
			WithMeta("hold_status", hold.Status)
	}
	updated, err := q.ReleaseHold(ctx, hold.ID)
	if err != nil {
		return nil, translate(ctx, err)
	}
	s.audit(ctx, q, actor, "holds.release", "holds/"+hold.ID, requestID,
		map[string]any{"status": "OPEN"}, map[string]any{"status": "RELEASED"})
	if err := s.emit(ctx, q, "hold", hold.ID, store.EventHoldReleased, holdEventData(updated)); err != nil {
		return nil, err
	}
	return updated, nil
}
