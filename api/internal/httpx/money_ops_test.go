package httpx_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kura-project/kura/api/internal/id"
)

// money is the JSON shape Kura uses for amounts: a currency code plus a string
// count of minor units.
type money struct {
	CurrencyCode string `json:"currencyCode"`
	MinorUnits   string `json:"minorUnits"`
}

type holdResp struct {
	HoldID         string `json:"holdId"`
	AccountID      string `json:"accountId"`
	Status         string `json:"status"`
	Amount         money  `json:"amount"`
	CapturedAmount *money `json:"capturedAmount"`
	JournalID      string `json:"journalId"`
	ETag           string `json:"etag"`
	RequestID      string `json:"requestId"`
}

type balanceResp struct {
	AccountID           string `json:"accountId"`
	MinorUnits          string `json:"minorUnits"`
	HoldsMinorUnits     string `json:"holdsMinorUnits"`
	AvailableMinorUnits string `json:"availableMinorUnits"`
}

type transferResp struct {
	TransferID        string `json:"transferId"`
	Kind              string `json:"kind"`
	Status            string `json:"status"`
	SourceID          string `json:"sourceId"`
	DestinationID     string `json:"destinationId"`
	Amount            money  `json:"amount"`
	DestinationAmount *money `json:"destinationAmount"`
	JournalID         string `json:"journalId"`
	RefundOf          string `json:"refundOf"`
	RefundedAmount    money  `json:"refundedAmount"`
}

type journalResp struct {
	JournalID    string `json:"journalId"`
	CurrencyCode string `json:"currencyCode"`
	Entries      []struct {
		AccountID string `json:"accountId"`
		Direction string `json:"direction"`
		Amount    money  `json:"amount"`
	} `json:"entries"`
}

// decodeValue unmarshals a response body into dst, failing the test on error.
func decodeValue(t *testing.T, out []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(out, dst); err != nil {
		t.Fatalf("decode response %s: %v", out, err)
	}
}

// newWallet creates a fresh account in the given currency and returns its id.
func newWallet(t *testing.T, ts *httptest.Server, currency string) string {
	t.Helper()
	accountID := id.New("acct")
	body := fmt.Sprintf(`{"accountId":%q,"type":"LIABILITY","currencyCode":%q}`, accountID, currency)
	if status, out := call(t, ts, http.MethodPost, "/v1/accounts", id.New("idem"), body, nil); status != http.StatusCreated {
		t.Fatalf("create %s account: status %d body %s", currency, status, out)
	}
	return accountID
}

// balanceOf reads an account's balance singleton.
func balanceOf(t *testing.T, ts *httptest.Server, accountID string) balanceResp {
	t.Helper()
	status, out := call(t, ts, http.MethodGet, "/v1/accounts/"+accountID+"/balance", "", "", nil)
	if status != http.StatusOK {
		t.Fatalf("get balance: status %d body %s", status, out)
	}
	var bal balanceResp
	decodeValue(t, out, &bal)
	return bal
}

