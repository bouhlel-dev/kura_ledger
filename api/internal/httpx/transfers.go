package httpx

import (
	"net/http"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/service"
)

// transferFilterFields maps AIP-160 field names onto their SQL columns.
var transferFilterFields = map[string]string{
	"kind":          "kind",
	"status":        "status",
	"sourceId":      "source_id",
	"destinationId": "destination_id",
	"currencyCode":  "currency",
	"refundOf":      "refund_of",
}

// transferList is the list response envelope (AIP-132).
type transferList struct {
	Transfers     []transferView `json:"transfers"`
	NextPageToken string         `json:"nextPageToken,omitempty"`
}

// handleListTransfers serves GET /v1/transfers.
func (s *Server) handleListTransfers(w http.ResponseWriter, r *http.Request) {
	page, err := aip.ParsePage(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filter, err := aip.ParseFilter(r.URL.Query().Get("filter"), transferFilterFields)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var args []any
	where := filter.WhereSQL(&args)

	rows, token, err := s.svc.ListTransfers(r.Context(), s.repo(r), where, args, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := transferList{Transfers: make([]transferView, 0, len(rows)), NextPageToken: token}
	for _, t := range rows {
		out.Transfers = append(out.Transfers, newTransferView(t))
	}
	s.writeJSON(w, r, http.StatusOK, out, readMask(r))
}

type createTransferBody struct {
	TransferID    string     `json:"transferId"`
	SourceID      string     `json:"sourceId"`
	DestinationID string     `json:"destinationId"`
	Amount        amountBody `json:"amount"`
}

// handleCreateTransfer serves POST /v1/transfers (AIP-133). The move is
// expressed as a transfer, which is realised in the ledger as one balanced
// journal of a debit and a credit.
func (s *Server) handleCreateTransfer(w http.ResponseWriter, r *http.Request) {
	var body createTransferBody
	if err := decodeJSON(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	transfer, err := s.svc.Transfer(r.Context(), s.repo(r), service.TransferRequest{
		TransferID:    body.TransferID,
		SourceID:      body.SourceID,
		DestinationID: body.DestinationID,
		AmountMinor:   int64(body.Amount.MinorUnits),
		Currency:      body.Amount.CurrencyCode,
		Actor:         actor.id,
		RequestID:     aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "transfers/"+transfer.ID)
	s.writeJSON(w, r, http.StatusCreated, newTransferView(transfer), readMask(r))
}

// handleGetTransfer serves GET /v1/transfers/{transfer} (AIP-131). The
// :refund custom method is dispatched from the same route.
func (s *Server) handleGetTransfer(w http.ResponseWriter, r *http.Request) {
	transferID, verb := splitVerb(r.PathValue("transfer"))
	if verb != "" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	transfer, err := s.svc.GetTransfer(r.Context(), s.repo(r), transferID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newTransferView(transfer), readMask(r))
}

type convertTransferBody struct {
	TransferID    string     `json:"transferId"`
	SourceID      string     `json:"sourceId"`
	DestinationID string     `json:"destinationId"`
	Amount        amountBody `json:"amount"`
}

// handleConvertTransfer serves POST /v1/transfers:convert (AIP-136), Kura's
// cross-currency transfer. It converts the source amount at the stored rate and
// returns the transfer, whose destinationAmount and rate are recorded.
func (s *Server) handleConvertTransfer(w http.ResponseWriter, r *http.Request) {
	var body convertTransferBody
	if err := decodeJSON(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	transfer, err := s.svc.FXTransfer(r.Context(), s.repo(r), service.FXTransferRequest{
		TransferID:    body.TransferID,
		SourceID:      body.SourceID,
		DestinationID: body.DestinationID,
		AmountMinor:   int64(body.Amount.MinorUnits),
		Currency:      body.Amount.CurrencyCode,
		Actor:         actor.id,
		RequestID:     aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "transfers/"+transfer.ID)
	s.writeJSON(w, r, http.StatusCreated, newTransferView(transfer), readMask(r))
}

// handleTransferAction dispatches the AIP-136 custom method :refund on a
// transfer.
func (s *Server) handleTransferAction(w http.ResponseWriter, r *http.Request) {
	transferID, verb := splitVerb(r.PathValue("transfer"))
	switch verb {
	case "refund":
		s.handleRefundTransfer(w, r, transferID)
	default:
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
	}
}

type refundTransferBody struct {
	RefundID string      `json:"refundId"`
	Amount   *amountBody `json:"amount"`
}

// handleRefundTransfer implements POST /v1/transfers/{transfer}:refund. An
// absent amount refunds everything still refundable.
func (s *Server) handleRefundTransfer(w http.ResponseWriter, r *http.Request, transferID string) {
	var body refundTransferBody
	if err := decodeJSONOpt(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	var amount int64
	if body.Amount != nil {
		amount = int64(body.Amount.MinorUnits)
	}
	actor, _ := actorFrom(r.Context())
	refund, err := s.svc.Refund(r.Context(), s.repo(r), service.RefundRequest{
		TransferID:  transferID,
		RefundID:    body.RefundID,
		AmountMinor: amount,
		Actor:       actor.id,
		RequestID:   aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "transfers/"+refund.ID)
	s.writeJSON(w, r, http.StatusCreated, newTransferView(refund), readMask(r))
}
