package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// PostEntry is one side of a journal to be written.
type PostEntry struct {
	AccountID string
	Direction string // DEBIT or CREDIT
	Amount    int64  // minor units, strictly positive
	Currency  string // optional; defaults to the journal's currency
}

// JournalPost is a balanced set of entries committed atomically.
type JournalPost struct {
	ID        string
	Kind      string
	Currency  string
	RequestID string
	Entries   []PostEntry
}

// PostJournal is the single write path into the ledger.
//
// Correctness under concurrency comes from two rules, both enforced here:
//
//  1. Every account touched by the journal is locked with SELECT ... FOR UPDATE
//     in ascending id order. Two journals that share accounts therefore acquire
//     locks in the same order, which makes deadlock impossible, and the balance
//     each transaction reads cannot be changed before it commits.
//  2. Balances are validated against the entry log after the locks are held, so
//     two concurrent transfers out of the same wallet cannot both pass an
//     overdraft check on the same starting balance. The check uses the available
//     balance (ledger balance minus funds reserved by open holds), so a hold
//     cannot be spent twice.
//
// The journal row and its entries are inserted in the caller's transaction, so a
// failure anywhere leaves neither behind. The database independently re-checks
// that the journal balances in every currency it touches (deferred constraint
// trigger) at commit time.
func (b base) PostJournal(ctx context.Context, j *JournalPost) error {
	if len(j.Entries) == 0 {
		return fmt.Errorf("store: journal %s has no entries", j.ID)
	}

	ids := touchedAccounts(j.Entries)
	accounts, err := b.lockAccounts(ctx, ids)
	if err != nil {
		return err
	}

	currencies := make([]string, len(j.Entries))
	deltas := make(map[string]int64, len(ids))
	for i, e := range j.Entries {
		currency := e.Currency
		if currency == "" {
			currency = j.Currency
		}
		currencies[i] = currency

		a, ok := accounts[e.AccountID]
		if !ok {
			return fmt.Errorf("%w: account %s", ErrNotFound, e.AccountID)
		}
		if a.Status != "ACTIVE" {
			return &FrozenError{AccountID: e.AccountID, Status: a.Status}
		}
		if a.Currency != currency {
			return &CurrencyMismatchError{
				AccountID:       e.AccountID,
				AccountCurrency: a.Currency,
				EntryCurrency:   currency,
			}
		}
		deltas[e.AccountID] += signedDelta(a.Type, e.Direction, e.Amount)
	}

	available, err := b.AvailableFor(ctx, ids)
	if err != nil {
		return err
	}
	for id, delta := range deltas {
		a := accounts[id]
		if next := available[id] + delta; next < 0 && !a.AllowNegative {
			return &InsufficientFundsError{
				AccountID: id,
				Currency:  a.Currency,
				Balance:   available[id],
				Required:  -delta,
			}
		}
	}

	if _, err := b.q.Exec(ctx,
		`INSERT INTO journals (id, kind, currency, request_id) VALUES ($1, $2, $3, $4)`,
		j.ID, j.Kind, j.Currency, j.RequestID); err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: journal %s", ErrConflict, j.ID)
		}
		return err
	}

	var sb strings.Builder
	sb.WriteString(`INSERT INTO entries (journal_id, account_id, direction, amount_minor, currency) VALUES `)
	args := make([]any, 0, len(j.Entries)*5)
	for i, e := range j.Entries {
		if i > 0 {
			sb.WriteString(", ")
		}
		n := i * 5
		fmt.Fprintf(&sb, "($%d, $%d, $%d, $%d, $%d)", n+1, n+2, n+3, n+4, n+5)
		args = append(args, j.ID, e.AccountID, e.Direction, e.Amount, currencies[i])
	}
	if _, err := b.q.Exec(ctx, sb.String(), args...); err != nil {
		return err
	}
	return nil
}

// lockAccounts locks the given accounts in ascending id order and returns them.
func (b base) lockAccounts(ctx context.Context, ids []string) (map[string]*Account, error) {
	rows, err := b.q.Query(ctx,
		`SELECT `+accountColumns+` FROM accounts WHERE id = ANY($1::text[]) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]*Account, len(ids))
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out[a.ID] = a
	}
	return out, rows.Err()
}

// GetJournal returns a journal header.
func (b base) GetJournal(ctx context.Context, id string) (*Journal, error) {
	var j Journal
	err := b.q.QueryRow(ctx,
		`SELECT id, kind, currency, request_id, created_at FROM journals WHERE id = $1`, id).
		Scan(&j.ID, &j.Kind, &j.Currency, &j.RequestID, &j.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &j, nil
}

// ListEntries returns a journal's entries in commit order.
func (b base) ListEntries(ctx context.Context, journalID string) ([]Entry, error) {
	rows, err := b.q.Query(ctx,
		`SELECT seq, journal_id, account_id, direction, amount_minor, currency
		   FROM entries WHERE journal_id = $1 ORDER BY seq`, journalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Seq, &e.JournalID, &e.AccountID, &e.Direction, &e.Amount, &e.Currency); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// signedDelta is the entry's effect on the account balance along the account's
// normal side (debit-normal for assets and expenses, credit-normal otherwise).
func signedDelta(accountType, direction string, amount int64) int64 {
	var d int64
	if direction == "DEBIT" {
		d = amount
	} else {
		d = -amount
	}
	if accountType != "ASSET" && accountType != "EXPENSE" {
		return -d
	}
	return d
}

// touchedAccounts returns the distinct account ids in ascending order, which is
// the lock order every transaction uses.
func touchedAccounts(entries []PostEntry) []string {
	seen := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		seen[e.AccountID] = struct{}{}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