// TestHoldsReserveAndCaptureAvailableBalance proves a hold reduces the
// spendable amount without touching the ledger balance, and that capturing it
// moves the money for real.
func TestHoldsReserveAndCaptureAvailableBalance(t *testing.T) {
	ts, _ := newTestServer(t)
	accountID := newWallet(t, ts, "USD")

	deposit := `{"amount":{"currencyCode":"USD","minorUnits":"10000"}}`
	if status, out := call(t, ts, http.MethodPost, "/v1/accounts/"+accountID+":deposit", id.New("idem"), deposit, nil); status != http.StatusCreated {
		t.Fatalf("deposit: status %d body %s", status, out)
	}

	holdBody := fmt.Sprintf(`{"accountId":%q,"amount":{"currencyCode":"USD","minorUnits":"4000"}}`, accountID)
	status, out := call(t, ts, http.MethodPost, "/v1/holds", id.New("idem"), holdBody, nil)
	if status != http.StatusCreated {
		t.Fatalf("create hold: status %d body %s", status, out)
	}
	var hold holdResp
	decodeValue(t, out, &hold)
	if hold.Status != "OPEN" {
		t.Fatalf("new hold status = %q, want OPEN", hold.Status)
	}

	// The ledger balance is unchanged; only the available balance drops.
	if bal := balanceOf(t, ts, accountID); bal.MinorUnits != "10000" || bal.HoldsMinorUnits != "4000" || bal.AvailableMinorUnits != "6000" {
		t.Fatalf("balance after hold = %+v, want ledger 10000 holds 4000 available 6000", bal)
	}

	// A hold larger than the available balance is refused.
	overBody := fmt.Sprintf(`{"accountId":%q,"amount":{"currencyCode":"USD","minorUnits":"7000"}}`, accountID)
	if status, out := call(t, ts, http.MethodPost, "/v1/holds", id.New("idem"), overBody, nil); status != http.StatusBadRequest {
		t.Fatalf("oversized hold: status %d body %s, want 400", status, out)
	}

	// Capture part of it: the ledger balance falls by the captured amount and
	// the reservation is gone.
	capture := `{"amount":{"currencyCode":"USD","minorUnits":"2500"}}`
	status, out = call(t, ts, http.MethodPost, "/v1/holds/"+hold.HoldID+":capture", id.New("idem"), capture, nil)
	if status != http.StatusOK {
		t.Fatalf("capture: status %d body %s", status, out)
	}
	var captured holdResp
	decodeValue(t, out, &captured)
	if captured.Status != "CAPTURED" || captured.CapturedAmount == nil || captured.CapturedAmount.MinorUnits != "2500" {
		t.Fatalf("captured hold = %+v, want CAPTURED 2500", captured)
	}
	if bal := balanceOf(t, ts, accountID); bal.MinorUnits != "7500" || bal.HoldsMinorUnits != "0" || bal.AvailableMinorUnits != "7500" {
		t.Fatalf("balance after capture = %+v, want ledger 7500 holds 0 available 7500", bal)
	}

	// A captured hold can no longer be released.
	if status, out := call(t, ts, http.MethodPost, "/v1/holds/"+hold.HoldID+":release", id.New("idem"), "", nil); status != http.StatusBadRequest {
		t.Fatalf("release captured hold: status %d body %s, want 400", status, out)
	}
}

// TestRefundReversesTransfer checks full and partial refunds, the refunded
// total on the original, and that a transfer cannot be refunded past its amount.
func TestRefundReversesTransfer(t *testing.T) {
	ts, _ := newTestServer(t)
	source := newWallet(t, ts, "USD")
	dest := newWallet(t, ts, "USD")

	if status, out := call(t, ts, http.MethodPost, "/v1/accounts/"+source+":deposit", id.New("idem"),
		`{"amount":{"currencyCode":"USD","minorUnits":"10000"}}`, nil); status != http.StatusCreated {
		t.Fatalf("deposit: status %d body %s", status, out)
	}

	transferBody := fmt.Sprintf(`{"sourceId":%q,"destinationId":%q,"amount":{"currencyCode":"USD","minorUnits":"3000"}}`, source, dest)
	status, out := call(t, ts, http.MethodPost, "/v1/transfers", id.New("idem"), transferBody, nil)
	if status != http.StatusCreated {
		t.Fatalf("transfer: status %d body %s", status, out)
	}
	var transfer transferResp
	decodeValue(t, out, &transfer)

	// Refund part of it.
	partial := `{"amount":{"currencyCode":"USD","minorUnits":"1000"}}`
	status, out = call(t, ts, http.MethodPost, "/v1/transfers/"+transfer.TransferID+":refund", id.New("idem"), partial, nil)
	if status != http.StatusCreated {
		t.Fatalf("partial refund: status %d body %s", status, out)
	}
	var refund transferResp
	decodeValue(t, out, &refund)
	if refund.Kind != "REFUND" || refund.RefundOf != transfer.TransferID {
		t.Fatalf("refund = %+v, want kind REFUND refundOf %s", refund, transfer.TransferID)
	}

	// The original records the refunded total.
	_, out = call(t, ts, http.MethodGet, "/v1/transfers/"+transfer.TransferID, "", "", nil)
	var afterPartial transferResp
	decodeValue(t, out, &afterPartial)
	if afterPartial.RefundedAmount.MinorUnits != "1000" || afterPartial.Status != "COMPLETED" {
		t.Fatalf("original after partial refund = %+v, want refunded 1000 COMPLETED", afterPartial)
	}

	// Refund the rest with no amount: it refunds exactly what remains and flips
	// the original to REFUNDED.
	status, out = call(t, ts, http.MethodPost, "/v1/transfers/"+transfer.TransferID+":refund", id.New("idem"), "", nil)
	if status != http.StatusCreated {
		t.Fatalf("final refund: status %d body %s", status, out)
	}
	_, out = call(t, ts, http.MethodGet, "/v1/transfers/"+transfer.TransferID, "", "", nil)
	var afterFull transferResp
	decodeValue(t, out, &afterFull)
	if afterFull.RefundedAmount.MinorUnits != "3000" || afterFull.Status != "REFUNDED" {
		t.Fatalf("original after full refund = %+v, want refunded 3000 REFUNDED", afterFull)
	}

	// Nothing is left to refund.
	if status, out := call(t, ts, http.MethodPost, "/v1/transfers/"+transfer.TransferID+":refund", id.New("idem"), "", nil); status != http.StatusBadRequest {
		t.Fatalf("refund past the amount: status %d body %s, want 400", status, out)
	}

	// Both wallets are back where they started.
	if bal := balanceOf(t, ts, source); bal.MinorUnits != "10000" {
		t.Fatalf("source balance after full refund = %s, want 10000", bal.MinorUnits)
	}
	if bal := balanceOf(t, ts, dest); bal.MinorUnits != "0" {
		t.Fatalf("destination balance after full refund = %s, want 0", bal.MinorUnits)
	}
}

