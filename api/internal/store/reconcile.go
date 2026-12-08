package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Reconciliation is the stored report of one reconciliation run. It is produced
// by the worker from an operation's input and is immutable once written.
type Reconciliation struct {
	ID            string
	OperationID   *string
	Status        string // RUNNING, COMPLETED, FAILED
	TotalDebits   int64
	TotalCredits  int64
	SnapshotDrift int
	CSVMismatches int
	Details       []byte // jsonb
	CreatedAt     time.Time
}

// CurrencyTotal is the sum of debits and credits of one currency across the
// whole entry log. A balanced ledger has Debits == Credits for every currency.
type CurrencyTotal struct {
	Currency string
	Debits   int64
	Credits  int64
}

// SnapshotDriftRow is a materialised balance that disagrees with the entry log
// it was derived from.
type SnapshotDriftRow struct {
	AccountID     string
	UptoSeq       int64
	SnapshotMinor int64
	DerivedMinor  int64
}

const reconciliationColumns = `id, operation_id, status, total_debits, total_credits,
	snapshot_drift, csv_mismatches, details, created_at`

func scanReconciliation(row pgx.Row) (*Reconciliation, error) {
	var r Reconciliation
	err := row.Scan(&r.ID, &r.OperationID, &r.Status, &r.TotalDebits, &r.TotalCredits,
		&r.SnapshotDrift, &r.CSVMismatches, &r.Details, &r.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &r, nil
}

// CreateReconciliation inserts a completed report.
func (b base) CreateReconciliation(ctx context.Context, r *Reconciliation) error {
	err := b.q.QueryRow(ctx,
		`INSERT INTO reconciliations (id, operation_id, status, total_debits, total_credits,
		                              snapshot_drift, csv_mismatches, details)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING created_at`,
		r.ID, r.OperationID, r.Status, r.TotalDebits, r.TotalCredits,
		r.SnapshotDrift, r.CSVMismatches, r.Details).Scan(&r.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: reconciliation %s", ErrConflict, r.ID)
		}
		return err
	}
	return nil
}

// GetReconciliation returns one report by id.
func (b base) GetReconciliation(ctx context.Context, id string) (*Reconciliation, error) {
	return scanReconciliation(b.q.QueryRow(ctx,
		`SELECT `+reconciliationColumns+` FROM reconciliations WHERE id = $1`, id))
}

// ListReconciliations returns at most limit reports ordered by id, resuming
// after the given id.
func (b base) ListReconciliations(ctx context.Context, whereSQL string, args []any, after string, limit int) ([]*Reconciliation, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT ` + reconciliationColumns + ` FROM reconciliations WHERE true`)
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

	out := make([]*Reconciliation, 0, limit)
	for rows.Next() {
		r, err := scanReconciliation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CurrencyTotals returns the debit and credit sums of every currency present in
// the entry log. This is the debits == credits check at its widest scope.
func (b base) CurrencyTotals(ctx context.Context) ([]CurrencyTotal, error) {
	rows, err := b.q.Query(ctx, `
		SELECT currency,
		       coalesce(sum(amount_minor) FILTER (WHERE direction = 'DEBIT'), 0)  AS debits,
		       coalesce(sum(amount_minor) FILTER (WHERE direction = 'CREDIT'), 0) AS credits
		  FROM entries
		 GROUP BY currency
		 ORDER BY currency`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []CurrencyTotal
	for rows.Next() {
		var t CurrencyTotal
		if err := rows.Scan(&t.Currency, &t.Debits, &t.Credits); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SnapshotDrift returns up to limit materialised balances that disagree with the
// entry log up to the snapshot's sequence number. The ledger is the truth, so
// any row here means a stale or corrupt cache.
func (b base) SnapshotDrift(ctx context.Context, limit int) ([]SnapshotDriftRow, error) {
	rows, err := b.q.Query(ctx, `
		WITH derived AS (
		    SELECT s.account_id, s.upto_seq, s.balance_minor,
		           CASE WHEN a.type IN ('ASSET', 'EXPENSE')
		                THEN  coalesce(sum(CASE WHEN e.direction = 'DEBIT' THEN e.amount_minor ELSE -e.amount_minor END), 0)
		                ELSE -coalesce(sum(CASE WHEN e.direction = 'DEBIT' THEN e.amount_minor ELSE -e.amount_minor END), 0)
		           END AS derived_balance
		      FROM balance_snapshots s
		      JOIN accounts a ON a.id = s.account_id
		      LEFT JOIN entries e ON e.account_id = s.account_id AND e.seq <= s.upto_seq
		     GROUP BY s.account_id, s.upto_seq, s.balance_minor, a.type
		)
		SELECT account_id, upto_seq, balance_minor, derived_balance
		  FROM derived
		 WHERE balance_minor <> derived_balance
		 ORDER BY account_id, upto_seq
		 LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SnapshotDriftRow
	for rows.Next() {
		var d SnapshotDriftRow
		if err := rows.Scan(&d.AccountID, &d.UptoSeq, &d.SnapshotMinor, &d.DerivedMinor); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// TransfersByIDs returns the transfers with the given ids, keyed by id. Missing
// ids simply do not appear in the map.
func (b base) TransfersByIDs(ctx context.Context, ids []string) (map[string]*Transfer, error) {
	if len(ids) == 0 {
		return map[string]*Transfer{}, nil
	}
	rows, err := b.q.Query(ctx,
		`SELECT `+transferColumns+` FROM transfers WHERE id = ANY($1::text[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]*Transfer, len(ids))
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			return nil, err
		}
		out[t.ID] = t
	}
	return out, rows.Err()
}
