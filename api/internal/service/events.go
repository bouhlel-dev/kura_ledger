package service

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/kura-project/kura/api/internal/store"
)

// emit appends an event to the transactional outbox. It is always called inside
// the caller's transaction, right after the effect it describes, so the ledger
// change and its event commit together. A failure rolls the whole operation
// back, which keeps the outbox an exact log of committed effects rather than a
// best-effort one.
func (s *Service) emit(ctx context.Context, q store.Repo, aggregateType, aggregateID, eventType string, data map[string]any) error {
	payload, err := json.Marshal(map[string]any{
		"type":       eventType,
		"occurredAt": s.now().UTC().Format(time.RFC3339),
		"data":       data,
	})
	if err != nil {
		return internal(ctx, err)
	}
	if err := q.InsertOutboxEvent(ctx, &store.OutboxEvent{
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		EventType:     eventType,
		Payload:       payload,
	}); err != nil {
		return translate(ctx, err)
	}
	return nil
}

// transferEventData projects a transfer into an event body. Amounts are strings
// of minor units, exactly as they are over REST, so a consumer never sees a
// 64-bit value truncated by a JSON parser.
func transferEventData(t *store.Transfer) map[string]any {
	data := map[string]any{
		"transferId":  t.ID,
		"kind":        t.Kind,
		"status":      t.Status,
		"amountMinor": strconv.FormatInt(t.AmountMinor, 10),
		"currency":    t.Currency,
		"requestId":   t.RequestID,
	}
	if t.SourceID != nil {
		data["sourceId"] = *t.SourceID
	}
	if t.DestinationID != nil {
		data["destinationId"] = *t.DestinationID
	}
	if t.DestAmountMinor != nil {
		data["destinationAmountMinor"] = strconv.FormatInt(*t.DestAmountMinor, 10)
	}
	if t.DestCurrency != nil {
		data["destinationCurrency"] = *t.DestCurrency
	}
	if t.RefundOf != nil {
		data["refundOf"] = *t.RefundOf
	}
	return data
}

// holdEventData projects a hold into an event body.
func holdEventData(h *store.Hold) map[string]any {
	data := map[string]any{
		"holdId":      h.ID,
		"accountId":   h.AccountID,
		"status":      h.Status,
		"amountMinor": strconv.FormatInt(h.AmountMinor, 10),
		"currency":    h.Currency,
		"requestId":   h.RequestID,
	}
	if h.CapturedMinor > 0 {
		data["capturedMinor"] = strconv.FormatInt(h.CapturedMinor, 10)
	}
	if h.CapturedJournalID != nil {
		data["journalId"] = *h.CapturedJournalID
	}
	if h.ExpiresAt != nil {
		data["expireTime"] = h.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return data
}
