// Package webhook delivers Kura's outbox events to subscriber endpoints.
//
// Every request is signed with an HMAC-SHA256 over "<unix-timestamp>.<body>" and
// carried in the X-Kura-Signature header, so a receiver can prove the payload
// came from Kura and was not tampered with. Failed deliveries are retried with
// exponential backoff and full jitter, and parked in the dead-letter queue
// (status DEAD) once they exhaust their attempts.
//
// Delivery is at-least-once: a worker that dies mid-request leaves the delivery
// leased, and the lease expiry makes it eligible again. Receivers must dedupe on
// the X-Kura-Delivery-Id header.
package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"strconv"
	"time"

	"github.com/kura-project/kura/api/internal/obs"
	"github.com/kura-project/kura/api/internal/store"
)

// Defaults for the deliverer.
const (
	DefaultBatch        = 50
	DefaultMaxAttempts  = 8
	DefaultLease        = 30 * time.Second
	DefaultBaseBackoff  = 2 * time.Second
	DefaultMaxBackoff   = time.Hour
	DefaultHTTPTimeout  = 10 * time.Second
	DefaultPollInterval = time.Second
	DefaultUserAgent    = "Kura-Webhooks/1.0"
	// DefaultTolerance is how far a signature timestamp may drift from now.
	DefaultTolerance = 5 * time.Minute
)

// Options configures a Deliverer. Zero fields fall back to the defaults.
type Options struct {
	Batch        int
	MaxAttempts  int
	Lease        time.Duration
	BaseBackoff  time.Duration
	MaxBackoff   time.Duration
	HTTPTimeout  time.Duration
	PollInterval time.Duration
	UserAgent    string
	Client       *http.Client
}

func (o Options) withDefaults() Options {
	if o.Batch <= 0 {
		o.Batch = DefaultBatch
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = DefaultMaxAttempts
	}
	if o.Lease <= 0 {
		o.Lease = DefaultLease
	}
	if o.BaseBackoff <= 0 {
		o.BaseBackoff = DefaultBaseBackoff
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = DefaultMaxBackoff
	}
	if o.HTTPTimeout <= 0 {
		o.HTTPTimeout = DefaultHTTPTimeout
	}
	if o.PollInterval <= 0 {
		o.PollInterval = DefaultPollInterval
	}
	if o.UserAgent == "" {
		o.UserAgent = DefaultUserAgent
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: o.HTTPTimeout}
	}
	return o
}

// Deliverer posts due webhook deliveries and tracks their retries.
type Deliverer struct {
	store *store.Store
	log   *slog.Logger
	opts  Options
	rng   *rand.Rand
}

