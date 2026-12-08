package service

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/store"
)

// OperationKindReconcile is the operation kind the worker claims to run a
// reconciliation.
const OperationKindReconcile = "reconcile"

// maxSnapshotDriftDetails bounds the drift rows kept in a report so a corrupt
// cache cannot turn one check into an unbounded response.
const maxSnapshotDriftDetails = 1000

// settlementInput is the JSON stored on a reconciliation operation. Keeping the
// request on the operation lets the worker run it later, without the client
// holding a request open (AIP-151).
type settlementInput struct {
	SettlementCSV string `json:"settlementCsv"`
}

// StartReconciliationRequest starts a reconciliation run.
type StartReconciliationRequest struct {
	SettlementCSV string // optional external settlement file to match against
	Actor         string
	RequestID     string
}

// StartReconciliation validates the optional settlement file and records a
// PENDING operation. It returns the operation, not the report: the run happens
// asynchronously in the worker, so the client polls GET /v1/operations/{id}.
func (s *Service) StartReconciliation(ctx context.Context, q store.Repo, req StartReconciliationRequest) (*store.Operation, error) {
	input := settlementInput{SettlementCSV: req.SettlementCSV}
	if req.SettlementCSV != "" {
		if _, err := parseSettlement(req.SettlementCSV); err != nil {
			return nil, aip.New(aip.CodeInvalidArgument, "INVALID_SETTLEMENT_CSV", err.Error())
		}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, internal(ctx, err)
	}
	op := &store.Operation{
		ID:        id.New("op"),
		Kind:      OperationKindReconcile,
		Input:     raw,
		RequestID: req.RequestID,
	}
	if err := q.CreateOperation(ctx, op); err != nil {
		return nil, internal(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "reconciliations.start", "operations/"+op.ID, req.RequestID, nil,
		map[string]any{"kind": op.Kind, "hasSettlement": req.SettlementCSV != ""})
	return op, nil
}

// GetOperation returns one long-running operation.
func (s *Service) GetOperation(ctx context.Context, q store.Repo, operationID string) (*store.Operation, error) {
	op, err := q.GetOperation(ctx, operationID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "OPERATION_NOT_FOUND", operationID)
		}
		return nil, internal(ctx, err)
	}
	return op, nil
}

// ListOperations returns one page of operations.
func (s *Service) ListOperations(ctx context.Context, q store.Repo, where string, args []any, page aip.Page) ([]*store.Operation, string, error) {
	rows, err := q.ListOperations(ctx, where, args, page.After, page.Size)
	if err != nil {
		return nil, "", internal(ctx, err)
	}
	token := ""
	if len(rows) > page.Size {
		rows, token = rows[:page.Size], aip.EncodeToken(rows[page.Size-1].ID)
	}
	return rows, token, nil
}

// GetReconciliation returns one stored report.
func (s *Service) GetReconciliation(ctx context.Context, q store.Repo, reconciliationID string) (*store.Reconciliation, error) {
	r, err := q.GetReconciliation(ctx, reconciliationID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "RECONCILIATION_NOT_FOUND", reconciliationID)
		}
		return nil, internal(ctx, err)
	}
	return r, nil
}

// ListReconciliations returns one page of reports.
func (s *Service) ListReconciliations(ctx context.Context, q store.Repo, where string, args []any, page aip.Page) ([]*store.Reconciliation, string, error) {
	rows, err := q.ListReconciliations(ctx, where, args, page.After, page.Size)
	if err != nil {
		return nil, "", internal(ctx, err)
	}
	token := ""
	if len(rows) > page.Size {
		rows, token = rows[:page.Size], aip.EncodeToken(rows[page.Size-1].ID)
	}
	return rows, token, nil
}

// currencyDetail is the debit/credit totals of one currency, with amounts as
// strings of minor units so a 64-bit value survives any JSON parser.
type currencyDetail struct {
	Currency string `json:"currency"`
	Debits   string `json:"debits"`
	Credits  string `json:"credits"`
}

// snapshotDriftDetail is one materialised balance that disagrees with the entry
// log it was derived from.
type snapshotDriftDetail struct {
	AccountID     string `json:"accountId"`
	UptoSeq       int64  `json:"uptoSeq"`
	SnapshotMinor string `json:"snapshotMinor"`
	DerivedMinor  string `json:"derivedMinor"`
}

// settlementMismatch is one row of the external settlement file that does not
// agree with the recorded transfer.
type settlementMismatch struct {
	TransferID string `json:"transferId"`
	Reason     string `json:"reason"`
}

// settlementDetail summarises the external settlement check.
type settlementDetail struct {
	Rows       int                  `json:"rows"`
	Mismatches []settlementMismatch `json:"mismatches"`
}

// reconcileDetails is the immutable body of a reconciliation report.
type reconcileDetails struct {
	Balanced       bool                  `json:"balanced"`
	Currencies     []currencyDetail      `json:"currencies"`
	Imbalances     []currencyDetail      `json:"imbalances"`
	SnapshotDrifts []snapshotDriftDetail `json:"snapshotDrifts"`
	Settlement     *settlementDetail     `json:"settlement,omitempty"`
}

