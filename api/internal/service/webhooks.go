package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/store"
)

// CreateWebhookEndpointRequest registers a webhook endpoint.
type CreateWebhookEndpointRequest struct {
	EndpointID string // optional client-supplied id (AIP-133)
	URL        string
	Events     []string // empty subscribes to every event
	Actor      string
	RequestID  string
}

// CreateWebhookEndpoint registers an endpoint and returns it together with the
// signing secret. The secret is generated server-side; it is the shared key for
// the HMAC signature on every delivery.
func (s *Service) CreateWebhookEndpoint(ctx context.Context, q store.Repo, req CreateWebhookEndpointRequest) (*store.WebhookEndpoint, error) {
	if req.URL == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "MISSING_REQUIRED_FIELD", "url")
	}
	parsed, err := url.Parse(req.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, aip.New(aip.CodeInvalidArgument, "INVALID_WEBHOOK_URL", req.URL)
	}
	for _, ev := range req.Events {
		if !store.KnownEventType(ev) {
			return nil, aip.New(aip.CodeInvalidArgument, "UNKNOWN_EVENT_TYPE", ev)
		}
	}
	endpointID, err := resourceID(req.EndpointID, "whe", "endpointId")
	if err != nil {
		return nil, err
	}
	secret, err := webhookSecret()
	if err != nil {
		return nil, internal(ctx, err)
	}

	events := req.Events
	if events == nil {
		events = []string{}
	}
	endpoint := &store.WebhookEndpoint{ID: endpointID, URL: req.URL, Secret: secret, Events: events}
	if err := q.CreateWebhookEndpoint(ctx, endpoint); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, aip.New(aip.CodeAlreadyExists, "DUPLICATE_WEBHOOK_ENDPOINT", endpointID)
		}
		return nil, internal(ctx, err)
	}
	s.audit(ctx, q, req.Actor, "webhooks.create", "webhookEndpoints/"+endpointID, req.RequestID, nil,
		map[string]any{"url": req.URL, "events": events})
	return endpoint, nil
}

// GetWebhookEndpoint returns one endpoint.
func (s *Service) GetWebhookEndpoint(ctx context.Context, q store.Repo, endpointID string) (*store.WebhookEndpoint, error) {
	e, err := q.GetWebhookEndpoint(ctx, endpointID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "WEBHOOK_ENDPOINT_NOT_FOUND", endpointID)
		}
		return nil, internal(ctx, err)
	}
	return e, nil
}

// ListWebhookEndpoints returns one page of endpoints.
func (s *Service) ListWebhookEndpoints(ctx context.Context, q store.Repo, where string, args []any, page aip.Page) ([]*store.WebhookEndpoint, string, error) {
	rows, err := q.ListWebhookEndpoints(ctx, where, args, page.After, page.Size)
	if err != nil {
		return nil, "", internal(ctx, err)
	}
	token := ""
	if len(rows) > page.Size {
		rows, token = rows[:page.Size], aip.EncodeToken(rows[page.Size-1].ID)
	}
	return rows, token, nil
}

// SetWebhookEndpointStatus enables or disables an endpoint. A disabled endpoint
// stops receiving new deliveries but keeps its record and secret.
func (s *Service) SetWebhookEndpointStatus(ctx context.Context, q store.Repo, endpointID, status, actor, requestID string) (*store.WebhookEndpoint, error) {
	current, err := s.GetWebhookEndpoint(ctx, q, endpointID)
	if err != nil {
		return nil, err
	}
	updated, err := q.UpdateWebhookEndpointStatus(ctx, endpointID, status)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "WEBHOOK_ENDPOINT_NOT_FOUND", endpointID)
		}
		return nil, internal(ctx, err)
	}
	s.audit(ctx, q, actor, "webhooks.status", "webhookEndpoints/"+endpointID, requestID,
		map[string]any{"status": current.Status}, map[string]any{"status": updated.Status})
	return updated, nil
}

// GetWebhookDelivery returns one delivery.
func (s *Service) GetWebhookDelivery(ctx context.Context, q store.Repo, deliveryID string) (*store.WebhookDelivery, error) {
	d, err := q.GetWebhookDelivery(ctx, deliveryID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "WEBHOOK_DELIVERY_NOT_FOUND", deliveryID)
		}
		return nil, internal(ctx, err)
	}
	return d, nil
}

// ListWebhookDeliveries returns one page of deliveries, newest first.
func (s *Service) ListWebhookDeliveries(ctx context.Context, q store.Repo, where string, args []any, page aip.Page) ([]*store.WebhookDelivery, string, error) {
	rows, err := q.ListWebhookDeliveries(ctx, where, args, page.After, page.Size)
	if err != nil {
		return nil, "", internal(ctx, err)
	}
	token := ""
	if len(rows) > page.Size {
		rows, token = rows[:page.Size], aip.EncodeToken(rows[page.Size-1].ID)
	}
	return rows, token, nil
}

// RedeliverDelivery revives a dead-letter delivery. Only a DEAD delivery can be
// redelivered, so an in-flight attempt is never disturbed.
func (s *Service) RedeliverDelivery(ctx context.Context, q store.Repo, deliveryID, actor, requestID string) (*store.WebhookDelivery, error) {
	current, err := s.GetWebhookDelivery(ctx, q, deliveryID)
	if err != nil {
		return nil, err
	}
	if current.Status != "DEAD" {
		return nil, aip.New(aip.CodeFailedPrecondition, "WEBHOOK_DELIVERY_NOT_DEAD", deliveryID, current.Status).
			WithMeta("delivery_id", deliveryID).WithMeta("delivery_status", current.Status)
	}
	updated, err := q.RedeliverDelivery(ctx, deliveryID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, aip.New(aip.CodeNotFound, "WEBHOOK_DELIVERY_NOT_FOUND", deliveryID)
		}
		return nil, internal(ctx, err)
	}
	s.audit(ctx, q, actor, "webhooks.redeliver", "webhookDeliveries/"+deliveryID, requestID,
		map[string]any{"status": "DEAD"}, map[string]any{"status": "PENDING"})
	return updated, nil
}

// webhookSecret mints a signing secret. The secret is stored as-is because an
// HMAC needs the key itself, unlike an API key which is only ever compared by
// hash.
func webhookSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "whsec_" + hex.EncodeToString(buf), nil
}
