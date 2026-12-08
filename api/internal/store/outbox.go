package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Event types Kura emits into the transactional outbox. A webhook endpoint
// subscribes to a subset of them (an empty subscription means "all").
const (
	EventAccountCreated    = "account.created"
	EventAccountStatus     = "account.status_changed"
	EventTransferCompleted = "transfer.completed"
	EventTransferRefunded  = "transfer.refunded"
	EventHoldCreated       = "hold.created"
	EventHoldCaptured      = "hold.captured"
	EventHoldReleased      = "hold.released"
)

// AllEventTypes is the catalogue of events a webhook endpoint can subscribe to.
var AllEventTypes = []string{
	EventAccountCreated,
	EventAccountStatus,
	EventTransferCompleted,
	EventTransferRefunded,
	EventHoldCreated,
	EventHoldCaptured,
	EventHoldReleased,
}

// KnownEventType reports whether t is an event this ledger emits. "*" is
// accepted as shorthand for "every event".
func KnownEventType(t string) bool {
	if t == "*" {
		return true
	}
	for _, e := range AllEventTypes {
		if e == t {
			return true
		}
	}
	return false
}

// OutboxEvent is one row of the transactional outbox: a fact written in the
// same transaction as the ledger change it describes.
type OutboxEvent struct {
	ID            int64
	AggregateType string
	AggregateID   string
	EventType     string
	Payload       []byte // the JSON body delivered to webhooks
	CreatedAt     time.Time
	Attempts      int
	PublishedAt   *time.Time
}

// WebhookEndpoint is an HTTP endpoint subscribed to a set of events.
type WebhookEndpoint struct {
	ID        string
	URL       string
	Secret    string
	Events    []string
	Status    string
	CreatedAt time.Time
}

// WebhookDelivery is one attempt-tracked delivery of an event to an endpoint.
// EndpointURL and EndpointSecret are transient: they are filled by
// ClaimDeliveries so the worker can sign a request without a second query, and
// are never read back through the management API.
type WebhookDelivery struct {
	ID             string
	EndpointID     string
	EventID        *int64
	EventType      string
	Payload        []byte
	Status         string // PENDING, DELIVERED, RETRYING, DEAD
	Attempts       int
	ResponseCode   *int
	LastError      *string
	NextAttemptAt  *time.Time
	CreatedAt      time.Time
	CompletedAt    *time.Time
	EndpointURL    string
	EndpointSecret string
}

// InsertOutboxEvent appends an event to the outbox. It must be called inside the
// same transaction as the effect it records, so the two commit or roll back
// together: that is what makes "exactly one event per committed effect" true.
func (b base) InsertOutboxEvent(ctx context.Context, e *OutboxEvent) error {
	return b.q.QueryRow(ctx,
		`INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		 VALUES ($1, $2, $3, $4::jsonb)
		 RETURNING id, created_at, attempts`,
		e.AggregateType, e.AggregateID, e.EventType, string(e.Payload)).
		Scan(&e.ID, &e.CreatedAt, &e.Attempts)
}

