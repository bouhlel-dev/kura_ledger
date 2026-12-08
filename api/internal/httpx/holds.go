package httpx

import (
	"net/http"
	"time"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/service"
)

// holdFilterFields maps AIP-160 field names onto their SQL columns.
var holdFilterFields = map[string]string{
	"accountId":    "account_id",
	"status":       "status",
	"currencyCode": "currency",
}

// holdList is the list response envelope (AIP-132).
type holdList struct {
	Holds         []holdView `json:"holds"`
	NextPageToken string     `json:"nextPageToken,omitempty"`
}

// handleListHolds serves GET /v1/holds.
func (s *Server) handleListHolds(w http.ResponseWriter, r *http.Request) {
	page, err := aip.ParsePage(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filter, err := aip.ParseFilter(r.URL.Query().Get("filter"), holdFilterFields)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var args []any
	where := filter.WhereSQL(&args)

	rows, token, err := s.svc.ListHolds(r.Context(), s.repo(r), where, args, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := holdList{Holds: make([]holdView, 0, len(rows)), NextPageToken: token}
	for _, h := range rows {
		out.Holds = append(out.Holds, newHoldView(h))
	}
	s.writeJSON(w, r, http.StatusOK, out, readMask(r))
}

type createHoldBody struct {
	HoldID     string     `json:"holdId"`
	AccountID  string     `json:"accountId"`
	Amount     amountBody `json:"amount"`
	ExpireTime string     `json:"expireTime"`
}

// handleCreateHold serves POST /v1/holds (AIP-133). A hold reserves funds on an
// account without moving them, so the account's available balance drops while
// its ledger balance is unchanged.
func (s *Server) handleCreateHold(w http.ResponseWriter, r *http.Request) {
	var body createHoldBody
	if err := decodeJSON(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	var expiresAt *time.Time
	if body.ExpireTime != "" {
		t, err := time.Parse(time.RFC3339, body.ExpireTime)
		if err != nil {
			s.fail(w, r, aip.New(aip.CodeInvalidArgument, "INVALID_FIELD_VALUE", "expireTime", body.ExpireTime))
			return
		}
		expiresAt = &t
	}
	actor, _ := actorFrom(r.Context())
	hold, err := s.svc.CreateHold(r.Context(), s.repo(r), service.HoldRequest{
		HoldID:      body.HoldID,
		AccountID:   body.AccountID,
		AmountMinor: int64(body.Amount.MinorUnits),
		Currency:    body.Amount.CurrencyCode,
		ExpiresAt:   expiresAt,
		Actor:       actor.id,
		RequestID:   aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "holds/"+hold.ID)
	s.writeJSON(w, r, http.StatusCreated, newHoldView(hold), readMask(r))
}

// handleGetHold serves GET /v1/holds/{hold} (AIP-131). The :capture and
// :release custom methods are dispatched from POST on the same route.
func (s *Server) handleGetHold(w http.ResponseWriter, r *http.Request) {
	holdID, verb := splitVerb(r.PathValue("hold"))
	if verb != "" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	hold, err := s.svc.GetHold(r.Context(), s.repo(r), holdID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newHoldView(hold), readMask(r))
}

// handleHoldAction dispatches the AIP-136 custom methods :capture and :release.
func (s *Server) handleHoldAction(w http.ResponseWriter, r *http.Request) {
	holdID, verb := splitVerb(r.PathValue("hold"))
	switch verb {
	case "capture":
		s.handleCaptureHold(w, r, holdID)
	case "release":
		s.handleReleaseHold(w, r, holdID)
	default:
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
	}
}

type captureHoldBody struct {
	Amount amountBody `json:"amount"`
}

// handleCaptureHold implements POST /v1/holds/{hold}:capture. Omitting the
// amount captures the whole hold; a smaller amount captures that much and
// releases the remainder.
func (s *Server) handleCaptureHold(w http.ResponseWriter, r *http.Request, holdID string) {
	var body captureHoldBody
	if err := decodeJSONOpt(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	hold, err := s.svc.CaptureHold(r.Context(), s.repo(r), service.CaptureHoldRequest{
		HoldID:      holdID,
		AmountMinor: int64(body.Amount.MinorUnits),
		Actor:       actor.id,
		RequestID:   aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "holds/"+hold.ID)
	s.writeJSON(w, r, http.StatusOK, newHoldView(hold), readMask(r))
}

// handleReleaseHold implements POST /v1/holds/{hold}:release. No money moves,
// so no journal is posted.
func (s *Server) handleReleaseHold(w http.ResponseWriter, r *http.Request, holdID string) {
	actor, _ := actorFrom(r.Context())
	hold, err := s.svc.ReleaseHold(r.Context(), s.repo(r), holdID, actor.id, aip.RequestIDFrom(r.Context()))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "holds/"+hold.ID)
	s.writeJSON(w, r, http.StatusOK, newHoldView(hold), readMask(r))
}
