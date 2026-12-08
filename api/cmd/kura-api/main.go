// Command kura-api serves Kura's HTTP API.
//
// It connects to PostgreSQL, applies pending migrations, then serves the
// resource-oriented REST surface until it receives SIGINT/SIGTERM and drains
// in-flight requests.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kura-project/kura/api/internal/httpx"
	"github.com/kura-project/kura/api/internal/obs"
	"github.com/kura-project/kura/api/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("kura-api exited with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		addr    = flag.String("addr", env("KURA_ADDR", ":8080"), "address to listen on")
		dsn     = flag.String("dsn", env("KURA_DATABASE_URL", "postgres://kura:kura@localhost:5432/kura?sslmode=disable"), "PostgreSQL connection string")
		migrate = flag.Bool("migrate", envBool("KURA_MIGRATE", true), "apply pending migrations before serving")
	)
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel()})))

	ctx := context.Background()
	st, err := store.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer st.Close()

	// Expose pool saturation alongside the request and business metrics.
	obs.RegisterDBPool(st.Pool())

	if *migrate {
		if err := st.Migrate(ctx); err != nil {
			return err
		}
	}

	server := httpx.NewServer(st, slog.Default())
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	// Shut down gracefully: stop accepting, then drain for up to 20s.
	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		slog.Info("kura-api listening", "addr", *addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case sig := <-shutdown:
		slog.Info("kura-api shutting down", "signal", sig.String())
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdownCtx)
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
