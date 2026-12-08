// Package obs exports Kura's runtime metrics in Prometheus format.
//
// The API and the worker both register the metrics declared here; each process
// exposes them on its own scrape endpoint. Labels are deliberately
// low-cardinality (method, route pattern, status class, outcome) so a scrape
// stays cheap and never grows with the number of accounts or transfers.
package obs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "kura_http_requests_total",
		Help: "HTTP requests handled by the API, by method, route pattern and status.",
	}, []string{"method", "route", "status"})

	httpDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "kura_http_request_duration_seconds",
		Help:    "HTTP request latency in seconds, by method and route pattern.",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "route"})

	httpInFlight = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "kura_http_in_flight_requests",
		Help: "HTTP requests currently being handled.",
	})

	outboxPublished = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "kura_outbox_published_total",
		Help: "Outbox events published into webhook deliveries.",
	})

	outboxPublishErrors = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "kura_outbox_publish_errors_total",
		Help: "Outbox publish passes that failed.",
	})

	webhookDeliveries = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "kura_webhook_deliveries_total",
		Help: "Webhook delivery attempts by outcome (delivered, retrying, dead_lettered).",
	}, []string{"result"})

	webhookDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "kura_webhook_delivery_duration_seconds",
		Help:    "Webhook HTTP attempt latency in seconds, by outcome.",
		Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
	}, []string{"result"})

	reconciliations = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "kura_reconciliations_total",
		Help: "Reconciliation operations by outcome (completed, failed).",
	}, []string{"result"})

	reconcileSnapshotDrift = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "kura_reconciliation_snapshot_drift",
		Help: "Snapshot drift reported by the most recent reconciliation.",
	})

	reconcileSettlementMismatches = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "kura_reconciliation_settlement_mismatches",
		Help: "Settlement-file mismatches reported by the most recent reconciliation.",
	})
)

func init() {
	prometheus.MustRegister(
		httpRequests,
		httpDuration,
		httpInFlight,
		outboxPublished,
		outboxPublishErrors,
		webhookDeliveries,
		webhookDuration,
		reconciliations,
		reconcileSnapshotDrift,
		reconcileSettlementMismatches,
	)

	// Materialize the fixed label sets so a dashboard shows zero before the
	// first delivery or reconciliation instead of "no data".
	for _, result := range []string{"delivered", "retrying", "dead_lettered"} {
		webhookDeliveries.WithLabelValues(result)
		webhookDuration.WithLabelValues(result)
	}
	for _, result := range []string{"completed", "failed"} {
		reconciliations.WithLabelValues(result)
	}
}

// Handler returns the Prometheus scrape handler for the default registry, which
// also carries the Go runtime and process collectors.
func Handler() http.Handler { return promhttp.Handler() }

// ObserveHTTPRequest records one completed API request. status is the numeric
// status code; route should be a Go ServeMux pattern, not a raw path, so the
// label set stays bounded.
func ObserveHTTPRequest(method, route string, status int, seconds float64) {
	httpRequests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	httpDuration.WithLabelValues(method, route).Observe(seconds)
}

// HTTPInFlight returns the in-flight request gauge so the API middleware can
// move it up and down around each request.
func HTTPInFlight() prometheus.Gauge { return httpInFlight }

// ObserveOutboxPublish records one publisher pass.
func ObserveOutboxPublish(published int, err error) {
	if err != nil {
		outboxPublishErrors.Inc()
		return
	}
	if published > 0 {
		outboxPublished.Add(float64(published))
	}
}

// ObserveWebhookDelivery records one delivery outcome (delivered, retrying or
// dead_lettered) and its latency.
func ObserveWebhookDelivery(result string, seconds float64) {
	webhookDeliveries.WithLabelValues(result).Inc()
	webhookDuration.WithLabelValues(result).Observe(seconds)
}

// ObserveReconciliation records a completed or failed reconciliation and the
// counters from its most recent report.
func ObserveReconciliation(result string, snapshotDrift, settlementMismatches int) {
	reconciliations.WithLabelValues(result).Inc()
	if result == "completed" {
		reconcileSnapshotDrift.Set(float64(snapshotDrift))
		reconcileSettlementMismatches.Set(float64(settlementMismatches))
	}
}

// dbPoolCollector exposes pgxpool connection counts as a single gauge with a
// state label, instead of one metric name per state.
type dbPoolCollector struct {
	pool *pgxpool.Pool
	desc *prometheus.Desc
}

func (c *dbPoolCollector) Describe(ch chan<- *prometheus.Desc) { ch <- c.desc }

func (c *dbPoolCollector) Collect(ch chan<- prometheus.Metric) {
	stat := c.pool.Stat()
	ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, float64(stat.TotalConns()), "total")
	ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, float64(stat.IdleConns()), "idle")
	ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, float64(stat.AcquiredConns()), "acquired")
	ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, float64(stat.MaxConns()), "max")
}

// RegisterDBPool adds connection-pool gauges for pool. Call it once per process
// after the store is open.
func RegisterDBPool(pool *pgxpool.Pool) {
	if pool == nil {
		return
	}
	prometheus.MustRegister(&dbPoolCollector{
		pool: pool,
		desc: prometheus.NewDesc(
			"kura_db_pool_connections",
			"PostgreSQL pool connections by state (total, idle, acquired, max).",
			[]string{"state"}, nil,
		),
	})
}

// Serve runs a small metrics/health server for processes that do not already
// have one (the worker). It returns when ctx is cancelled or the listener
// fails. An empty address disables the server.
func Serve(ctx context.Context, addr string, log *slog.Logger) error {
	if addr == "" {
		return nil
	}
	if log == nil {
		log = slog.Default()
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("metrics server listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return ctx.Err()
	case err := <-errCh:
		return err
	}
}
