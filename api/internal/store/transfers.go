package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

const transferColumns = `id, kind, status, source_id, destination_id, amount_minor, currency,
	dest_amount_minor, dest_currency, fx_rate_num, fx_rate_den, journal_id, refund_of,
	refunded_minor, request_id, created_at`

func scanTransfer(row pgx.Row) (*Transfer, error) {
	var t Transfer
	err := row.Scan(&t.ID, &t.Kind, &t.Status, &t.SourceID, &t.DestinationID, &t.AmountMinor, &t.Currency,
		&t.DestAmountMinor, &t.DestCurrency, &t.FXRateNum, &t.FXRateDen, &t.JournalID, &t.RefundOf,
		&t.RefundedMinor, &t.RequestID, &t.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &t, nil
}

// CreateTransfer inserts a transfer and fills in its server-assigned columns.
func (b base) CreateTransfer(ctx context.Context, t *Transfer) error {
	err := b.q.QueryRow(ctx,
		`INSERT INTO transfers (id, kind, status, source_id, destination_id, amount_minor, currency,
		                        dest_amount_minor, dest_currency, fx_rate_num, fx_rate_den,
		                        journal_id, refund_of, request_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		 RETURNING created_at`,
		t.ID, t.Kind, t.Status, t.SourceID, t.DestinationID, t.AmountMinor, t.Currency,
		t.DestAmountMinor, t.DestCurrency, t.FXRateNum, t.FXRateDen,
		t.JournalID, t.RefundOf, t.RequestID).Scan(&t.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: transfer %s", ErrConflict, t.ID)
		}
		return err
	}
	return nil
}

// GetTransfer returns one transfer by id.
func (b base) GetTransfer(ctx context.Context, id string) (*Transfer, error) {
	return scanTransfer(b.q.QueryRow(ctx, `SELECT `+transferColumns+` FROM transfers WHERE id = $1`, id))
}

// LockTransfer fetches a transfer under a row lock, so two concurrent refunds
// of the same transfer serialise and cannot together exceed its amount.
func (b base) LockTransfer(ctx context.Context, id string) (*Transfer, error) {
	return scanTransfer(b.q.QueryRow(ctx,
		`SELECT `+transferColumns+` FROM transfers WHERE id = $1 FOR UPDATE`, id))
}

// AddRefunded increments a transfer's refunded total and sets its status,
// returning the updated row.
func (b base) AddRefunded(ctx context.Context, id string, amountMinor int64, status string) (*Transfer, error) {
	return scanTransfer(b.q.QueryRow(ctx,
		`UPDATE transfers SET refunded_minor = refunded_minor + $2, status = $3
		  WHERE id = $1
		  RETURNING `+transferColumns, id, amountMinor, status))
}

// ListTransfers returns at most limit transfers ordered by id, resuming after
// the given id. Ids are ULIDs, so id order is creation order.
func (b base) ListTransfers(ctx context.Context, whereSQL string, args []any, after string, limit int) ([]*Transfer, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT ` + transferColumns + ` FROM transfers WHERE true`)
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

	out := make([]*Transfer, 0, limit)
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SumRefunded returns how much of a transfer has already been refunded.
func (b base) SumRefunded(ctx context.Context, transferID string) (int64, error) {
	var total int64
	err := b.q.QueryRow(ctx,
		`SELECT coalesce(sum(amount_minor), 0) FROM transfers
		  WHERE refund_of = $1 AND status = 'COMPLETED'`, transferID).Scan(&total)
	return total, err
}
