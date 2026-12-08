// Package store is Kura's PostgreSQL persistence layer.
//
// Every query is defined once as a method on base, which holds a DBTX. Store
// (backed by the pool) and Tx (backed by a transaction) embed base, so the same
// code runs inside or outside a transaction, and the service layer can accept
// either through the Repo interface.
package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kura-project/kura/migrations"
)

// DBTX is satisfied by both *pgxpool.Pool and pgx.Tx.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Domain errors. Handlers translate these into AIP statuses.
var (
	ErrNotFound         = errors.New("store: resource not found")
	ErrConflict         = errors.New("store: resource already exists")
	ErrAccountFrozen    = errors.New("store: account is frozen")
	ErrCurrencyMismatch = errors.New("store: account currency does not match")
	ErrVersionMismatch  = errors.New("store: etag does not match")
)

// InsufficientFundsError reports an overdraft attempt with enough context for
// a precise message and for ErrorInfo metadata.
type InsufficientFundsError struct {
	AccountID string
	Currency  string
	Balance   int64
	Required  int64
}

func (e *InsufficientFundsError) Error() string {
	return fmt.Sprintf("store: account %s has %d, needs %d %s", e.AccountID, e.Balance, e.Required, e.Currency)
}

// FrozenError reports a journal that touched an account which is not ACTIVE.
type FrozenError struct {
	AccountID string
	Status    string
}

func (e *FrozenError) Error() string {
	return fmt.Sprintf("store: account %s is %s", e.AccountID, e.Status)
}

// Is keeps errors.Is(err, ErrAccountFrozen) working for callers that only care
// about the class of failure.
func (e *FrozenError) Is(target error) bool { return target == ErrAccountFrozen }

// CurrencyMismatchError reports a journal posted in a currency that does not
// match one of the accounts it touches.
type CurrencyMismatchError struct {
	AccountID       string
	AccountCurrency string
	EntryCurrency   string
}

func (e *CurrencyMismatchError) Error() string {
	return fmt.Sprintf("store: account %s is %s, journal is %s",
		e.AccountID, e.AccountCurrency, e.EntryCurrency)
}

func (e *CurrencyMismatchError) Is(target error) bool { return target == ErrCurrencyMismatch }

// Account is a row of the accounts table.
type Account struct {
	ID            string
	Type          string
	Currency      string
	OwnerID       *string
	AllowNegative bool
	Status        string
	ETag          int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Journal is a row of the journals table.
type Journal struct {
	ID        string
	Kind      string
	Currency  string
	RequestID string
	CreatedAt time.Time
}

// Entry is one side of a journal.
type Entry struct {
	Seq       int64
	JournalID string
	AccountID string
	Direction string
	Amount    int64
	Currency  string
}

// Transfer is a row of the transfers table.
type Transfer struct {
	ID              string
	Kind            string
	Status          string
	SourceID        *string
	DestinationID   *string
	AmountMinor     int64
	Currency        string
	DestAmountMinor *int64
	DestCurrency    *string
	FXRateNum       *int64
	FXRateDen       *int64
	JournalID       *string
	RefundOf        *string
	RefundedMinor   int64
	RequestID       string
	CreatedAt       time.Time
}

// APIKey is the part of a key row needed to authenticate a request.
type APIKey struct {
	ID                 string
	Name               string
	Scopes             []string
	RateLimitPerMinute int
	Status             string
}

// Hold is a row of the holds table: funds reserved on an account without
// moving them.
type Hold struct {
	ID                string
	AccountID         string
	AmountMinor       int64
	CapturedMinor     int64
	Currency          string
	Status            string // OPEN, CAPTURED, RELEASED, EXPIRED
	CapturedJournalID *string
	ETag              int64
	ExpiresAt         *time.Time
	RequestID         string
	CreatedAt         time.Time
}

// FXRate is an exact rational rate: one unit of Base is RateNum/RateDen of
// Quote. Floats never touch money.
type FXRate struct {
	Base        string
	Quote       string
	RateNum     int64
	RateDen     int64
	Source      string
	EffectiveAt time.Time
}

// IdemRecord is a persisted idempotency key.
type IdemRecord struct {
	Key          string
	RequestHash  []byte
	State        string
	StatusCode   *int
	ResponseBody []byte
	ResourceID   *string
	ExpiresAt    time.Time
}

// AuditEntry is one immutable audit record.
type AuditEntry struct {
	Actor     string
	Action    string
	Resource  string
	RequestID string
	Before    any
	After     any
}

// base carries the DBTX every query runs against.
type base struct{ q DBTX }

// Store is a pool-backed repository, used for reads and for single-statement
// writes that do not need an explicit transaction.
type Store struct {
	base
	pool *pgxpool.Pool
}

// Tx is a transaction-backed repository.
type Tx struct {
	base
	tx pgx.Tx
}

// Open connects to PostgreSQL and verifies the connection.
func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("store: parse dsn: %w", err)
	}
	cfg.MaxConns = 32
	cfg.MinConns = 2
	cfg.MaxConnLifetime = time.Hour
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	return &Store{base: base{q: pool}, pool: pool}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// Pool exposes the underlying pool for health checks and metrics.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Begin starts a transaction with read-committed isolation. Kura keeps
// correctness with explicit row locks in a deterministic order (see PostJournal)
// rather than by requiring serializable isolation, so read-committed plus
// ordered locking is the default and avoids serialization-failure retries.
func (s *Store) Begin(ctx context.Context) (*Tx, error) {
	return s.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
}

// BeginTx starts a transaction with explicit options.
func (s *Store) BeginTx(ctx context.Context, opts pgx.TxOptions) (*Tx, error) {
	tx, err := s.pool.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Tx{base: base{q: tx}, tx: tx}, nil
}