// TestFXTransferBalancesPerCurrency converts USD to EUR and checks the amount,
// the recorded rate, and that the resulting journal balances in each currency
// separately, which is what stops a USD debit being netted against a EUR credit.
func TestFXTransferBalancesPerCurrency(t *testing.T) {
	ts, _ := newTestServer(t)
	usd := newWallet(t, ts, "USD")
	eur := newWallet(t, ts, "EUR")

	if status, out := call(t, ts, http.MethodPost, "/v1/accounts/"+usd+":deposit", id.New("idem"),
		`{"amount":{"currencyCode":"USD","minorUnits":"10000"}}`, nil); status != http.StatusCreated {
		t.Fatalf("deposit: status %d body %s", status, out)
	}

	convertBody := fmt.Sprintf(`{"sourceId":%q,"destinationId":%q,"amount":{"currencyCode":"USD","minorUnits":"10000"}}`, usd, eur)
	status, out := call(t, ts, http.MethodPost, "/v1/transfers:convert", id.New("idem"), convertBody, nil)
	if status != http.StatusCreated {
		t.Fatalf("convert: status %d body %s", status, out)
	}
	var fx transferResp
	decodeValue(t, out, &fx)
	if fx.Kind != "FX" || fx.DestinationAmount == nil {
		t.Fatalf("fx transfer = %+v, want kind FX with a destinationAmount", fx)
	}
	if fx.DestinationAmount.CurrencyCode != "EUR" || fx.DestinationAmount.MinorUnits != "9238" {
		t.Fatalf("destination amount = %+v, want 9238 EUR (10000 USD at 10825/10000)", fx.DestinationAmount)
	}

	// The EUR wallet received exactly the converted amount.
	if bal := balanceOf(t, ts, eur); bal.MinorUnits != "9238" {
		t.Fatalf("eur balance = %s, want 9238", bal.MinorUnits)
	}

	// The journal must balance in USD and in EUR on its own.
	_, out = call(t, ts, http.MethodGet, "/v1/journals/"+fx.JournalID, "", "", nil)
	var journal journalResp
	decodeValue(t, out, &journal)
	totals := map[string]int64{}
	for _, e := range journal.Entries {
		var minor int64
		if _, err := fmt.Sscanf(e.Amount.MinorUnits, "%d", &minor); err != nil {
			t.Fatalf("parse amount %q: %v", e.Amount.MinorUnits, err)
		}
		if e.Direction == "DEBIT" {
			totals[e.Amount.CurrencyCode] += minor
		} else {
			totals[e.Amount.CurrencyCode] -= minor
		}
	}
	if len(totals) != 2 || totals["USD"] != 0 || totals["EUR"] != 0 {
		t.Fatalf("journal per-currency totals = %v, want USD=0 EUR=0", totals)
	}

	// A pair with no stored rate is refused.
	gbp := newWallet(t, ts, "GBP")
	badBody := fmt.Sprintf(`{"sourceId":%q,"destinationId":%q,"amount":{"currencyCode":"EUR","minorUnits":"1000"}}`, eur, gbp)
	if status, out := call(t, ts, http.MethodPost, "/v1/transfers:convert", id.New("idem"), badBody, nil); status != http.StatusBadRequest {
		t.Fatalf("unsupported pair: status %d body %s, want 400", status, out)
	}
}