// NewDeliverer returns a Deliverer.
func NewDeliverer(st *store.Store, log *slog.Logger, opts Options) *Deliverer {
	if log == nil {
		log = slog.Default()
	}
	return &Deliverer{
		store: st,
		log:   log,
		opts:  opts.withDefaults(),
		rng:   rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// Sign renders the X-Kura-Signature header for a body: "t=<unix>,v1=<hex>",
// where the HMAC is over "<unix>.<body>".
func Sign(secret string, timestamp time.Time, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", timestamp.Unix())
	mac.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", timestamp.Unix(), hex.EncodeToString(mac.Sum(nil)))
}

// Verify checks a signature header against a body. It is the reference
// implementation a receiver can copy; it rejects a timestamp that drifts more
// than tolerance from now, which bounds replay.
func Verify(secret, header string, body []byte, tolerance time.Duration, now time.Time) bool {
	var ts int64
	var sigHex string
	parts := 0
	for _, part := range splitHeader(header) {
		switch {
		case len(part) > 2 && part[:2] == "t=":
			v, err := strconv.ParseInt(part[2:], 10, 64)
			if err != nil {
				return false
			}
			ts = v
			parts++
		case len(part) > 3 && part[:3] == "v1=":
			sigHex = part[3:]
			parts++
		}
	}
	if parts != 2 || sigHex == "" {
		return false
	}
	if tolerance > 0 {
		drift := now.Sub(time.Unix(ts, 0))
		if drift < 0 {
			drift = -drift
		}
		if drift > tolerance {
			return false
		}
	}
	want, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", ts)
	mac.Write(body)
	return hmac.Equal(want, mac.Sum(nil))
}

// splitHeader splits a comma-separated signature header on unquoted commas.
func splitHeader(header string) []string {
	var out []string
	start := 0
	for i := 0; i < len(header); i++ {
		if header[i] == ',' {
			out = append(out, header[start:i])
			start = i + 1
		}
	}
	return append(out, header[start:])
}

// DeliverOnce claims a batch of due deliveries and attempts each one. It returns
// how many were attempted.
func (d *Deliverer) DeliverOnce(ctx context.Context) (int, error) {
	var claimed []*store.WebhookDelivery
	err := d.store.Run(ctx, func(tx *store.Tx) error {
		var err error
		claimed, err = tx.ClaimDeliveries(ctx, d.opts.Batch, d.opts.Lease)
		return err
	})
	if err != nil {
		return 0, err
	}
	for _, delivery := range claimed {
		d.deliverOne(ctx, delivery)
	}
	return len(claimed), nil
}

// deliverOne performs one HTTP attempt and records the outcome in its own
// transaction, so a slow or failing endpoint never holds a database transaction
// open across the network call.
func (d *Deliverer) deliverOne(ctx context.Context, delivery *store.WebhookDelivery) {
	start := time.Now()
	statusCode, err := d.post(ctx, delivery)
	elapsed := time.Since(start).Seconds()
	attempts := delivery.Attempts + 1

	var recordErr error
	switch {
	case err == nil && statusCode >= 200 && statusCode < 300:
		obs.ObserveWebhookDelivery("delivered", elapsed)
		recordErr = d.store.Run(ctx, func(tx *store.Tx) error {
			return tx.CompleteDelivery(ctx, delivery.ID, statusCode)
		})
		if recordErr == nil {
			d.log.Info("webhook delivered",
				"delivery_id", delivery.ID, "endpoint_id", delivery.EndpointID,
				"event_type", delivery.EventType, "attempt", attempts)
		}
	case attempts >= d.opts.MaxAttempts:
		obs.ObserveWebhookDelivery("dead_lettered", elapsed)
		lastErr := describeError(err)
		recordErr = d.store.Run(ctx, func(tx *store.Tx) error {
			return tx.MarkDeliveryDead(ctx, delivery.ID, attempts, statusCode, lastErr)
		})
		d.log.Error("webhook dead-lettered",
			"delivery_id", delivery.ID, "endpoint_id", delivery.EndpointID,
			"event_type", delivery.EventType, "attempts", attempts,
			"response_code", statusCode, "error", lastErr)
	default:
		obs.ObserveWebhookDelivery("retrying", elapsed)
		lastErr := describeError(err)
		next := time.Now().Add(d.backoff(attempts))
		recordErr = d.store.Run(ctx, func(tx *store.Tx) error {
			return tx.RetryDelivery(ctx, delivery.ID, attempts, statusCode, lastErr, next)
		})
		d.log.Warn("webhook delivery failed; retrying",
			"delivery_id", delivery.ID, "endpoint_id", delivery.EndpointID,
			"attempt", attempts, "response_code", statusCode, "retry_at", next, "error", lastErr)
	}
	if recordErr != nil && ctx.Err() == nil {
		d.log.Error("recording webhook outcome failed",
			"delivery_id", delivery.ID, "error", recordErr)
	}
}

// post signs and sends one delivery, returning the response status code.
func (d *Deliverer) post(ctx context.Context, delivery *store.WebhookDelivery) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, delivery.EndpointURL, bytes.NewReader(delivery.Payload))
	if err != nil {
		return 0, err
	}
	now := time.Now()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", d.opts.UserAgent)
	req.Header.Set("X-Kura-Delivery-Id", delivery.ID)
	req.Header.Set("X-Kura-Event-Type", delivery.EventType)
	if delivery.EventID != nil {
		req.Header.Set("X-Kura-Event-Id", strconv.FormatInt(*delivery.EventID, 10))
	}
	req.Header.Set("X-Kura-Signature", Sign(delivery.EndpointSecret, now, delivery.Payload))

	resp, err := d.opts.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	// Drain a bounded amount so the connection can be reused.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, nil
}

// backoff returns the delay before attempt+1: exponential with full jitter,
// clamped to MaxBackoff. Jitter spreads a fleet of retries so a recovering
// endpoint is not stampeded.
func (d *Deliverer) backoff(attempt int) time.Duration {
	delay := d.opts.BaseBackoff
	for i := 1; i < attempt && delay < d.opts.MaxBackoff; i++ {
		delay *= 2
	}
	if delay > d.opts.MaxBackoff {
		delay = d.opts.MaxBackoff
	}
	// Full jitter: uniformly random in [delay/2, delay].
	half := delay / 2
	return half + time.Duration(d.rng.Int63n(int64(half)+1))
}

// Run delivers in a loop until ctx is cancelled.
func (d *Deliverer) Run(ctx context.Context) error {
	ticker := time.NewTicker(d.opts.PollInterval)
	defer ticker.Stop()
	for {
		if n, err := d.DeliverOnce(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			d.log.Error("webhook delivery pass failed", "error", err)
		} else if n > 0 {
			d.log.Info("webhook deliveries attempted", "count", n)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// describeError turns a transport error or a non-2xx code into a short string
// for the delivery record. It never includes the response body, which could
// carry PII.
func describeError(err error) string {
	if err == nil {
		return "endpoint returned a non-2xx status"
	}
	return err.Error()
}