// Commit commits the transaction.
func (t *Tx) Commit(ctx context.Context) error { return t.tx.Commit(ctx) }

// Rollback aborts the transaction; it is a no-op after a successful commit.
func (t *Tx) Rollback(ctx context.Context) error { return t.tx.Rollback(ctx) }

// Run executes fn inside a transaction, committing on success and rolling back
// on error or panic.
func (s *Store) Run(ctx context.Context, fn func(*Tx) error) error {
	tx, err := s.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Migrate applies every embedded migration that has not been applied yet, in
// filename order. Each file carries its own BEGIN/COMMIT, so it is executed
// with the simple protocol as a single multi-statement command.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("store: create schema_migrations: %w", err)
	}

	applied := map[string]bool{}
	rows, err := s.pool.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		if applied[name] {
			continue
		}
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, string(body), pgx.QueryExecModeSimpleProtocol); err != nil {
			return fmt.Errorf("store: apply migration %s: %w", name, err)
		}
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING`, name); err != nil {
			return fmt.Errorf("store: record migration %s: %w", name, err)
		}
	}
	return nil
}

// Repo is the persistence surface the service layer depends on. *Store and *Tx
// both implement it, so a handler decides whether an operation joins a
// transaction (mutations, under the idempotency middleware) or not (reads).
type Repo interface {
	CreateAccount(ctx context.Context, a *Account) error
	GetAccount(ctx context.Context, id string) (*Account, error)
	LockAccount(ctx context.Context, id string) (*Account, error)
	ListAccounts(ctx context.Context, where string, args []any, after string, limit int) ([]*Account, error)
	UpdateAccountStatus(ctx context.Context, id, status string, etag int64) (*Account, error)
	BalancesFor(ctx context.Context, ids []string) (map[string]int64, error)
	AvailableFor(ctx context.Context, ids []string) (map[string]int64, error)
	HoldsHeldFor(ctx context.Context, ids []string) (map[string]int64, error)

	PostJournal(ctx context.Context, j *JournalPost) error
	GetJournal(ctx context.Context, id string) (*Journal, error)
	ListEntries(ctx context.Context, journalID string) ([]Entry, error)

	CreateTransfer(ctx context.Context, t *Transfer) error
	GetTransfer(ctx context.Context, id string) (*Transfer, error)
	LockTransfer(ctx context.Context, id string) (*Transfer, error)
	AddRefunded(ctx context.Context, id string, amountMinor int64, status string) (*Transfer, error)
	ListTransfers(ctx context.Context, where string, args []any, after string, limit int) ([]*Transfer, error)
	SumRefunded(ctx context.Context, transferID string) (int64, error)

	CreateHold(ctx context.Context, h *Hold) error
	GetHold(ctx context.Context, id string) (*Hold, error)
	LockHold(ctx context.Context, id string) (*Hold, error)
	CaptureHold(ctx context.Context, id string, capturedMinor int64, journalID string) (*Hold, error)
	ReleaseHold(ctx context.Context, id string) (*Hold, error)
	ListHolds(ctx context.Context, where string, args []any, after string, limit int) ([]*Hold, error)

	GetFXRate(ctx context.Context, base, quote string) (*FXRate, error)

	InsertOutboxEvent(ctx context.Context, e *OutboxEvent) error

	CreateWebhookEndpoint(ctx context.Context, e *WebhookEndpoint) error
	GetWebhookEndpoint(ctx context.Context, id string) (*WebhookEndpoint, error)
	ListWebhookEndpoints(ctx context.Context, where string, args []any, after string, limit int) ([]*WebhookEndpoint, error)
	UpdateWebhookEndpointStatus(ctx context.Context, id, status string) (*WebhookEndpoint, error)
	GetWebhookDelivery(ctx context.Context, id string) (*WebhookDelivery, error)
	ListWebhookDeliveries(ctx context.Context, where string, args []any, before string, limit int) ([]*WebhookDelivery, error)
	RedeliverDelivery(ctx context.Context, id string) (*WebhookDelivery, error)

	CreateOperation(ctx context.Context, o *Operation) error
	GetOperation(ctx context.Context, id string) (*Operation, error)
	ListOperations(ctx context.Context, where string, args []any, after string, limit int) ([]*Operation, error)
	CompleteOperation(ctx context.Context, id string, response []byte) (*Operation, error)
	FailOperation(ctx context.Context, id string, status []byte) (*Operation, error)

	CreateReconciliation(ctx context.Context, r *Reconciliation) error
	GetReconciliation(ctx context.Context, id string) (*Reconciliation, error)
	ListReconciliations(ctx context.Context, where string, args []any, after string, limit int) ([]*Reconciliation, error)
	CurrencyTotals(ctx context.Context) ([]CurrencyTotal, error)
	SnapshotDrift(ctx context.Context, limit int) ([]SnapshotDriftRow, error)
	TransfersByIDs(ctx context.Context, ids []string) (map[string]*Transfer, error)

	InsertAudit(ctx context.Context, e *AuditEntry) error
	GetAPIKeyByHash(ctx context.Context, hash []byte) (*APIKey, error)
	TouchAPIKey(ctx context.Context, id string) error

	IdemReserve(ctx context.Context, key string, requestHash []byte, method, path string, expires time.Time) (bool, error)
	IdemLock(ctx context.Context, key string) (*IdemRecord, error)
	IdemComplete(ctx context.Context, key string, statusCode int, body []byte, resourceID string) error
}

// isUniqueViolation reports whether err is a PostgreSQL unique-constraint error.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