// LockUnpublishedEvents claims up to limit unpublished events for publishing.
//
// FOR UPDATE SKIP LOCKED lets several worker replicas drain the outbox in
// parallel without ever handing the same event to two of them; a replica that
// crashes mid-publish releases its rows when its transaction rolls back, so the
// events are simply retried.
func (b base) LockUnpublishedEvents(ctx context.Context, limit int) ([]*OutboxEvent, error) {
	rows, err := b.q.Query(ctx,
		`SELECT id, aggregate_type, aggregate_id, event_type, payload, created_at, attempts
		   FROM outbox_events
		  WHERE published_at IS NULL
		  ORDER BY id
		  LIMIT $1
		  FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*OutboxEvent
	for rows.Next() {
		var e OutboxEvent
		if err := rows.Scan(&e.ID, &e.AggregateType, &e.AggregateID, &e.EventType, &e.Payload,
			&e.CreatedAt, &e.Attempts); err != nil {
			return nil, err
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

// MarkEventPublished stamps an event as processed so it is never fanned out
// again.
func (b base) MarkEventPublished(ctx context.Context, id int64) error {
	_, err := b.q.Exec(ctx,
		`UPDATE outbox_events SET published_at = now(), attempts = attempts + 1 WHERE id = $1`, id)
	return err
}

// ListWebhookEndpointsForEvent returns the ACTIVE endpoints subscribed to an
// event type. An endpoint with no explicit subscription receives everything.
func (b base) ListWebhookEndpointsForEvent(ctx context.Context, eventType string) ([]*WebhookEndpoint, error) {
	rows, err := b.q.Query(ctx,
		`SELECT id, url, secret, events, status, created_at
		   FROM webhook_endpoints
		  WHERE status = 'ACTIVE'
		    AND (cardinality(events) = 0 OR $1 = ANY(events) OR '*' = ANY(events))
		  ORDER BY id`, eventType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*WebhookEndpoint
	for rows.Next() {
		var e WebhookEndpoint
		if err := rows.Scan(&e.ID, &e.URL, &e.Secret, &e.Events, &e.Status, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

const webhookEndpointColumns = `id, url, secret, events, status, created_at`

func scanWebhookEndpoint(row pgx.Row) (*WebhookEndpoint, error) {
	var e WebhookEndpoint
	err := row.Scan(&e.ID, &e.URL, &e.Secret, &e.Events, &e.Status, &e.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &e, nil
}

// CreateWebhookEndpoint registers an endpoint and fills in its server-assigned
// columns.
func (b base) CreateWebhookEndpoint(ctx context.Context, e *WebhookEndpoint) error {
	err := b.q.QueryRow(ctx,
		`INSERT INTO webhook_endpoints (id, url, secret, events, status)
		 VALUES ($1, $2, $3, $4, 'ACTIVE')
		 RETURNING created_at`,
		e.ID, e.URL, e.Secret, e.Events).Scan(&e.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: webhook endpoint %s", ErrConflict, e.ID)
		}
		return err
	}
	e.Status = "ACTIVE"
	return nil
}

// GetWebhookEndpoint returns one endpoint by id.
func (b base) GetWebhookEndpoint(ctx context.Context, id string) (*WebhookEndpoint, error) {
	return scanWebhookEndpoint(b.q.QueryRow(ctx,
		`SELECT `+webhookEndpointColumns+` FROM webhook_endpoints WHERE id = $1`, id))
}

// ListWebhookEndpoints returns at most limit endpoints ordered by id.
func (b base) ListWebhookEndpoints(ctx context.Context, whereSQL string, args []any, after string, limit int) ([]*WebhookEndpoint, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT ` + webhookEndpointColumns + ` FROM webhook_endpoints WHERE true`)
	if whereSQL != "" {
		sb.WriteString(" AND (" + whereSQL + ")")
	}
	if after != "" {
		args = append(args, after)
		sb.WriteString(fmt.Sprintf(" AND id > $%d", len(args)))
	}
	args = append(args, limit+1)
	sb.WriteString(fmt.Sprintf(" ORDER BY id LIMIT $%d", len(args)))

	rows, err := b.q.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*WebhookEndpoint, 0, limit)
	for rows.Next() {
		e, err := scanWebhookEndpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// UpdateWebhookEndpointStatus activates or disables an endpoint.
func (b base) UpdateWebhookEndpointStatus(ctx context.Context, id, status string) (*WebhookEndpoint, error) {
	return scanWebhookEndpoint(b.q.QueryRow(ctx,
		`UPDATE webhook_endpoints SET status = $2 WHERE id = $1 RETURNING `+webhookEndpointColumns,
		id, status))
}

const webhookDeliveryColumns = `id, endpoint_id, event_id, event_type, payload, status, attempts,
	response_code, last_error, next_attempt_at, created_at, completed_at`

func scanWebhookDelivery(row pgx.Row) (*WebhookDelivery, error) {
	var d WebhookDelivery
	err := row.Scan(&d.ID, &d.EndpointID, &d.EventID, &d.EventType, &d.Payload, &d.Status, &d.Attempts,
		&d.ResponseCode, &d.LastError, &d.NextAttemptAt, &d.CreatedAt, &d.CompletedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &d, nil
}

// InsertWebhookDelivery records a PENDING delivery. It runs in the same
// transaction as MarkEventPublished, so an event and its deliveries are always
// created together.
func (b base) InsertWebhookDelivery(ctx context.Context, d *WebhookDelivery) error {
	err := b.q.QueryRow(ctx,
		`INSERT INTO webhook_deliveries (id, endpoint_id, event_id, event_type, payload, status, next_attempt_at)
		 VALUES ($1, $2, $3, $4, $5::jsonb, 'PENDING', $6)
		 RETURNING created_at`,
		d.ID, d.EndpointID, d.EventID, d.EventType, string(d.Payload), d.NextAttemptAt).Scan(&d.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: webhook delivery %s", ErrConflict, d.ID)
		}
		return err
	}
	d.Status = "PENDING"
	return nil
}

// ClaimDeliveries leases up to limit due deliveries to the calling worker.
//
// Claiming is one atomic statement: it selects the oldest due deliveries with
// FOR UPDATE SKIP LOCKED (so replicas never collide) and immediately pushes
// next_attempt_at a lease into the future. The HTTP call then happens outside
// any transaction while the row is leased; if the worker dies mid-delivery the
// lease expires and the delivery is retried, which is why webhook consumers
// must dedupe on the delivery id (at-least-once delivery).
func (b base) ClaimDeliveries(ctx context.Context, limit int, lease time.Duration) ([]*WebhookDelivery, error) {
	rows, err := b.q.Query(ctx,
		`WITH due AS (
		     SELECT id FROM webhook_deliveries
		      WHERE status IN ('PENDING', 'RETRYING') AND next_attempt_at <= now()
		      ORDER BY next_attempt_at
		      LIMIT $1
		      FOR UPDATE SKIP LOCKED
		 )
		 UPDATE webhook_deliveries d
		    SET next_attempt_at = now() + make_interval(secs => $2)
		   FROM due, webhook_endpoints e
		  WHERE d.id = due.id AND e.id = d.endpoint_id
		  RETURNING d.id, d.endpoint_id, d.event_id, d.event_type, d.payload, d.status, d.attempts,
		            d.response_code, d.last_error, d.next_attempt_at, d.created_at, d.completed_at,
		            e.url, e.secret`,
		limit, lease.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ID, &d.EndpointID, &d.EventID, &d.EventType, &d.Payload, &d.Status, &d.Attempts,
			&d.ResponseCode, &d.LastError, &d.NextAttemptAt, &d.CreatedAt, &d.CompletedAt,
			&d.EndpointURL, &d.EndpointSecret); err != nil {
			return nil, err
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

// GetWebhookDelivery returns one delivery by id.
func (b base) GetWebhookDelivery(ctx context.Context, id string) (*WebhookDelivery, error) {
	return scanWebhookDelivery(b.q.QueryRow(ctx,
		`SELECT `+webhookDeliveryColumns+` FROM webhook_deliveries WHERE id = $1`, id))
}

// ListWebhookDeliveries returns at most limit deliveries, newest first, resuming
// before the given id. Newest-first is what makes the dead-letter queue
// (status = DEAD) useful to inspect.
func (b base) ListWebhookDeliveries(ctx context.Context, whereSQL string, args []any, before string, limit int) ([]*WebhookDelivery, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT ` + webhookDeliveryColumns + ` FROM webhook_deliveries WHERE true`)
	if whereSQL != "" {
		sb.WriteString(" AND (" + whereSQL + ")")
	}
	if before != "" {
		args = append(args, before)
		sb.WriteString(fmt.Sprintf(" AND id < $%d", len(args)))
	}
	args = append(args, limit+1)
	sb.WriteString(fmt.Sprintf(" ORDER BY id DESC LIMIT $%d", len(args)))

	rows, err := b.q.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*WebhookDelivery, 0, limit)
	for rows.Next() {
		d, err := scanWebhookDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// CompleteDelivery records a 2xx outcome.
func (b base) CompleteDelivery(ctx context.Context, id string, responseCode int) error {
	_, err := b.q.Exec(ctx,
		`UPDATE webhook_deliveries
		    SET status = 'DELIVERED', attempts = attempts + 1, response_code = $2,
		        last_error = NULL, completed_at = now()
		  WHERE id = $1`, id, intPtrOrNil(responseCode))
	return err
}

// RetryDelivery schedules the next attempt after a failure.
func (b base) RetryDelivery(ctx context.Context, id string, attempts, responseCode int, lastErr string, next time.Time) error {
	_, err := b.q.Exec(ctx,
		`UPDATE webhook_deliveries
		    SET status = 'RETRYING', attempts = $2, response_code = $3, last_error = $4,
		        next_attempt_at = $5
		  WHERE id = $1`, id, attempts, intPtrOrNil(responseCode), lastErr, next)
	return err
}

// MarkDeliveryDead parks a delivery in the dead-letter queue once it has
// exhausted its attempts.
func (b base) MarkDeliveryDead(ctx context.Context, id string, attempts, responseCode int, lastErr string) error {
	_, err := b.q.Exec(ctx,
		`UPDATE webhook_deliveries
		    SET status = 'DEAD', attempts = $2, response_code = $3, last_error = $4,
		        completed_at = now()
		  WHERE id = $1`, id, attempts, intPtrOrNil(responseCode), lastErr)
	return err
}

// RedeliverDelivery revives a dead delivery for another full round of attempts.
func (b base) RedeliverDelivery(ctx context.Context, id string) (*WebhookDelivery, error) {
	return scanWebhookDelivery(b.q.QueryRow(ctx,
		`UPDATE webhook_deliveries
		    SET status = 'PENDING', attempts = 0, response_code = NULL, last_error = NULL,
		        next_attempt_at = now(), completed_at = NULL
		  WHERE id = $1
		  RETURNING `+webhookDeliveryColumns, id))
}

func intPtrOrNil(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}
