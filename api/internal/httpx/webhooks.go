package httpx

import (
	"net/http"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/service"
)

// webhookEndpointFilterFields maps AIP-160 field names onto their SQL columns.
var webhookEndpointFilterFields = map[string]string{
	"status": "status",
	"url":    "url",
}

// webhookDeliveryFilterFields maps AIP-160 field names onto their SQL columns.
var webhookDeliveryFilterFields = map[string]string{
	"endpointId": "endpoint_id",
	"eventType":  "event_type",
	"status":     "status",
}

// webhookEndpointList is the list response envelope (AIP-132).
type webhookEndpointList struct {
	WebhookEndpoints []webhookEndpointView `json:"webhookEndpoints"`
	NextPageToken    string                `json:"nextPageToken,omitempty"`
}

// handleListWebhookEndpoints serves GET /v1/webhookEndpoints.
func (s *Server) handleListWebhookEndpoints(w http.ResponseWriter, r *http.Request) {
	page, err := aip.ParsePage(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filter, err := aip.ParseFilter(r.URL.Query().Get("filter"), webhookEndpointFilterFields)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var args []any
	where := filter.WhereSQL(&args)

	rows, token, err := s.svc.ListWebhookEndpoints(r.Context(), s.repo(r), where, args, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := webhookEndpointList{WebhookEndpoints: make([]webhookEndpointView, 0, len(rows)), NextPageToken: token}
	for _, e := range rows {
		out.WebhookEndpoints = append(out.WebhookEndpoints, newWebhookEndpointView(e, false))
	}
	s.writeJSON(w, r, http.StatusOK, out, readMask(r))
}

type createWebhookEndpointBody struct {
	WebhookEndpointID string   `json:"webhookEndpointId"`
	URL               string   `json:"url"`
	Events            []string `json:"events"`
}

// handleCreateWebhookEndpoint serves POST /v1/webhookEndpoints (AIP-133). The
// signing secret is generated here and returned exactly once.
func (s *Server) handleCreateWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
	var body createWebhookEndpointBody
	if err := decodeJSON(r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	endpoint, err := s.svc.CreateWebhookEndpoint(r.Context(), s.repo(r), service.CreateWebhookEndpointRequest{
		EndpointID: body.WebhookEndpointID,
		URL:        body.URL,
		Events:     body.Events,
		Actor:      actor.id,
		RequestID:  aip.RequestIDFrom(r.Context()),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "webhookEndpoints/"+endpoint.ID)
	s.writeJSON(w, r, http.StatusCreated, newWebhookEndpointView(endpoint, true), readMask(r))
}

// handleGetWebhookEndpoint serves GET /v1/webhookEndpoints/{webhookEndpoint}.
func (s *Server) handleGetWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
	endpointID, verb := splitVerb(r.PathValue("webhookEndpoint"))
	if verb != "" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	endpoint, err := s.svc.GetWebhookEndpoint(r.Context(), s.repo(r), endpointID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newWebhookEndpointView(endpoint, false), readMask(r))
}

// handleWebhookEndpointAction dispatches the AIP-136 custom methods :enable and
// :disable.
func (s *Server) handleWebhookEndpointAction(w http.ResponseWriter, r *http.Request) {
	endpointID, verb := splitVerb(r.PathValue("webhookEndpoint"))
	status := map[string]string{"enable": "ACTIVE", "disable": "DISABLED"}[verb]
	if status == "" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	actor, _ := actorFrom(r.Context())
	endpoint, err := s.svc.SetWebhookEndpointStatus(r.Context(), s.repo(r), endpointID, status,
		actor.id, aip.RequestIDFrom(r.Context()))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "webhookEndpoints/"+endpoint.ID)
	s.writeJSON(w, r, http.StatusOK, newWebhookEndpointView(endpoint, false), readMask(r))
}

// webhookDeliveryList is the list response envelope (AIP-132).
type webhookDeliveryList struct {
	WebhookDeliveries []webhookDeliveryView `json:"webhookDeliveries"`
	NextPageToken     string                `json:"nextPageToken,omitempty"`
}

// handleListWebhookDeliveries serves GET /v1/webhookDeliveries, newest first so
// the dead-letter queue is what a client sees without extra filters.
func (s *Server) handleListWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	page, err := aip.ParsePage(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filter, err := aip.ParseFilter(r.URL.Query().Get("filter"), webhookDeliveryFilterFields)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var args []any
	where := filter.WhereSQL(&args)

	rows, token, err := s.svc.ListWebhookDeliveries(r.Context(), s.repo(r), where, args, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := webhookDeliveryList{WebhookDeliveries: make([]webhookDeliveryView, 0, len(rows)), NextPageToken: token}
	for _, d := range rows {
		out.WebhookDeliveries = append(out.WebhookDeliveries, newWebhookDeliveryView(d))
	}
	s.writeJSON(w, r, http.StatusOK, out, readMask(r))
}

// handleGetWebhookDelivery serves GET /v1/webhookDeliveries/{webhookDelivery}.
func (s *Server) handleGetWebhookDelivery(w http.ResponseWriter, r *http.Request) {
	deliveryID, verb := splitVerb(r.PathValue("webhookDelivery"))
	if verb != "" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	delivery, err := s.svc.GetWebhookDelivery(r.Context(), s.repo(r), deliveryID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newWebhookDeliveryView(delivery), readMask(r))
}

// handleWebhookDeliveryAction implements POST
// /v1/webhookDeliveries/{webhookDelivery}:redeliver, which revives a
// dead-lettered delivery.
func (s *Server) handleWebhookDeliveryAction(w http.ResponseWriter, r *http.Request) {
	deliveryID, verb := splitVerb(r.PathValue("webhookDelivery"))
	if verb != "redeliver" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	actor, _ := actorFrom(r.Context())
	delivery, err := s.svc.RedeliverDelivery(r.Context(), s.repo(r), deliveryID,
		actor.id, aip.RequestIDFrom(r.Context()))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setIdemResource(r.Context(), "webhookDeliveries/"+delivery.ID)
	s.writeJSON(w, r, http.StatusOK, newWebhookDeliveryView(delivery), readMask(r))
}
