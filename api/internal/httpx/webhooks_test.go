package httpx_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/outbox"
	"github.com/kura-project/kura/api/internal/store"
	"github.com/kura-project/kura/api/internal/webhook"
)

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// resetWebhookState clears the outbox, deliveries and endpoints so a webhook
// test only ever sees the events and endpoints it creates. Other tests in this
// package emit thousands of events and leave endpoints behind; without this the
// outbox and delivery tables would bury the test's own event.
func resetWebhookState(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	for _, stmt := range []string{
		`DELETE FROM webhook_deliveries`,
		`DELETE FROM webhook_endpoints`,
		`DELETE FROM outbox_events`,
	} {
		if _, err := st.Pool().Exec(ctx, stmt); err != nil {
			t.Fatalf("reset webhook state (%s): %v", stmt, err)
		}
	}
}

// errorReason extracts the first ErrorInfo.reason from a google.rpc.Status body.
func errorReason(t *testing.T, body []byte) string {
	t.Helper()
	var env struct {
		Error struct {
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode error body: %v (%s)", err, body)
	}
	for _, d := range env.Error.Details {
		if d.Reason != "" {
			return d.Reason
		}
	}
	return ""
}

// TestWebhookEndpointValidation checks the endpoint-management surface rejects
// bad input with the documented reasons.
func TestWebhookEndpointValidation(t *testing.T) {
	ts, _ := newTestServer(t)

	cases := []struct {
		name string
		body string
		want string
	}{
		{"missing url", `{"events":[]}`, "MISSING_REQUIRED_FIELD"},
		{"non-http scheme", `{"url":"ftp://example.com/hook"}`, "INVALID_WEBHOOK_URL"},
		{"unknown event", `{"url":"https://example.com/hook","events":["nope.happened"]}`, "UNKNOWN_EVENT_TYPE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, out := call(t, ts, http.MethodPost, "/v1/webhookEndpoints", id.New("idem"), tc.body, nil)
			if status != http.StatusBadRequest {
				t.Fatalf("status %d, want 400; body %s", status, out)
			}
			if got := errorReason(t, out); got != tc.want {
				t.Fatalf("reason %q, want %q; body %s", got, tc.want, out)
			}
		})
	}
}

