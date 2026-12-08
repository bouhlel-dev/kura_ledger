package service

import (
	"context"
	"errors"
	"strconv"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/money"
	"github.com/kura-project/kura/api/internal/store"
)

// RefundRequest reverses all or part of a completed transfer.
type RefundRequest struct {
	TransferID  string // the transfer being refunded
	RefundID    string // optional client-supplied id for the refund transfer
	AmountMinor int64  // 0 refunds the whole remaining refundable amount
	Actor       string
	RequestID   string
}

// Refund reverses a completed transfer, in full or in part.
//
// The original transfer row is locked for the whole operation, so two
// concurrent refunds serialise and can never together exceed the original
// amount. The refund is a new transfer whose journal is the mirror image of the
// original: what was debited is credited and vice versa. A fully refunded
// transfer flips to REFUNDED and refuses further refunds.
func (s *Service) Refund(ctx context.Context, q store.Repo, req RefundRequest) (*store.Transfer, error) {
	if req.TransferID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "transferId")
	}
	if req.AmountMinor < 0 {
		return nil, aip.New(aip.CodeInvalidArgument, "AMOUNT_NOT_POSITIVE")
	}
	refundID, err := resourceID(req.RefundID, "tr", "refundId")
	if err != nil {
		return nil, err
	}

	original, err := q.LockTransfer(ctx, req.TransferID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "TRANSFER_NOT_FOUND", req.TransferID)
		}
		return nil, internal(ctx, err)
	}
	switch {
	case original.Kind == "REFUND" || original.RefundOf != nil:
		return nil, aip.New(aip.CodeFailedPrecondition, "TRANSFER_NOT_REFUNDABLE", original.ID).
			WithMeta("transfer_id", original.ID).WithMeta("reason", "a refund cannot be refunded")
	case original.Status != "COMPLETED":
		return nil, aip.New(aip.CodeFailedPrecondition, "TRANSFER_NOT_REFUNDABLE", original.ID).
			WithMeta("transfer_id", original.ID).WithMeta("transfer_status", original.Status)
	case original.SourceID == nil || original.DestinationID == nil:
		return nil, aip.New(aip.CodeFailedPrecondition, "TRANSFER_NOT_REFUNDABLE", original.ID).
			WithMeta("transfer_id", original.ID).WithMeta("reason", "transfer has no accounts")
	}

	cur := money.MustLookup(original.Currency)
	refundable := original.AmountMinor - original.RefundedMinor
	amount := req.AmountMinor
	if amount == 0 {
		amount = refundable
	}
	if amount > refundable {
		return nil, aip.New(aip.CodeFailedPrecondition, "REFUND_EXCEEDS_TRANSFER",
			cur.Format(amount), cur.Format(refundable)).
			WithMeta("transfer_id", original.ID).
			WithMeta("currency", original.Currency)
	}

	journalID := id.New("jr")
	refund := &store.Transfer{
		ID:            refundID,
		Kind:          "REFUND",
		Status:        "COMPLETED",
		SourceID:      original.DestinationID,
		DestinationID: original.SourceID,
		AmountMinor:   amount,
		Currency:      original.Currency,
		JournalID:     &journalID,
		RefundOf:      &original.ID,
		RequestID:     req.RequestID,
	}
	if err := q.PostJournal(ctx, &store.JournalPost{
		ID:        journalID,
		Kind:      "REFUND",
		Currency:  original.Currency,
		RequestID: req.RequestID,
		Entries: []store.PostEntry{
			{AccountID: *original.DestinationID, Direction: "DEBIT", Amount: amount},
			{AccountID: *original.SourceID, Direction: "CREDIT", Amount: amount},
		},
	}); err != nil {
		return nil, translate(ctx, err)
	}
	if err := q.CreateTransfer(ctx, refund); err != nil {
		return nil, translate(ctx, err)
	}

	status := "COMPLETED"
	if original.RefundedMinor+amount >= original.AmountMinor {
		status = "REFUNDED"
	}
	if _, err := q.AddRefunded(ctx, original.ID, amount, status); err != nil {
		return nil, translate(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "transfers.refund", "transfers/"+refundID, req.RequestID,
		map[string]any{"transferId": original.ID, "refundedMinor": original.RefundedMinor, "status": original.Status},
		map[string]any{"transferId": original.ID, "refundedMinor": original.RefundedMinor + amount, "status": status})
	if err := s.emit(ctx, q, "transfer", refund.ID, store.EventTransferRefunded, map[string]any{
		"transferId": refund.ID, "refundOf": original.ID, "amountMinor": strconv.FormatInt(amount, 10),
		"currency": original.Currency, "refundedMinor": original.RefundedMinor + amount,
		"originalStatus": status, "requestId": req.RequestID,
	}); err != nil {
		return nil, err
	}
	return refund, nil
}
