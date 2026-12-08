package service

import (
	"context"
	"errors"
	"strings"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/money"
	"github.com/kura-project/kura/api/internal/store"
)

// fxPosition is Kura's per-currency FX position account. Each currency leg of a
// conversion runs through the position account of that currency, so the journal
// balances per currency instead of netting one currency's debit against
// another's credit.
func fxPosition(currency string) string {
	return "kura-fx-position-" + strings.ToLower(currency)
}

// FXTransferRequest converts funds between two accounts in different currencies.
type FXTransferRequest struct {
	TransferID    string
	SourceID      string
	DestinationID string
	AmountMinor   int64  // debited from the source account, in the source currency
	Currency      string // optional source currency; must match the source account
	Actor         string
	RequestID     string
}

// FXTransfer converts money between two accounts denominated in different
// currencies at the most recent stored rate, rounding the destination amount to
// a minor unit with banker's rounding. Rates are exact rationals, so the only
// loss is the documented rounding step and no floating point is ever involved.
//
// The journal has two per-currency legs (four entries): the source account is
// debited and the source position credited, while the destination position is
// debited and the destination account credited. Because entries are checked per
// currency, each leg balances on its own. A straight conversion books at the
// stored rate, so there is no margin to recognise; the FX gain/loss account is
// used when positions are revalued against the market.
func (s *Service) FXTransfer(ctx context.Context, q store.Repo, req FXTransferRequest) (*store.Transfer, error) {
	if req.SourceID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "sourceId")
	}
	if req.DestinationID == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "destinationId")
	}
	if req.SourceID == req.DestinationID {
		return nil, aip.New(aip.CodeInvalidArgument, "INVALID_FIELD_VALUE", "destinationId",
			"must differ from sourceId")
	}
	if req.AmountMinor <= 0 {
		return nil, aip.New(aip.CodeInvalidArgument, "AMOUNT_NOT_POSITIVE")
	}
	transferID, err := resourceID(req.TransferID, "tr", "transferId")
	if err != nil {
		return nil, err
	}

	source, err := s.GetAccount(ctx, q, req.SourceID)
	if err != nil {
		return nil, err
	}
	dest, err := s.GetAccount(ctx, q, req.DestinationID)
	if err != nil {
		return nil, err
	}
	if req.Currency != "" {
		cur, err := money.Lookup(req.Currency)
		if err != nil {
			return nil, aip.New(aip.CodeInvalidArgument, "UNKNOWN_CURRENCY", req.Currency)
		}
		if cur.Code != source.Currency {
			return nil, aip.New(aip.CodeFailedPrecondition, "CURRENCY_MISMATCH",
				source.ID, source.Currency, cur.Code).WithMeta("account_id", source.ID)
		}
	}
	if source.Currency == dest.Currency {
		return nil, aip.New(aip.CodeInvalidArgument, "INVALID_FIELD_VALUE", "destinationId",
			"must be denominated in a different currency; use POST /v1/transfers for same-currency moves")
	}

	rate, err := q.GetFXRate(ctx, source.Currency, dest.Currency)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeFailedPrecondition, "UNSUPPORTED_CURRENCY_PAIR",
				source.Currency, dest.Currency)
		}
		return nil, internal(ctx, err)
	}
	destAmount, err := money.Convert(req.AmountMinor, rate.RateNum, rate.RateDen, money.RoundHalfEven)
	if err != nil {
		return nil, internal(ctx, err)
	}
	if destAmount <= 0 {
		return nil, aip.New(aip.CodeInvalidArgument, "AMOUNT_TOO_SMALL").
			WithMeta("source_currency", source.Currency).
			WithMeta("destination_currency", dest.Currency)
	}

	journalID := id.New("jr")
	rateNum, rateDen := rate.RateNum, rate.RateDen
	t := &store.Transfer{
		ID:              transferID,
		Kind:            "FX",
		Status:          "COMPLETED",
		SourceID:        &req.SourceID,
		DestinationID:   &req.DestinationID,
		AmountMinor:     req.AmountMinor,
		Currency:        source.Currency,
		DestAmountMinor: &destAmount,
		DestCurrency:    &dest.Currency,
		FXRateNum:       &rateNum,
		FXRateDen:       &rateDen,
		JournalID:       &journalID,
		RequestID:       req.RequestID,
	}
	journal := &store.JournalPost{
		ID:        journalID,
		Kind:      "TRANSFER",
		Currency:  source.Currency,
		RequestID: req.RequestID,
		Entries: []store.PostEntry{
			{AccountID: source.ID, Direction: "DEBIT", Amount: req.AmountMinor, Currency: source.Currency},
			{AccountID: fxPosition(source.Currency), Direction: "CREDIT", Amount: req.AmountMinor, Currency: source.Currency},
			{AccountID: fxPosition(dest.Currency), Direction: "DEBIT", Amount: destAmount, Currency: dest.Currency},
			{AccountID: dest.ID, Direction: "CREDIT", Amount: destAmount, Currency: dest.Currency},
		},
	}
	if err := q.PostJournal(ctx, journal); err != nil {
		return nil, translate(ctx, err)
	}
	if err := q.CreateTransfer(ctx, t); err != nil {
		return nil, translate(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "transfers.convert", "transfers/"+t.ID, req.RequestID, nil,
		map[string]any{"sourceId": source.ID, "destinationId": dest.ID, "sourceMinor": req.AmountMinor,
			"sourceCurrency": source.Currency, "destMinor": destAmount, "destCurrency": dest.Currency})
	if err := s.emit(ctx, q, "transfer", t.ID, store.EventTransferCompleted, transferEventData(t)); err != nil {
		return nil, err
	}
	return t, nil
}
