package httpx

import (
	"log/slog"
	"net/http"

	"github.com/kura-project/kura/api/internal/obs"
	"github.com/kura-project/kura/api/internal/service"
	"github.com/kura-project/kura/api/internal/store"
)

// Server wires the store and the service into an http.Handler.
type Server struct {
	store   *store.Store
	svc     *service.Service
	limiter *rateLimiter
	log     *slog.Logger
}

// NewServer returns a Server ready to serve requests.
func NewServer(st *store.Store, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{store: st, svc: service.New(), limiter: newRateLimiter(), log: log}
}

// Handler builds the route table and the middleware chain.
//
// Routes are resource-oriented (AIP-131/132/133/135) with custom methods as
// :verb suffixes (AIP-136). Reads run against the pool; mutations go through
// the idempotency middleware, which wraps them in a transaction.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	// The scrape endpoint is intentionally not proxied by the web server, so it
	// is reachable only by the metrics collector on the internal network.
	mux.Handle("GET /metrics", obs.Handler())

	mux.Handle("GET /v1/accounts", s.authenticate(http.HandlerFunc(s.handleListAccounts)))
	mux.Handle("POST /v1/accounts", s.authenticate(s.idempotent(http.HandlerFunc(s.handleCreateAccount))))
	mux.Handle("GET /v1/accounts/{account}", s.authenticate(http.HandlerFunc(s.handleGetAccount)))
	mux.Handle("POST /v1/accounts/{account}", s.authenticate(s.idempotent(http.HandlerFunc(s.handleAccountAction))))
	mux.Handle("GET /v1/accounts/{account}/balance", s.authenticate(http.HandlerFunc(s.handleGetBalance)))

	mux.Handle("GET /v1/transfers", s.authenticate(http.HandlerFunc(s.handleListTransfers)))
	mux.Handle("POST /v1/transfers", s.authenticate(s.idempotent(http.HandlerFunc(s.handleCreateTransfer))))
	// :convert is the cross-currency transfer; it is a collection custom method
	// so the same-currency POST /v1/transfers body stays unambiguous (AIP-136).
	mux.Handle("POST /v1/transfers:convert", s.authenticate(s.idempotent(http.HandlerFunc(s.handleConvertTransfer))))
	mux.Handle("GET /v1/transfers/{transfer}", s.authenticate(http.HandlerFunc(s.handleGetTransfer)))
	mux.Handle("POST /v1/transfers/{transfer}", s.authenticate(s.idempotent(http.HandlerFunc(s.handleTransferAction))))

	mux.Handle("GET /v1/holds", s.authenticate(http.HandlerFunc(s.handleListHolds)))
	mux.Handle("POST /v1/holds", s.authenticate(s.idempotent(http.HandlerFunc(s.handleCreateHold))))
	mux.Handle("GET /v1/holds/{hold}", s.authenticate(http.HandlerFunc(s.handleGetHold)))
	mux.Handle("POST /v1/holds/{hold}", s.authenticate(s.idempotent(http.HandlerFunc(s.handleHoldAction))))

	mux.Handle("GET /v1/journals/{journal}", s.authenticate(http.HandlerFunc(s.handleGetJournal)))

	mux.Handle("GET /v1/webhookEndpoints", s.authenticate(http.HandlerFunc(s.handleListWebhookEndpoints)))
	mux.Handle("POST /v1/webhookEndpoints", s.authenticate(s.idempotent(http.HandlerFunc(s.handleCreateWebhookEndpoint))))
	mux.Handle("GET /v1/webhookEndpoints/{webhookEndpoint}", s.authenticate(http.HandlerFunc(s.handleGetWebhookEndpoint)))
	mux.Handle("POST /v1/webhookEndpoints/{webhookEndpoint}", s.authenticate(s.idempotent(http.HandlerFunc(s.handleWebhookEndpointAction))))

	mux.Handle("GET /v1/webhookDeliveries", s.authenticate(http.HandlerFunc(s.handleListWebhookDeliveries)))
	mux.Handle("GET /v1/webhookDeliveries/{webhookDelivery}", s.authenticate(http.HandlerFunc(s.handleGetWebhookDelivery)))
	mux.Handle("POST /v1/webhookDeliveries/{webhookDelivery}", s.authenticate(s.idempotent(http.HandlerFunc(s.handleWebhookDeliveryAction))))

	mux.Handle("GET /v1/operations", s.authenticate(http.HandlerFunc(s.handleListOperations)))
	mux.Handle("GET /v1/operations/{operation}", s.authenticate(http.HandlerFunc(s.handleGetOperation)))

	mux.Handle("GET /v1/reconciliations", s.authenticate(http.HandlerFunc(s.handleListReconciliations)))
	mux.Handle("POST /v1/reconciliations", s.authenticate(s.idempotent(http.HandlerFunc(s.handleStartReconciliation))))
	mux.Handle("GET /v1/reconciliations/{reconciliation}", s.authenticate(http.HandlerFunc(s.handleGetReconciliation)))

	// requestID outermost so the id is in context for logging and recovery.
	return s.requestID(s.recover(s.logRequests(mux)))
}

// handleHealth reports liveness; it never touches the database.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, r, http.StatusOK, map[string]string{"status": "ok"}, nil)
}

// handleReady reports readiness and additionally checks the database.
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Pool().Ping(r.Context()); err != nil {
		s.writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"}, nil)
		return
	}
	s.writeJSON(w, r, http.StatusOK, map[string]string{"status": "ready"}, nil)
}
