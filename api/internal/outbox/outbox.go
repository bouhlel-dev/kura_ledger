// Package outbox implements the publish half of Kura's transactional outbox.
//
// Money operations write an event into outbox_events inside the same database
// transaction as the ledger change, so an event exists if and only if its effect
// committed. The publisher here later reads those events and fans each one out
// into a per-endpoint webhook_deliveries row. Publishing is therefore decoupled
// from the request path: the API stays fast and a webhook outage can never block
// or fail a payment.
package outbox

import (
	"context"
	"log/slog"
	"time"

	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/obs"
	"github.com/kura-project/kura/api/internal/store"
)

// Defaults for the publisher loop.
const (
	DefaultBatch        = 100
	DefaultPollInterval = time.Second
)

// Publisher drains the outbox into webhook deliveries.
type Publisher struct {
	store *store.Store
	log   *slog.Logger
	batch int
}

// NewPublisher returns a Publisher. A nil logger discards output.
func NewPublisher(st *store.Store, log *slog.Logger) *Publisher {
	if log == nil {
		log = slog.Default()
	}
	return &Publisher{store: st, log: log, batch: DefaultBatch}
}

// SetBatch overrides how many events one pass claims.
func (p *Publisher) SetBatch(n int) {
	if n > 0 {
		p.batch = n
	}
}

// PublishOnce claims up to one batch of unpublished events and turns each into
// one delivery per subscribed endpoint.
//
// The whole pass runs in a single transaction: the events are locked, the
// deliveries inserted, and the events marked published together. A crash before
// commit leaves the events unpublished and they are simply picked up again; a
// crash after commit can never lose a delivery. This is what makes the outbox
// effectively exactly-once into the delivery table.
func (p *Publisher) PublishOnce(ctx context.Context) (int, error) {
	published := 0
	err := p.store.Run(ctx, func(tx *store.Tx) error {
		events, err := tx.LockUnpublishedEvents(ctx, p.batch)
		if err != nil {
			return err
		}
		now := time.Now()
		for _, ev := range events {
			endpoints, err := tx.ListWebhookEndpointsForEvent(ctx, ev.EventType)
			if err != nil {
				return err
			}
			for _, ep := range endpoints {
				delivery := &store.WebhookDelivery{
					ID:            id.New("whd"),
					EndpointID:    ep.ID,
					EventID:       &ev.ID,
					EventType:     ev.EventType,
					Payload:       ev.Payload,
					NextAttemptAt: &now,
				}
				if err := tx.InsertWebhookDelivery(ctx, delivery); err != nil {
					return err
				}
			}
			if err := tx.MarkEventPublished(ctx, ev.ID); err != nil {
				return err
			}
			published++
		}
		return nil
	})
	return published, err
}

// Run publishes in a loop until ctx is cancelled. It returns ctx.Err() on a
// clean shutdown.
func (p *Publisher) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = DefaultPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if n, err := p.PublishOnce(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			obs.ObserveOutboxPublish(0, err)
			p.log.Error("outbox publish failed", "error", err)
		} else {
			obs.ObserveOutboxPublish(n, nil)
			if n > 0 {
				p.log.Info("outbox published", "events", n)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
