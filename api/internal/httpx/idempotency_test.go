package httpx_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/kura-project/kura/api/internal/httpx"
	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/store"
)

// demoKey is the API key inserted by migrations/seed.sql. Its SHA-256 is what
// the api_keys table stores.
const demoKey = "kura_dev_key_2f8a1c9e4b7d6a3f"

// newTestServer spins up the real handler against the database named by
// KURA_TEST_DATABASE_URL, applying migrations and seed data first. The test is
// skipped when that variable is unset so a plain `go test ./...` still passes
// without a database.
func newTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	dsn := os.Getenv("KURA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set KURA_TEST_DATABASE_URL to run the API integration tests")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := st.Migrate(ctx); err != nil {
		st.Close()
		t.Fatalf("migrate: %v", err)
	}
	srv := httpx.NewServer(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		st.Close()
	})
	return ts, st
}

// call performs one API request and returns the status code and body.
func call(t *testing.T, ts *httptest.Server, method, path, idemKey, body string, headers map[string]string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+demoKey)
	req.Header.Set("Content-Type", "application/json")
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, out
}

type accountResp struct {
	AccountID string `json:"accountId"`
}

// TestIdempotentCreateUnderConcurrency fires the same create request many
// times at once with one Idempotency-Key. Exactly one account may exist, so
// every response must be the same 201 carrying the same account id: a second
// effect would either conflict (409) or create a different id.
func TestIdempotentCreateUnderConcurrency(t *testing.T) {
	ts, _ := newTestServer(t)

	accountID := id.New("acct")
	key := id.New("idem")
	body := fmt.Sprintf(`{"accountId":%q,"type":"LIABILITY","currencyCode":"USD","ownerId":"usr-idem"}`, accountID)

	const n = 32
	var (
		wg       sync.WaitGroup
		start    = make(chan struct{})
		mu       sync.Mutex
		statuses = make([]int, 0, n)
		ids      = map[string]int{}
	)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			status, out := call(t, ts, http.MethodPost, "/v1/accounts", key, body, nil)
			var parsed accountResp
			_ = json.Unmarshal(out, &parsed)
			mu.Lock()
			statuses = append(statuses, status)
			ids[parsed.AccountID]++
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()

	for i, s := range statuses {
		if s != http.StatusCreated {
			t.Fatalf("request %d: got status %d, want 201 (exactly one effect means every duplicate replays the 201)", i, s)
		}
	}
	if len(ids) != 1 {
		t.Fatalf("got %d distinct account ids in responses, want 1: %v", len(ids), ids)
	}
	if ids[accountID] != n {
		t.Fatalf("account id %s appeared %d times, want %d", accountID, ids[accountID], n)
	}
}

// TestIdempotentTransferAppliedOnce runs the same deposit concurrently with one
// key and checks the wallet moved by the amount exactly once.
func TestIdempotentTransferAppliedOnce(t *testing.T) {
	ts, st := newTestServer(t)
	ctx := context.Background()

	accountID := id.New("acct")
	createBody := fmt.Sprintf(`{"accountId":%q,"type":"LIABILITY","currencyCode":"USD"}`, accountID)
	if status, out := call(t, ts, http.MethodPost, "/v1/accounts", id.New("idem"), createBody, nil); status != http.StatusCreated {
		t.Fatalf("create account: status %d body %s", status, out)
	}

	key := id.New("idem")
	const amount = 700 // 7.00 USD
	depositBody := fmt.Sprintf(`{"amount":{"currencyCode":"USD","minorUnits":"%d"}}`, amount)

	const n = 24
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			status, out := call(t, ts, http.MethodPost, "/v1/accounts/"+accountID+":deposit", key, depositBody, nil)
			if status != http.StatusCreated {
				errs <- fmt.Sprintf("status %d: %s", status, out)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("duplicate deposit failed: %s", e)
	}

	balances, err := st.BalancesFor(ctx, []string{accountID})
	if err != nil {
		t.Fatalf("balances: %v", err)
	}
	if got := balances[accountID]; got != amount {
		t.Fatalf("balance after %d concurrent identical deposits = %d, want %d (the effect must apply exactly once)", n, got, amount)
	}
}

// TestIdempotencyKeyReuseConflicts checks that the same key with a different
// payload is rejected with ALREADY_EXISTS and the IDEMPOTENCY_KEY_REUSED reason.
func TestIdempotencyKeyReuseConflicts(t *testing.T) {
	ts, _ := newTestServer(t)
	key := id.New("idem")

	first := fmt.Sprintf(`{"accountId":%q,"type":"LIABILITY","currencyCode":"USD"}`, id.New("acct"))
	if status, out := call(t, ts, http.MethodPost, "/v1/accounts", key, first, nil); status != http.StatusCreated {
		t.Fatalf("first create: status %d body %s", status, out)
	}

	second := fmt.Sprintf(`{"accountId":%q,"type":"LIABILITY","currencyCode":"EUR"}`, id.New("acct"))
	status, out := call(t, ts, http.MethodPost, "/v1/accounts", key, second, nil)
	if status != http.StatusConflict {
		t.Fatalf("reused key: status %d, want 409; body %s", status, out)
	}
	var envelope struct {
		Error struct {
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(out, &envelope); err != nil {
		t.Fatalf("decode error body: %v (%s)", err, out)
	}
	for _, d := range envelope.Error.Details {
		if d.Reason == "IDEMPOTENCY_KEY_REUSED" {
			return
		}
	}
	t.Fatalf("expected an ErrorInfo with reason IDEMPOTENCY_KEY_REUSED; body %s", out)
}
