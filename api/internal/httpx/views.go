package httpx

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/kura-project/kura/api/internal/service"
	"github.com/kura-project/kura/api/internal/store"
)

// amountView is how a money value is returned over REST.
type amountView struct {
	CurrencyCode string     `json:"currencyCode"`
	MinorUnits   minorUnits `json:"minorUnits"`
}

// accountView is the REST projection of an account.
type accountView struct {
	Name          string `json:"name"`
	AccountID     string `json:"accountId"`
	Type          string `json:"type"`
	CurrencyCode  string `json:"currencyCode"`
	OwnerID       string `json:"ownerId,omitempty"`
	AllowNegative bool   `json:"allowNegative"`
	Status        string `json:"status"`
	ETag          string `json:"etag"`
	CreateTime    string `json:"createTime"`
	UpdateTime    string `json:"updateTime"`
}

func newAccountView(a *store.Account) accountView {
	v := accountView{
		Name:          "accounts/" + a.ID,
		AccountID:     a.ID,
		Type:          a.Type,
		CurrencyCode:  a.Currency,
		AllowNegative: a.AllowNegative,
		Status:        a.Status,
		ETag:          strconv.FormatInt(a.ETag, 10),
		CreateTime:    a.CreatedAt.UTC().Format(time.RFC3339),
		UpdateTime:    a.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if a.OwnerID != nil {
		v.OwnerID = *a.OwnerID
	}
	return v
}

// balanceView is the derived balance of an account, exposed as a singleton
// sub-resource: GET /v1/accounts/{account}/balance. It reports both the ledger
// balance and the spendable amount, which is the balance minus open holds.
type balanceView struct {
	Name                string     `json:"name"`
	AccountID           string     `json:"accountId"`
	CurrencyCode        string     `json:"currencyCode"`
	MinorUnits          minorUnits `json:"minorUnits"`
	HoldsMinorUnits     minorUnits `json:"holdsMinorUnits"`
	AvailableMinorUnits minorUnits `json:"availableMinorUnits"`
	Formatted           string     `json:"formatted"`
	AvailableFormatted  string     `json:"availableFormatted"`
}

func newBalanceView(b *service.Balance) balanceView {
	return balanceView{
		Name:                "accounts/" + b.AccountID + "/balance",
		AccountID:           b.AccountID,
		CurrencyCode:        b.Currency,
		MinorUnits:          minorUnits(b.MinorUnits),
		HoldsMinorUnits:     minorUnits(b.HoldsMinorUnits),
		AvailableMinorUnits: minorUnits(b.AvailableMinorUnits()),
		Formatted:           b.Formatted(),
		AvailableFormatted:  b.AvailableFormatted(),
	}
}

// transferView is the REST projection of a transfer.
type transferView struct {
	Name              string      `json:"name"`
	TransferID        string      `json:"transferId"`
	Kind              string      `json:"kind"`
	Status            string      `json:"status"`
	SourceID          string      `json:"sourceId,omitempty"`
	DestinationID     string      `json:"destinationId,omitempty"`
	Amount            amountView  `json:"amount"`
	DestinationAmount *amountView `json:"destinationAmount,omitempty"`
	JournalID         string      `json:"journalId,omitempty"`
	RefundOf          string      `json:"refundOf,omitempty"`
	RefundedAmount    amountView  `json:"refundedAmount"`
	RequestID         string      `json:"requestId"`
	CreateTime        string      `json:"createTime"`
}

func newTransferView(t *store.Transfer) transferView {
	v := transferView{
		Name:           "transfers/" + t.ID,
		TransferID:     t.ID,
		Kind:           t.Kind,
		Status:         t.Status,
		Amount:         amountView{CurrencyCode: t.Currency, MinorUnits: minorUnits(t.AmountMinor)},
		RefundedAmount: amountView{CurrencyCode: t.Currency, MinorUnits: minorUnits(t.RefundedMinor)},
		RequestID:      t.RequestID,
		CreateTime:     t.CreatedAt.UTC().Format(time.RFC3339),
	}
	if t.SourceID != nil {
		v.SourceID = *t.SourceID
	}
	if t.DestinationID != nil {
		v.DestinationID = *t.DestinationID
	}
	if t.JournalID != nil {
		v.JournalID = *t.JournalID
	}
	if t.RefundOf != nil {
		v.RefundOf = *t.RefundOf
	}
	if t.DestAmountMinor != nil && t.DestCurrency != nil {
		v.DestinationAmount = &amountView{CurrencyCode: *t.DestCurrency, MinorUnits: minorUnits(*t.DestAmountMinor)}
	}
	return v
}

// holdView is the REST projection of a hold: funds reserved on an account
// without being moved.
type holdView struct {
	Name           string      `json:"name"`
	HoldID         string      `json:"holdId"`
	AccountID      string      `json:"accountId"`
	Status         string      `json:"status"`
	Amount         amountView  `json:"amount"`
	CapturedAmount *amountView `json:"capturedAmount,omitempty"`
	JournalID      string      `json:"journalId,omitempty"`
	ETag           string      `json:"etag"`
	ExpireTime     string      `json:"expireTime,omitempty"`
	RequestID      string      `json:"requestId"`
	CreateTime     string      `json:"createTime"`
}

func newHoldView(h *store.Hold) holdView {
	v := holdView{
		Name:       "holds/" + h.ID,
		HoldID:     h.ID,
		AccountID:  h.AccountID,
		Status:     h.Status,
		Amount:     amountView{CurrencyCode: h.Currency, MinorUnits: minorUnits(h.AmountMinor)},
		ETag:       strconv.FormatInt(h.ETag, 10),
		RequestID:  h.RequestID,
		CreateTime: h.CreatedAt.UTC().Format(time.RFC3339),
	}
	if h.Status == "CAPTURED" {
		v.CapturedAmount = &amountView{CurrencyCode: h.Currency, MinorUnits: minorUnits(h.CapturedMinor)}
	}
	if h.CapturedJournalID != nil {
		v.JournalID = *h.CapturedJournalID
	}
	if h.ExpiresAt != nil {
		v.ExpireTime = h.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return v
}

// entryView is one side of a journal, as shown in the double-entry detail view.
type entryView struct {
	AccountID string     `json:"accountId"`
	Direction string     `json:"direction"`
	Amount    amountView `json:"amount"`
}

// journalView is the immutable record of one balanced set of entries.
type journalView struct {
	Name         string      `json:"name"`
	JournalID    string      `json:"journalId"`
	Kind         string      `json:"kind"`
	CurrencyCode string      `json:"currencyCode"`
	RequestID    string      `json:"requestId"`
	CreateTime   string      `json:"createTime"`
	Entries      []entryView `json:"entries"`
}

func newJournalView(j *store.Journal, entries []store.Entry) journalView {
	ev := make([]entryView, 0, len(entries))
	for _, e := range entries {
		ev = append(ev, entryView{
			AccountID: e.AccountID,
			Direction: e.Direction,
			Amount:    amountView{CurrencyCode: e.Currency, MinorUnits: minorUnits(e.Amount)},
		})
	}
	return journalView{
		Name:         "journals/" + j.ID,
		JournalID:    j.ID,
		Kind:         j.Kind,
		CurrencyCode: j.Currency,
		RequestID:    j.RequestID,
		CreateTime:   j.CreatedAt.UTC().Format(time.RFC3339),
		Entries:      ev,
	}
}

// webhookEndpointView is the REST projection of a webhook endpoint. The signing
// secret is returned only when the endpoint is created, never on reads, so the
// credential is not left lying in list output.
type webhookEndpointView struct {
	Name              string   `json:"name"`
	WebhookEndpointID string   `json:"webhookEndpointId"`
	URL               string   `json:"url"`
	Events            []string `json:"events"`
	Status            string   `json:"status"`
	Secret            string   `json:"secret,omitempty"`
	CreateTime        string   `json:"createTime"`
}

func newWebhookEndpointView(e *store.WebhookEndpoint, includeSecret bool) webhookEndpointView {
	events := e.Events
	if events == nil {
		events = []string{}
	}
	v := webhookEndpointView{
		Name:              "webhookEndpoints/" + e.ID,
		WebhookEndpointID: e.ID,
		URL:               e.URL,
		Events:            events,
		Status:            e.Status,
		CreateTime:        e.CreatedAt.UTC().Format(time.RFC3339),
	}
	if includeSecret {
		v.Secret = e.Secret
	}
	return v
}

// webhookDeliveryView is the REST projection of one webhook delivery attempt.
type webhookDeliveryView struct {
	Name              string          `json:"name"`
	WebhookDeliveryID string          `json:"webhookDeliveryId"`
	EndpointID        string          `json:"endpointId"`
	EventID           string          `json:"eventId,omitempty"`
	EventType         string          `json:"eventType"`
	Status            string          `json:"status"`
	Attempts          int             `json:"attempts"`
	ResponseCode      *int            `json:"responseCode,omitempty"`
	LastError         string          `json:"lastError,omitempty"`
	NextAttemptTime   string          `json:"nextAttemptTime,omitempty"`
	Payload           json.RawMessage `json:"payload,omitempty"`
	CreateTime        string          `json:"createTime"`
	CompleteTime      string          `json:"completeTime,omitempty"`
}

func newWebhookDeliveryView(d *store.WebhookDelivery) webhookDeliveryView {
	v := webhookDeliveryView{
		Name:              "webhookDeliveries/" + d.ID,
		WebhookDeliveryID: d.ID,
		EndpointID:        d.EndpointID,
		EventType:         d.EventType,
		Status:            d.Status,
		Attempts:          d.Attempts,
		ResponseCode:      d.ResponseCode,
		CreateTime:        d.CreatedAt.UTC().Format(time.RFC3339),
	}
	if d.EventID != nil {
		v.EventID = strconv.FormatInt(*d.EventID, 10)
	}
	if d.LastError != nil {
		v.LastError = *d.LastError
	}
	if d.NextAttemptAt != nil {
		v.NextAttemptTime = d.NextAttemptAt.UTC().Format(time.RFC3339)
	}
	if d.CompletedAt != nil {
		v.CompleteTime = d.CompletedAt.UTC().Format(time.RFC3339)
	}
	if len(d.Payload) > 0 {
		v.Payload = json.RawMessage(d.Payload)
	}
	return v
}

// operationView is the REST projection of a long-running operation (AIP-151).
// Done is true once the operation has finished, whether it succeeded or failed;
// the client then reads Response or Error.
type operationView struct {
	Name        string          `json:"name"`
	OperationID string          `json:"operationId"`
	Kind        string          `json:"kind"`
	State       string          `json:"state"`
	Done        bool            `json:"done"`
	Response    json.RawMessage `json:"response,omitempty"`
	Error       json.RawMessage `json:"error,omitempty"`
	RequestID   string          `json:"requestId"`
	CreateTime  string          `json:"createTime"`
	UpdateTime  string          `json:"updateTime"`
}

func newOperationView(o *store.Operation) operationView {
	v := operationView{
		Name:        "operations/" + o.ID,
		OperationID: o.ID,
		Kind:        o.Kind,
		State:       o.State,
		Done:        o.State == "DONE" || o.State == "FAILED" || o.State == "CANCELLED",
		RequestID:   o.RequestID,
		CreateTime:  o.CreatedAt.UTC().Format(time.RFC3339),
		UpdateTime:  o.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if len(o.Response) > 0 {
		v.Response = json.RawMessage(o.Response)
	}
	if len(o.Error) > 0 {
		v.Error = json.RawMessage(o.Error)
	}
	return v
}

// reconciliationView is the REST projection of one reconciliation report.
// Detailed findings (per-currency totals, snapshot drift, settlement
// mismatches) travel verbatim in Details, which the dashboard renders.
type reconciliationView struct {
	Name             string          `json:"name"`
	ReconciliationID string          `json:"reconciliationId"`
	OperationID      string          `json:"operationId,omitempty"`
	Status           string          `json:"status"`
	TotalDebits      minorUnits      `json:"totalDebits"`
	TotalCredits     minorUnits      `json:"totalCredits"`
	SnapshotDrift    int             `json:"snapshotDriftCount"`
	CSVMismatches    int             `json:"settlementMismatchCount"`
	Details          json.RawMessage `json:"details,omitempty"`
	CreateTime       string          `json:"createTime"`
}

func newReconciliationView(r *store.Reconciliation) reconciliationView {
	v := reconciliationView{
		Name:             "reconciliations/" + r.ID,
		ReconciliationID: r.ID,
		Status:           r.Status,
		TotalDebits:      minorUnits(r.TotalDebits),
		TotalCredits:     minorUnits(r.TotalCredits),
		SnapshotDrift:    r.SnapshotDrift,
		CSVMismatches:    r.CSVMismatches,
		CreateTime:       r.CreatedAt.UTC().Format(time.RFC3339),
	}
	if r.OperationID != nil {
		v.OperationID = *r.OperationID
	}
	if len(r.Details) > 0 {
		v.Details = json.RawMessage(r.Details)
	}
	return v
}
