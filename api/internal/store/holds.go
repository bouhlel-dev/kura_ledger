package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

const holdColumns = `id, account_id, amount_minor, captured_minor, currency, status,
	captured_journal_id, etag, expires_at, request_id, created_at`

func scanHold(row pgx.Row) (*Hold, error) {
	var h Hold
	err := row.Scan(&h.ID, &h.AccountID, &h.AmountMinor, &h.CapturedMinor, &h.Currency, &h.Status,
		&h.CapturedJournalID, &h.ETag, &h.ExpiresAt, &h.RequestID, &h.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &h, nil
}

// CreateHold inserts an OPEN hold and fills in its server-assigned columns.
func (b base) CreateHold(ctx context.Context, h *Hold) error {
	err := b.q.QueryRow(ctx,
		`INSERT INTO holds (id, account_id, amount_minor, currency, status, expires_at, request_id)
		 VALUES ($1, $2, $3, $4, 'OPEN', $5, $6)
		 RETURNING etag, created_at`,
		h.ID, h.AccountID, h.AmountMinor, h.Currency, h.ExpiresAt, h.RequestID).Scan(&h.ETag, &h.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: hold %s", ErrConflict, h.ID)
		}
		return err
	}
	h.Status = "OPEN"
	return nil
}

// GetHold returns one hold by id.
func (b base) GetHold(ctx context.Context, id string) (*Hold, error) {
	return scanHold(b.q.QueryRow(ctx, `SELECT `+holdColumns+` FROM holds WHERE id = $1`, id))
}

// LockHold fetches a hold under a row lock. Capture and release take it so a
// hold cannot be settled twice by two concurrent requests.
func (b base) LockHold(ctx context.Context, id string) (*Hold, error) {
	return scanHold(b.q.QueryRow(ctx, `SELECT `+holdColumns+` FROM holds WHERE id = $1 FOR UPDATE`, id))
}

// CaptureHold settles a hold: it records how much was captured and the journal
// that moved the funds, and marks the hold CAPTURED. Any remainder is released.
func (b base) CaptureHold(ctx context.Context, id string, capturedMinor int64, journalID string) (*Hold, error) {
	return scanHold(b.q.QueryRow(ctx,
		`UPDATE holds SET status = 'CAPTURED', captured_minor = $2, captured_journal_id = $3, etag = etag + 1
		  WHERE id = $1
		  RETURNING `+holdColumns, id, capturedMinor, journalID))
}

// ReleaseHold frees a hold without moving money.
func (b base) ReleaseHold(ctx context.Context, id string) (*Hold, error) {
	return scanHold(b.q.QueryRow(ctx,
		`UPDATE holds SET status = 'RELEASED', etag = etag + 1
		  WHERE id = $1
		  RETURNING `+holdColumns, id))
}

// ListHolds returns at most limit holds ordered by id, resuming after the given
// id.
func (b base) ListHolds(ctx context.Context, whereSQL string, args []any, after string, limit int) ([]*Hold, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT ` + holdColumns + ` FROM holds WHERE true`)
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

	out := make([]*Hold, 0, limit)
	for rows.Next() {
		h, err := scanHold(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// HoldsHeldFor returns the total amount reserved by OPEN holds per account.
// Only accounts with at least one open hold appear in the result.
func (b base) HoldsHeldFor(ctx context.Context, ids []string) (map[string]int64, error) {
	rows, err := b.q.Query(ctx,
		`SELECT account_id, sum(amount_minor) FROM holds
		  WHERE account_id = ANY($1::text[]) AND status = 'OPEN'
		  GROUP BY account_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]int64)
	for rows.Next() {
		var id string
		var held int64
		if err := rows.Scan(&id, &held); err != nil {
			return nil, err
		}
		out[id] = held
	}
	return out, rows.Err()
}

// AvailableFor returns each account's spendable balance: the derived ledger
// balance minus the funds reserved by open holds.
func (b base) AvailableFor(ctx context.Context, ids []string) (map[string]int64, error) {
	balances, err := b.BalancesFor(ctx, ids)
	if err != nil {
		return nil, err
	}
	held, err := b.HoldsHeldFor(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(ids))
	for _, id := range ids {
		out[id] = balances[id] - held[id]
	}
	return out, nil
}
