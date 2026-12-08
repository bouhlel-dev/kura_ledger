// Package reconcile runs Kura's reconciliation operations.
//
// A reconciliation is a long-running operation (AIP-151): the API records the
// request and returns immediately, and this worker later claims it, checks the
// ledger against itself and against an external settlement file, stores an
// immutable report and completes the operation.
//
// Claiming and running happen in one transaction, so a crash mid-run rolls the
// claim back and the operation is simply retried rather than left RUNNING
// forever. ClaimOperations uses FOR UPDATE SKIP LOCKED, so several worker
// replicas share the work without ever running the same operation twice.
package reconcile

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/obs"
	"github.com/kura-project/kura/api/internal/service"
	"github.com/kura-project/kura/api/internal/store"
)

// Defaults for the reconciliation loop.
const (
	DefaultBatch        = 10
	DefaultPollInterval = 5 * time.Second
)

// Runner claims reconciliation operations and executes them.
type Runner struct {
	store *store.Store
	svc   *service.Service
	log   *slog.Logger
	batch int
}

// NewRunner returns a Runner. A nil logger discards output and a nil service
// uses a default one.
func NewRunner(st *store.Store, svc *service.Service, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	if svc == nil {
		svc = service.New()
	}
	return &Runner{store: st, svc: svc, log: log, batch: DefaultBatch}
}

// SetBatch overrides how many operations one pass claims.
func (r *Runner) SetBatch(n int) {
	if n > 0 {
		r.batch = n
	}
}

// RunOnce claims a batch of PENDING reconciliation operations and runs each.
//
// Claiming and running share a transaction: if a run fails with a database
// error the whole pass rolls back and the operations are retried. A run that
// merely finds a discrepancy still commits, because a report of an out-of-
// balance ledger is a successful run.
func (r *Runner) RunOnce(ctx context.Context) (int, error) {
	processed := 0
	err := r.store.Run(ctx, func(tx *store.Tx) error {
		ops, err := tx.ClaimOperations(ctx, service.OperationKindReconcile, r.batch)
		if err != nil {
			return err
		}
		for _, op := range ops {
			if err := r.runOne(ctx, tx, op); err != nil {
				return err
			}
			processed++
		}
		return nil
	})
	return processed, err
}

// runOne executes one claimable operation inside the caller's transaction,
// storing the report and completing (or failing) the operation atomically.
func (r *Runner) runOne(ctx context.Context, q store.Repo, op *store.Operation) error {
	rep, runErr := r.svc.RunReconciliation(ctx, q, op)
	if rep != nil {
		if err := q.CreateReconciliation(ctx, rep); err != nil {
			return err
		}
	}
	if runErr != nil {
		status, _ := json.Marshal(aip.AsError(runErr).Render("en", op.RequestID))
		if _, err := q.FailOperation(ctx, op.ID, status); err != nil {
			return err
		}
		obs.ObserveReconciliation("failed", 0, 0)
		r.log.Error("reconciliation failed", "operation_id", op.ID, "error", runErr)
		return nil
	}
	response, err := json.Marshal(map[string]any{
		"name":             "reconciliations/" + rep.ID,
		"reconciliationId": rep.ID,
	})
	if err != nil {
		return err
	}
	if _, err := q.CompleteOperation(ctx, op.ID, response); err != nil {
		return err
	}
	obs.ObserveReconciliation("completed", rep.SnapshotDrift, rep.CSVMismatches)
	r.log.Info("reconciliation completed",
		"operation_id", op.ID, "reconciliation_id", rep.ID,
		"total_debits", rep.TotalDebits, "total_credits", rep.TotalCredits,
		"snapshot_drift", rep.SnapshotDrift, "settlement_mismatches", rep.CSVMismatches)
	return nil
}

// Run reconciles in a loop until ctx is cancelled. It drains any backlog, then
// waits interval before polling again.
func (r *Runner) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = DefaultPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		for {
			n, err := r.RunOnce(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				r.log.Error("reconciliation pass failed", "error", err)
				break
			}
			if n == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