// RunReconciliation performs the three checks and returns the report to store:
// the ledger balances per currency, every materialised snapshot agrees with the
// entry log, and every row of the external settlement file matches a transfer.
//
// The ledger is the source of truth, so a finding is reported rather than
// raised: a balanced, drift-free, matching run yields status COMPLETED with
// Balanced true. Only an internal failure (a database error) yields FAILED and a
// non-nil error, so a caller can fail the enclosing operation.
func (s *Service) RunReconciliation(ctx context.Context, q store.Repo, op *store.Operation) (*store.Reconciliation, error) {
	rep := &store.Reconciliation{ID: id.New("rec"), OperationID: &op.ID, Status: "COMPLETED"}
	details := reconcileDetails{
		Currencies:     []currencyDetail{},
		Imbalances:     []currencyDetail{},
		SnapshotDrifts: []snapshotDriftDetail{},
	}

	var input settlementInput
	if len(op.Input) > 0 {
		// The input was written by StartReconciliation, so a decode failure is
		// an internal fault rather than bad client data.
		if err := json.Unmarshal(op.Input, &input); err != nil {
			return s.failRun(ctx, rep, err)
		}
	}

	totals, err := q.CurrencyTotals(ctx)
	if err != nil {
		return s.failRun(ctx, rep, err)
	}
	for _, t := range totals {
		d := currencyDetail{
			Currency: t.Currency,
			Debits:   strconv.FormatInt(t.Debits, 10),
			Credits:  strconv.FormatInt(t.Credits, 10),
		}
		details.Currencies = append(details.Currencies, d)
		rep.TotalDebits += t.Debits
		rep.TotalCredits += t.Credits
		if t.Debits != t.Credits {
			details.Imbalances = append(details.Imbalances, d)
		}
	}

	drifts, err := q.SnapshotDrift(ctx, maxSnapshotDriftDetails)
	if err != nil {
		return s.failRun(ctx, rep, err)
	}
	rep.SnapshotDrift = len(drifts)
	for _, dr := range drifts {
		details.SnapshotDrifts = append(details.SnapshotDrifts, snapshotDriftDetail{
			AccountID:     dr.AccountID,
			UptoSeq:       dr.UptoSeq,
			SnapshotMinor: strconv.FormatInt(dr.SnapshotMinor, 10),
			DerivedMinor:  strconv.FormatInt(dr.DerivedMinor, 10),
		})
	}

	if input.SettlementCSV != "" {
		rows, err := parseSettlement(input.SettlementCSV)
		if err != nil {
			return s.failRun(ctx, rep, err)
		}
		mismatches, err := s.checkSettlement(ctx, q, rows)
		if err != nil {
			return s.failRun(ctx, rep, err)
		}
		rep.CSVMismatches = len(mismatches)
		details.Settlement = &settlementDetail{Rows: len(rows), Mismatches: mismatches}
	}

	details.Balanced = len(details.Imbalances) == 0 && rep.SnapshotDrift == 0 && rep.CSVMismatches == 0
	body, err := json.Marshal(details)
	if err != nil {
		return s.failRun(ctx, rep, err)
	}
	rep.Details = body
	return rep, nil
}

// checkSettlement compares the external settlement file against the recorded
// transfers, returning one mismatch per disagreeing or unknown row.
func (s *Service) checkSettlement(ctx context.Context, q store.Repo, rows []settlementRow) ([]settlementMismatch, error) {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.TransferID)
	}
	byID, err := q.TransfersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	mismatches := []settlementMismatch{}
	for _, r := range rows {
		t, ok := byID[r.TransferID]
		switch {
		case !ok:
			mismatches = append(mismatches, settlementMismatch{TransferID: r.TransferID, Reason: "unknown_transfer"})
		case t.AmountMinor != r.AmountMinor:
			mismatches = append(mismatches, settlementMismatch{TransferID: r.TransferID, Reason: "amount_mismatch"})
		case t.Currency != r.Currency:
			mismatches = append(mismatches, settlementMismatch{TransferID: r.TransferID, Reason: "currency_mismatch"})
		}
	}
	return mismatches, nil
}

// failRun records an internal failure on the report and returns the error so
// the enclosing operation can be failed.
func (s *Service) failRun(ctx context.Context, rep *store.Reconciliation, cause error) (*store.Reconciliation, error) {
	rep.Status = "FAILED"
	body, _ := json.Marshal(map[string]any{"balanced": false, "error": cause.Error()})
	rep.Details = body
	return rep, internal(ctx, cause)
}

// settlementRow is one line of an external settlement file.
type settlementRow struct {
	TransferID  string
	AmountMinor int64
	Currency    string
}

// parseSettlement reads an external settlement file. The format is a header row
// followed by one line per transfer: transfer_id,amount_minor,currency. It is
// validated when the operation starts, so a malformed file fails the request
// instead of the worker.
func parseSettlement(csvText string) ([]settlementRow, error) {
	r := csv.NewReader(strings.NewReader(csvText))
	r.TrimLeadingSpace = true
	r.FieldsPerRecord = 3
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("the settlement file is not valid CSV: %v", err)
	}
	if len(records) == 0 {
		return nil, errors.New("the settlement file is empty")
	}
	head := records[0]
	if !strings.EqualFold(strings.TrimSpace(head[0]), "transfer_id") ||
		!strings.EqualFold(strings.TrimSpace(head[1]), "amount_minor") ||
		!strings.EqualFold(strings.TrimSpace(head[2]), "currency") {
		return nil, errors.New("the settlement file must start with the header transfer_id,amount_minor,currency")
	}
	out := make([]settlementRow, 0, len(records)-1)
	for i, rec := range records[1:] {
		amount, err := strconv.ParseInt(strings.TrimSpace(rec[1]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("row %d: amount_minor must be an integer", i+2)
		}
		out = append(out, settlementRow{
			TransferID:  strings.TrimSpace(rec[0]),
			AmountMinor: amount,
			Currency:    strings.ToUpper(strings.TrimSpace(rec[2])),
		})
	}
	return out, nil
}
