// Command kura-worker publishes Kura's transactional outbox, delivers its
// webhooks and runs its reconciliation operations.
//
// It runs three independent loops against the same database: a publisher that
// turns committed outbox events into per-endpoint deliveries, a deliverer that
// POSTs those deliveries with an HMAC signature, retrying with backoff and
// parking exhausted deliveries in the dead-letter queue, and a reconciler that
// checks the ledger against itself and against an external settlement file.
// Money never moves here, so the API stays fast and a webhook or reconciliation
// outage cannot block a payment.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/kura-project/kura/api/internal/obs"
	"github.com/kura-project/kura/api/internal/outbox"
	"github.com/kura-project/kura/api/internal/reconcile"
	"github.com/kura-project/kura/api/internal/service"
	"github.com/kura-project/kura/api/internal/store"
	"github.com/kura-project/kura/api/internal/webhook"
)

func main() {
	if err := run(); err != nil && err != context.Canceled {
		slog.Error("kura-worker exited with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		dsn         = flag.String("dsn", env("KURA_DATABASE_URL", "postgres://kura:kura@localhost:5432/kura?sslmode=disable"), "PostgreSQL connection string")
		metricsAddr = flag.String("metrics-addr", env("KURA_METRICS_ADDR", ":9091"), "address for the metrics/health server; empty disables it")
		migrate     = flag.Bool("migrate", envBool("KURA_MIGRATE", false), "apply pending migrations before starting")
		pollMS      = flag.Int("poll-interval-ms", envInt("KURA_WORKER_POLL_INTERVAL_MS", 1000), "how often to poll for work")
		maxAttempts = flag.Int("webhook-max-attempts", envInt("KURA_WEBHOOK_MAX_ATTEMPTS", webhook.DefaultMaxAttempts), "attempts before a delivery is dead-lettered")
		timeoutS    = flag.Int("webhook-timeout-seconds", envInt("KURA_WEBHOOK_TIMEOUT_SECONDS", 10), "per-request webhook timeout")
	)
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel()})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer st.Close()

	// The worker exposes its own metrics (outbox, webhook, reconcile and pool
	// saturation) because it has no other HTTP surface.
	obs.RegisterDBPool(st.Pool())

	if *migrate {
		if err := st.Migrate(ctx); err != nil {
			return err
		}
	}

	poll := time.Duration(*pollMS) * time.Millisecond

	publisher := outbox.NewPublisher(st, slog.Default())
	deliverer := webhook.NewDeliverer(st, slog.Default(), webhook.Options{
		MaxAttempts:  *maxAttempts,
		HTTPTimeout:  time.Duration(*timeoutS) * time.Second,
		PollInterval: poll,
	})
	reconciler := reconcile.NewRunner(st, service.New(), slog.Default())

	// One worker replica drains the outbox; scaling out is safe because the
	// publisher and the deliverer both claim work with FOR UPDATE SKIP LOCKED.
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		if err := obs.Serve(ctx, *metricsAddr, slog.Default()); err != nil && ctx.Err() == nil {
			slog.Error("metrics server stopped", "error", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := publisher.Run(ctx, poll); err != nil {
			slog.Info("outbox publisher stopped", "reason", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := deliverer.Run(ctx); err != nil {
			slog.Info("webhook deliverer stopped", "reason", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := reconciler.Run(ctx, poll); err != nil {
			slog.Info("reconciler stopped", "reason", err)
		}
	}()

	slog.Info("kura-worker started", "poll_interval", poll, "max_attempts", *maxAttempts)
	wg.Wait()
	slog.Info("kura-worker stopped")
	return ctx.Err()
}

// env returns the value of key, or def when it is unset or empty.
func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envBool parses a boolean environment variable, falling back to def.
func envBool(key string, def bool) bool {
	switch os.Getenv(key) {
	case "1", "true", "TRUE", "yes":
		return true
	case "0", "false", "FALSE", "no":
		return false
	default:
		return def
	}
}

// envInt parses an integer environment variable, falling back to def.
func envInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// logLevel reads KURA_LOG_LEVEL (debug, info, warn, error), defaulting to info.
func logLevel() slog.Level {
	switch os.Getenv("KURA_LOG_LEVEL") {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