// TestWebhookPipelineAndSignature drives the whole path: an endpoint is
// registered, a deposit emits a transfer.completed event into the outbox, the
// publisher fans it out, the deliverer posts it, and the receiver checks the
// HMAC signature.
func TestWebhookPipelineAndSignature(t *testing.T) {
	ts, st := newTestServer(t)
	ctx := context.Background()
	resetWebhookState(t, st)

	var (
		mu     sync.Mutex
		sigs   []string
		bodies [][]byte
	)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		sigs = append(sigs, r.Header.Get("X-Kura-Signature"))
		bodies = append(bodies, body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()

	createBody := fmt.Sprintf(`{"url":%q,"events":["transfer.completed"]}`, receiver.URL)
	status, out := call(t, ts, http.MethodPost, "/v1/webhookEndpoints", id.New("idem"), createBody, nil)
	if status != http.StatusCreated {
		t.Fatalf("create endpoint: status %d body %s", status, out)
	}
	var endpoint struct {
		WebhookEndpointID string `json:"webhookEndpointId"`
		Secret            string `json:"secret"`
		Status            string `json:"status"`
	}
	if err := json.Unmarshal(out, &endpoint); err != nil {
		t.Fatalf("decode endpoint: %v (%s)", err, out)
	}
	if endpoint.Secret == "" || !strings.HasPrefix(endpoint.Secret, "whsec_") {
		t.Fatalf("create must return a signing secret; got %q", endpoint.Secret)
	}
	// Disable at the end so later tests never publish to a dead receiver.
	defer func() {
		_, _ = call(t, ts, http.MethodPost, "/v1/webhookEndpoints/"+endpoint.WebhookEndpointID+":disable", id.New("idem"), "", nil)
	}()

	// A read must not leak the secret.
	status, out = call(t, ts, http.MethodGet, "/v1/webhookEndpoints/"+endpoint.WebhookEndpointID, "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("get endpoint: status %d body %s", status, out)
	}
	if strings.Contains(string(out), "secret") {
		t.Fatalf("GET endpoint leaked the signing secret: %s", out)
	}

	// A deposit moves money, which emits exactly one transfer.completed event.
	accountID := id.New("acct")
	if status, out := call(t, ts, http.MethodPost, "/v1/accounts", id.New("idem"),
		fmt.Sprintf(`{"accountId":%q,"type":"LIABILITY","currencyCode":"USD"}`, accountID), nil); status != http.StatusCreated {
		t.Fatalf("create account: status %d body %s", status, out)
	}
	status, out = call(t, ts, http.MethodPost, "/v1/accounts/"+accountID+":deposit", id.New("idem"),
		`{"amount":{"currencyCode":"USD","minorUnits":"1234"}}`, nil)
	if status != http.StatusCreated {
		t.Fatalf("deposit: status %d body %s", status, out)
	}
	var transfer struct {
		TransferID string `json:"transferId"`
	}
	if err := json.Unmarshal(out, &transfer); err != nil {
		t.Fatalf("decode transfer: %v (%s)", err, out)
	}

	// Publish the outbox. The test package runs after other tests that also emit
	// events, so drain in batches until nothing is left unpublished; that
	// guarantees our deposit's event is fanned out.
	pub := outbox.NewPublisher(st, discardLogger())
	for i := 0; i < 1000; i++ {
		n, err := pub.PublishOnce(ctx)
		if err != nil {
			t.Fatalf("publish: %v", err)
		}
		if n == 0 {
			break
		}
	}
	// Deliver until the receiver has seen our transfer, polling on each pass.
	del := webhook.NewDeliverer(st, discardLogger(), webhook.Options{Batch: 500})
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := del.DeliverOnce(ctx); err != nil {
			t.Fatalf("deliver: %v", err)
		}
		if hasTransfer(&mu, bodies, transfer.TransferID) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	found := false
	for i, b := range bodies {
		if !strings.Contains(string(b), transfer.TransferID) {
			continue
		}
		found = true
		if !webhook.Verify(endpoint.Secret, sigs[i], b, webhook.DefaultTolerance, time.Now()) {
			t.Fatalf("the signature on the delivery for %s did not verify", transfer.TransferID)
		}
	}
	if !found {
		t.Fatalf("no delivery carried transfer %s", transfer.TransferID)
	}
}

// hasTransfer reports whether any captured body contains the given transfer id.
func hasTransfer(mu *sync.Mutex, bodies [][]byte, transferID string) bool {
	mu.Lock()
	defer mu.Unlock()
	for _, b := range bodies {
		if strings.Contains(string(b), transferID) {
			return true
		}
	}
	return false
}

// TestWebhookDeadLetterAndRedeliver checks that a persistently failing endpoint
// dead-letters its delivery, and that :redeliver revives it.
func TestWebhookDeadLetterAndRedeliver(t *testing.T) {
	ts, st := newTestServer(t)
	ctx := context.Background()
	resetWebhookState(t, st)

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failing.Close()

	status, out := call(t, ts, http.MethodPost, "/v1/webhookEndpoints", id.New("idem"),
		fmt.Sprintf(`{"url":%q,"events":["transfer.completed"]}`, failing.URL), nil)
	if status != http.StatusCreated {
		t.Fatalf("create endpoint: status %d body %s", status, out)
	}
	var endpoint struct {
		WebhookEndpointID string `json:"webhookEndpointId"`
	}
	if err := json.Unmarshal(out, &endpoint); err != nil {
		t.Fatalf("decode endpoint: %v (%s)", err, out)
	}

	accountID := id.New("acct")
	if status, out := call(t, ts, http.MethodPost, "/v1/accounts", id.New("idem"),
		fmt.Sprintf(`{"accountId":%q,"type":"LIABILITY","currencyCode":"EUR"}`, accountID), nil); status != http.StatusCreated {
		t.Fatalf("create account: status %d body %s", status, out)
	}
	if status, out := call(t, ts, http.MethodPost, "/v1/accounts/"+accountID+":deposit", id.New("idem"),
		`{"amount":{"currencyCode":"EUR","minorUnits":"500"}}`, nil); status != http.StatusCreated {
		t.Fatalf("deposit: status %d body %s", status, out)
	}

	pub := outbox.NewPublisher(st, discardLogger())
	for i := 0; i < 1000; i++ {
		n, err := pub.PublishOnce(ctx)
		if err != nil {
			t.Fatalf("publish: %v", err)
		}
		if n == 0 {
			break
		}
	}

	// One attempt only, so the delivery dies immediately.
	del := webhook.NewDeliverer(st, discardLogger(), webhook.Options{Batch: 500, MaxAttempts: 1})
	for i := 0; i < 50; i++ {
		n, err := del.DeliverOnce(ctx)
		if err != nil {
			t.Fatalf("deliver: %v", err)
		}
		if n == 0 {
			break
		}
	}

	filter := "endpointId=" + endpoint.WebhookEndpointID + " AND status=DEAD"
	status, out = call(t, ts, http.MethodGet, "/v1/webhookDeliveries?filter="+url.QueryEscape(filter), "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("list dead deliveries: status %d body %s", status, out)
	}
	var list struct {
		WebhookDeliveries []struct {
			WebhookDeliveryID string `json:"webhookDeliveryId"`
			Status            string `json:"status"`
		} `json:"webhookDeliveries"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatalf("decode deliveries: %v (%s)", err, out)
	}
	if len(list.WebhookDeliveries) == 0 {
		t.Fatalf("expected at least one dead-lettered delivery; body %s", out)
	}
	deadID := list.WebhookDeliveries[0].WebhookDeliveryID

	status, out = call(t, ts, http.MethodPost, "/v1/webhookDeliveries/"+deadID+":redeliver", id.New("idem"), "", nil)
	if status != http.StatusOK {
		t.Fatalf("redeliver: status %d body %s", status, out)
	}
	var revived struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(out, &revived); err != nil {
		t.Fatalf("decode redelivered: %v (%s)", err, out)
	}
	if revived.Status != "PENDING" {
		t.Fatalf("redelivered status %q, want PENDING", revived.Status)
	}

	// Redelivering a delivery that is not dead is a failed precondition.
	status, out = call(t, ts, http.MethodPost, "/v1/webhookDeliveries/"+deadID+":redeliver", id.New("idem"), "", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("redeliver a live delivery: status %d, want 400; body %s", status, out)
	}
	if got := errorReason(t, out); got != "WEBHOOK_DELIVERY_NOT_DEAD" {
		t.Fatalf("reason %q, want WEBHOOK_DELIVERY_NOT_DEAD; body %s", got, out)
	}
}
