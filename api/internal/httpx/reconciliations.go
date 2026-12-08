package httpx

import (
	"net/http"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/service"
)

// operationFilterFields maps AIP-160 field names onto their SQL columns.
var operationFilterFields = map[string]string{
	"kind":  "kind",
	"state": "state",
}

// reconciliationFilterFields maps AIP-160 field names onto their SQL columns.
var reconciliationFilterFields = map[string]string{
	"status":      "status",
	"operationId": "operation_id",
}

// operationList is the list response envelope (AIP-132).
type operationList struct {
	Operations    []operationView `json:"operations"`
	NextPageToken string          `json:"nextPageToken,omitempty"`
}

// handleListOperations serves GET /v1/operations.
func (s *Server) handleListOperations(w http.ResponseWriter, r *http.Request) {
	page, err := aip.ParsePage(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filter, err := aip.ParseFilter(r.URL.Query().Get("filter"), operationFilterFields)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var args []any
	where := filter.WhereSQL(&args)

	rows, token, err := s.svc.ListOperations(r.Context(), s.repo(r), where, args, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := operationList{Operations: make([]operationView, 0, len(rows)), NextPageToken: token}
	for _, o := range rows {
		out.Operations = append(out.Operations, newOperationView(o))
	}
	s.writeJSON(w, r, http.StatusOK, out, readMask(r))
}

// handleGetOperation serves GET /v1/operations/{operation}. A client polls this
// after starting a reconciliation until Done is true.
func (s *Server) handleGetOperation(w http.ResponseWriter, r *http.Request) {
	operationID, verb := splitVerb(r.PathValue("operation"))
	if verb != "" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	op, err := s.svc.GetOperation(r.Context(), s.repo(r), operationID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newOperationView(op), readMask(r))
}

// reconciliationList is the list response envelope (AIP-132).
type reconciliationList struct {
	Reconciliations []reconciliationView `json:"reconciliations"`
	NextPageToken   string               `json:"nextPageToken,omitempty"`
}

// handleListReconciliations serves GET /v1/reconciliations.
func (s *Server) handleListReconciliations(w http.ResponseWriter, r *http.Request) {
	page, err := aip.ParsePage(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filter, err := aip.ParseFilter(r.URL.Query().Get("filter"), reconciliationFilterFields)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var args []any
	where := filter.WhereSQL(&args)

	rows, token, err := s.svc.ListReconciliations(r.Context(), s.repo(r), where, args, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := reconciliationList{Reconciliations: make([]reconciliationView, 0, len(rows)), NextPageToken: token}
	for _, rec := range rows {
		out.Reconciliations = append(out.Reconciliations, newReconciliationView(rec))
	}
	s.writeJSON(w, r, http.StatusOK, out, readMask(r))
}

// handleGetReconciliation serves GET /v1/reconciliations/{reconciliation}.
func (s *Server) handleGetReconciliation(w http.ResponseWriter, r *http.Request) {
	reconciliationID, verb := splitVerb(r.PathValue("reconciliation"))
	if verb != "" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	rec, err := s.svc.GetReconciliation(r.Context(), s.repo(r), reconciliationID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newReconciliationView(rec), readMask(r))
}

type startReconciliationBody struct {
	SettlementCSV string `json:"settlementCsv"`
}

// handleStartReconciliation serves POST /v1/reconciliations. It is a
// long-running operation (AIP-151): the request records the work and returns an
// Operation immediately, and the worker runs it and stores the report. The
// optional settlementCsv is validated here so a malformed file fails at once.
func (s *Server) handleStartReconciliation(w http.ResponseWriter, r *http.Request) {
	var body startReconciliationBody
	if err := decodeJSONOpt(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	op, err := s.svc.StartReconciliation(r.Context(), s.repo(r), service.StartReconciliationRequest{
		SettlementCSV: body.SettlementCSV,
		Actor:         actor.id,
		RequestID:     aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "operations/"+op.ID)
	s.writeJSON(w, r, http.StatusOK, newOperationView(op), readMask(r))
}
