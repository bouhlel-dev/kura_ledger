package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

const accountColumns = `id, type, currency, owner_id, allow_negative, status, etag, created_at, updated_at`

func scanAccount(row pgx.Row) (*Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.Type, &a.Currency, &a.OwnerID, &a.AllowNegative, &a.Status, &a.ETag, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &a, nil
}

// CreateAccount inserts an account and fills in its server-assigned columns.
func (b base) CreateAccount(ctx context.Context, a *Account) error {
	err := b.q.QueryRow(ctx,
		`INSERT INTO accounts (id, type, currency, owner_id, allow_negative, status)
		 VALUES ($1, $2, $3, $4, $5, 'ACTIVE')
		 RETURNING etag, created_at, updated_at`,
		a.ID, a.Type, a.Currency, a.OwnerID, a.AllowNegative,
	).Scan(&a.ETag, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: account %s", ErrConflict, a.ID)
		}
		return err
	}
	a.Status = "ACTIVE"
	return nil
}

// GetAccount returns one account by id.
func (b base) GetAccount(ctx context.Context, id string) (*Account, error) {
	return scanAccount(b.q.QueryRow(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = $1`, id))
}

// LockAccount fetches an account under a row lock, so a caller can make a
// reservation decision (creating a hold) against state that cannot change until
// its transaction ends. It takes the same lock PostJournal takes, which is what
// serialises holds against transfers on the same account.
func (b base) LockAccount(ctx context.Context, id string) (*Account, error) {
	return scanAccount(b.q.QueryRow(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = $1 FOR UPDATE`, id))
}

// ListAccounts returns at most limit accounts ordered by id, resuming after the
// given id. whereSQL is a caller-built trusted fragment with $n placeholders.
func (b base) ListAccounts(ctx context.Context, whereSQL string, args []any, after string, limit int) ([]*Account, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT ` + accountColumns + ` FROM accounts WHERE true`)
	if whereSQL != "" {
		sb.WriteString(" AND (" + whereSQL + ")")
	}
	if after != "" {
		args = append(args, after)
		sb.WriteString(fmt.Sprintf(" AND id > $%d", len(args)))
	}
	args = append(args, limit+1) // one extra row detects the last page
	sb.WriteString(fmt.Sprintf(" ORDER BY id LIMIT $%d", len(args)))

	rows, err := b.q.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*Account, 0, limit)
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// UpdateAccountStatus changes an account's status with optimistic concurrency:
// the update only applies if the caller's etag still matches the stored one.
func (b base) UpdateAccountStatus(ctx context.Context, id, status string, etag int64) (*Account, error) {
	a, err := scanAccount(b.q.QueryRow(ctx,
		`UPDATE accounts SET status = $2, etag = etag + 1, updated_at = now()
		 WHERE id = $1 AND etag = $3
		 RETURNING `+accountColumns, id, status, etag))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// Either the account does not exist or the etag is stale; the two
			// need different client behaviour, so distinguish them.
			if _, getErr := b.GetAccount(ctx, id); getErr == nil {
				return nil, ErrVersionMismatch
			}
		}
		return nil, err
	}
	return a, nil
}

// BalancesFor returns each account's balance along its normal side, derived from
// the append-only entry log.
func (b base) BalancesFor(ctx context.Context, ids []string) (map[string]int64, error) {
	rows, err := b.q.Query(ctx, `
		SELECT e.account_id,
		       CASE WHEN a.type IN ('ASSET', 'EXPENSE')
		            THEN  sum(CASE WHEN e.direction = 'DEBIT' THEN e.amount_minor ELSE -e.amount_minor END)
		            ELSE -sum(CASE WHEN e.direction = 'DEBIT' THEN e.amount_minor ELSE -e.amount_minor END)
		       END AS balance
		  FROM entries e
		  JOIN accounts a ON a.id = e.account_id
		 WHERE e.account_id = ANY($1::text[])
		 GROUP BY e.account_id, a.type`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]int64, len(ids))
	for rows.Next() {
		var id string
		var balance int64
		if err := rows.Scan(&id, &balance); err != nil {
			return nil, err
		}
		out[id] = balance
	}
	return out, rows.Err()
}
