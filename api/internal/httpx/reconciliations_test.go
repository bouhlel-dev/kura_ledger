package httpx_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/reconcile"
	"github.com/kura-project/kura/api/internal/service"
	"github.com/kura-project/kura/api/internal/store"
)

// runReconciliations drains every PENDING reconciliation operation so a test
// can assert on the report the worker would have produced.
func runReconciliations(t *testing.T, st *store.Store) {
	t.Helper()
	r := reconcile.NewRunner(st, service.New(), discardLogger())
	r.SetBatch(100)
	for i := 0; i < 100; i++ {
		n, err := r.RunOnce(context.Background())
		if err != nil {
			t.Fatalf("run reconciliation: %v", err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("reconciliation runner did not drain its backlog")
}

// depositForTransfer creates a funded account and returns its id and the
// transfer id of the deposit, so a settlement file can reference a real move.
func depositForTransfer(t *testing.T, ts *httptest.Server, currency string, amount int64) (accountID, transferID string) {
	t.Helper()
	accountID = id.New("acct")
	if status, out := call(t, ts, http.MethodPost, "/v1/accounts", id.New("idem"),
		fmt.Sprintf(`{"accountId":%q,"type":"LIABILITY","currencyCode":%q}`, accountID, currency), nil); status != http.StatusCreated {
		t.Fatalf("create account: status %d body %s", status, out)
	}
	status, out := call(t, ts, http.MethodPost, "/v1/accounts/"+accountID+":deposit", id.New("idem"),
		fmt.Sprintf(`{"amount":{"currencyCode":%q,"minorUnits":"%d"}}`, currency, amount), nil)
	if status != http.StatusCreated {
		t.Fatalf("deposit: status %d body %s", status, out)
	}
	var transfer struct {
		TransferID string `json:"transferId"`
	}
	if err := json.Unmarshal(out, &transfer); err != nil {
		t.Fatalf("decode transfer: %v (%s)", err, out)
	}
	return accountID, transfer.TransferID
}

// operationResp is the subset of an Operation view the tests read.
type operationResp struct {
	OperationID string `json:"operationId"`
	State       string `json:"state"`
	Done        bool   `json:"done"`
	Response    struct {
		ReconciliationID string `json:"reconciliationId"`
	} `json:"response"`
}

// reconciliationResp is the subset of a reconciliation view the tests read.
type reconciliationResp struct {
	ReconciliationID   string          `json:"reconciliationId"`
	Status             string          `json:"status"`
	TotalDebits        string          `json:"totalDebits"`
	TotalCredits       string          `json:"totalCredits"`
	SnapshotDriftCount int             `json:"snapshotDriftCount"`
	SettlementMismatch int             `json:"settlementMismatchCount"`
	Details            json.RawMessage `json:"details"`
}

// TestReconciliationValidation checks a malformed settlement file fails the
// request synchronously, with the documented reason, instead of the worker.
func TestReconciliationValidation(t *testing.T) {
	ts, _ := newTestServer(t)

	status, out := call(t, ts, http.MethodPost, "/v1/reconciliations", id.New("idem"),
		`{"settlementCsv":"this is not a settlement file"}`, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("status %d, want 400; body %s", status, out)
	}
	if got := errorReason(t, out); got != "INVALID_SETTLEMENT_CSV" {
		t.Fatalf("reason %q, want INVALID_SETTLEMENT_CSV; body %s", got, out)
	}

	status, out = call(t, ts, http.MethodGet, "/v1/operations/op-doesnotexist", "", "", nil)
	if status != http.StatusNotFound {
		t.Fatalf("get unknown operation: status %d, want 404; body %s", status, out)
	}
	if got := errorReason(t, out); got != "OPERATION_NOT_FOUND" {
		t.Fatalf("reason %q, want OPERATION_NOT_FOUND; body %s", got, out)
	}
}

// TestReconciliationRun starts a run through the API, executes it with the
// worker's runner, then reads the finished Operation and its report. The
// settlement file matches one real transfer and one unknown transfer, so the
// run must report exactly one settlement mismatch.
func TestReconciliationRun(t *testing.T) {
	ts, st := newTestServer(t)

	_, transferID := depositForTransfer(t, ts, "USD", 1234)

	csv := fmt.Sprintf("transfer_id,amount_minor,currency\n%s,1234,USD\ntr-unknown,1,USD\n", transferID)
	body, _ := json.Marshal(map[string]string{"settlementCsv": csv})

	status, out := call(t, ts, http.MethodPost, "/v1/reconciliations", id.New("idem"), string(body), nil)
	if status != http.StatusOK {
		t.Fatalf("start reconciliation: status %d body %s", status, out)
	}
	var op operationResp
	if err := json.Unmarshal(out, &op); err != nil {
		t.Fatalf("decode operation: %v (%s)", err, out)
	}
	if op.State != "PENDING" {
		t.Fatalf("new operation state %q, want PENDING", op.State)
	}

	runReconciliations(t, st)

	status, out = call(t, ts, http.MethodGet, "/v1/operations/"+op.OperationID, "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("get operation: status %d body %s", status, out)
	}
	if err := json.Unmarshal(out, &op); err != nil {
		t.Fatalf("decode operation: %v (%s)", err, out)
	}
	if op.State != "DONE" || !op.Done {
		t.Fatalf("operation state %q done=%v, want DONE/true; body %s", op.State, op.Done, out)
	}
	if op.Response.ReconciliationID == "" {
		t.Fatalf("completed operation carries no reconciliation id; body %s", out)
	}

	status, out = call(t, ts, http.MethodGet, "/v1/reconciliations/"+op.Response.ReconciliationID, "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("get reconciliation: status %d body %s", status, out)
	}
	var rec reconciliationResp
	if err := json.Unmarshal(out, &rec); err != nil {
		t.Fatalf("decode reconciliation: %v (%s)", err, out)
	}
	if rec.Status != "COMPLETED" {
		t.Fatalf("reconciliation status %q, want COMPLETED", rec.Status)
	}
	if rec.TotalDebits != rec.TotalCredits {
		t.Fatalf("ledger does not balance: debits %s credits %s", rec.TotalDebits, rec.TotalCredits)
	}
	if rec.SnapshotDriftCount != 0 {
		t.Fatalf("snapshot drift %d, want 0", rec.SnapshotDriftCount)
	}
	if rec.SettlementMismatch != 1 {
		t.Fatalf("settlement mismatches %d, want 1; body %s", rec.SettlementMismatch, out)
	}
	var details struct {
		Balanced   bool `json:"balanced"`
		Settlement *struct {
			Rows       int `json:"rows"`
			Mismatches []struct {
				TransferID string `json:"transferId"`
				Reason     string `json:"reason"`
			} `json:"mismatches"`
		} `json:"settlement"`
	}
	if err := json.Unmarshal(rec.Details, &details); err != nil {
		t.Fatalf("decode details: %v (%s)", err, rec.Details)
	}
	if details.Balanced {
		t.Fatalf("a run with a settlement mismatch must not be balanced; details %s", rec.Details)
	}
	if details.Settlement == nil || details.Settlement.Rows != 2 {
		t.Fatalf("expected 2 settlement rows in details; got %s", rec.Details)
	}
	if len(details.Settlement.Mismatches) != 1 || details.Settlement.Mismatches[0].Reason != "unknown_transfer" {
		t.Fatalf("expected one unknown_transfer mismatch; got %s", rec.Details)
	}
}

// TestReconciliationDetectsSnapshotDrift corrupts the materialised snapshot
// cache for one account and checks the run reports the drift, because the entry
// log (not the cache) is the truth.
func TestReconciliationDetectsSnapshotDrift(t *testing.T) {
	ts, st := newTestServer(t)
	ctx := context.Background()

	accountID, _ := depositForTransfer(t, ts, "EUR", 500)

	// A snapshot that claims a balance the entry log does not support.
	if _, err := st.Pool().Exec(ctx,
		`INSERT INTO balance_snapshots (account_id, upto_seq, balance_minor) VALUES ($1, 0, 999999)`,
		accountID); err != nil {
		t.Fatalf("insert drift snapshot: %v", err)
	}
	t.Cleanup(func() {
		_, _ = st.Pool().Exec(context.Background(),
			`DELETE FROM balance_snapshots WHERE account_id = $1`, accountID)
	})

	status, out := call(t, ts, http.MethodPost, "/v1/reconciliations", id.New("idem"), `{}`, nil)
	if status != http.StatusOK {
		t.Fatalf("start reconciliation: status %d body %s", status, out)
	}
	var op operationResp
	if err := json.Unmarshal(out, &op); err != nil {
		t.Fatalf("decode operation: %v (%s)", err, out)
	}

	runReconciliations(t, st)

	status, out = call(t, ts, http.MethodGet, "/v1/reconciliations?filter="+
		url.QueryEscape("operationId="+op.OperationID), "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("list reconciliations: status %d body %s", status, out)
	}
	var list struct {
		Reconciliations []reconciliationResp `json:"reconciliations"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatalf("decode reconciliation list: %v (%s)", err, out)
	}
	if len(list.Reconciliations) != 1 {
		t.Fatalf("expected 1 reconciliation for the operation; body %s", out)
	}
	rec := list.Reconciliations[0]
	if rec.SnapshotDriftCount == 0 {
		t.Fatalf("expected snapshot drift to be reported; body %s", out)
	}
	var details struct {
		Balanced       bool `json:"balanced"`
		SnapshotDrifts []struct {
			AccountID     string `json:"accountId"`
			SnapshotMinor string `json:"snapshotMinor"`
		} `json:"snapshotDrifts"`
	}
	if err := json.Unmarshal(rec.Details, &details); err != nil {
		t.Fatalf("decode details: %v (%s)", err, rec.Details)
	}
	if details.Balanced {
		t.Fatalf("a run with snapshot drift must not be balanced; details %s", rec.Details)
	}
	found := false
	for _, d := range details.SnapshotDrifts {
		if d.AccountID == accountID {
			found = true
		}
	}
	if !found {
		t.Fatalf("drift for account %s not listed; details %s", accountID, rec.Details)
	}
}
