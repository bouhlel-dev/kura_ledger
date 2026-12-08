package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Operation is a long-running operation (AIP-151). Input is the request it was
// started with; Response or Error is filled in when it finishes. Operations are
// claimed by the worker with FOR UPDATE SKIP LOCKED, so the API only records a
// request and never blocks on the work itself.
type Operation struct {
	ID        string
	Kind      string
	State     string // PENDING, RUNNING, DONE, FAILED, CANCELLED
	Input     []byte // jsonb
	Response  []byte // jsonb
	Error     []byte // jsonb
	RequestID string
	CreatedAt time.Time
	UpdatedAt time.Time
}

const operationColumns = `id, kind, state, input, response, error, request_id, created_at, updated_at`

func scanOperation(row pgx.Row) (*Operation, error) {
	var o Operation
	err := row.Scan(&o.ID, &o.Kind, &o.State, &o.Input, &o.Response, &o.Error,
		&o.RequestID, &o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &o, nil
}

// CreateOperation inserts a PENDING operation.
func (b base) CreateOperation(ctx context.Context, o *Operation) error {
	err := b.q.QueryRow(ctx,
		`INSERT INTO operations (id, kind, state, input, request_id)
		 VALUES ($1, $2, 'PENDING', $3, $4)
		 RETURNING created_at, updated_at`,
		o.ID, o.Kind, o.Input, o.RequestID).Scan(&o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: operation %s", ErrConflict, o.ID)
		}
		return err
	}
	o.State = "PENDING"
	return nil
}

// GetOperation returns one operation by id.
func (b base) GetOperation(ctx context.Context, id string) (*Operation, error) {
	return scanOperation(b.q.QueryRow(ctx, `SELECT `+operationColumns+` FROM operations WHERE id = $1`, id))
}

// ListOperations returns at most limit operations ordered by id, resuming after
// the given id.
func (b base) ListOperations(ctx context.Context, whereSQL string, args []any, after string, limit int) ([]*Operation, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT ` + operationColumns + ` FROM operations WHERE true`)
	if whereSQL != "" {
		sb.WriteString(" AND (" + whereSQL + ")")
	}
	if after != "" {
		args = append(args, after)
		sb.WriteString(fmt.Sprintf(" AND id > $%d", len(args)))
	}
	args = append(args, limit+1)
	sb.WriteString(fmt.Sprintf(" ORDER BY id LIMIT $%d", len(args)))

	rows, err := b.q.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*Operation, 0, limit)
	for rows.Next() {
		o, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// ClaimOperations atomically moves up to limit PENDING operations of a kind to
// RUNNING and returns them. FOR UPDATE SKIP LOCKED lets several worker replicas
// claim disjoint work without contending.
func (b base) ClaimOperations(ctx context.Context, kind string, limit int) ([]*Operation, error) {
	rows, err := b.q.Query(ctx, `
		UPDATE operations SET state = 'RUNNING', updated_at = now()
		 WHERE id IN (
		     SELECT id FROM operations
		      WHERE state = 'PENDING' AND kind = $1
		      ORDER BY created_at
		      LIMIT $2
		      FOR UPDATE SKIP LOCKED)
		 RETURNING `+operationColumns, kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*Operation
	for rows.Next() {
		o, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// CompleteOperation marks an operation DONE and stores its result.
func (b base) CompleteOperation(ctx context.Context, id string, response []byte) (*Operation, error) {
	return scanOperation(b.q.QueryRow(ctx,
		`UPDATE operations SET state = 'DONE', response = $2, error = NULL, updated_at = now()
		  WHERE id = $1
		  RETURNING `+operationColumns, id, response))
}

// FailOperation marks an operation FAILED and stores a google.rpc.Status.
func (b base) FailOperation(ctx context.Context, id string, status []byte) (*Operation, error) {
	return scanOperation(b.q.QueryRow(ctx,
		`UPDATE operations SET state = 'FAILED', error = $2, updated_at = now()
		  WHERE id = $1
		  RETURNING `+operationColumns, id, status))
}
