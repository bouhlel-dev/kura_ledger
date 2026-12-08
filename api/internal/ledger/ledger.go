// Package ledger implements Kura's immutable double-entry ledger core.
//
// A journal is an atomic set of entries that must balance per currency: total
// debits equal total credits. Entries are append-only; a correction is a new
// reversing journal, never an update. Balances are always derived from entries
// (see Replay), which makes the ledger self-verifying.
//
// This core is pure and in-memory so it can be exercised by property tests
// without a database. The SQL schema in migrations/ enforces the same
// invariants with deferred constraint triggers and immutability triggers.
package ledger

import (
	"fmt"

	"github.com/kura-project/kura/api/internal/money"
)

// Direction is the double-entry side of an entry.
type Direction uint8

const (
	// Debit increases Asset and Expense accounts.
	Debit Direction = 1
	// Credit increases Liability, Equity and Revenue accounts.
	Credit Direction = 2
)

// String returns "DEBIT" or "CREDIT".
func (d Direction) String() string {
	switch d {
	case Debit:
		return "DEBIT"
	case Credit:
		return "CREDIT"
	default:
		return fmt.Sprintf("Direction(%d)", uint8(d))
	}
}

// Opposite returns the other side of the entry.
func (d Direction) Opposite() Direction {
	if d == Debit {
		return Credit
	}
	return Debit
}

// AccountType is the accounting class of an account; it fixes the normal side.
type AccountType string

const (
	Asset     AccountType = "ASSET"
	Liability AccountType = "LIABILITY"
	Equity    AccountType = "EQUITY"
	Revenue   AccountType = "REVENUE"
	Expense   AccountType = "EXPENSE"
)

// Valid reports whether t is a known account type.
func (t AccountType) Valid() bool {
	switch t {
	case Asset, Liability, Equity, Revenue, Expense:
		return true
	default:
		return false
	}
}

// NormalSide is the direction that increases the account.
func (t AccountType) NormalSide() Direction {
	switch t {
	case Asset, Expense:
		return Debit
	default:
		return Credit
	}
}

// Account holds a balance in exactly one currency.
type Account struct {
	ID            string
	Type          AccountType
	Currency      string
	AllowNegative bool
	Frozen        bool
}

// Entry is one side of a journal, in minor units.
type Entry struct {
	AccountID string
	Direction Direction
	Amount    int64 // strictly positive
}

// Journal is an atomic, balanced set of entries in a single currency.
type Journal struct {
	ID       string
	Kind     string
	Currency string
	Entries  []Entry
}

// PostedEntry is an entry committed to the ledger. Sequence numbers are
// assigned in commit order and never reused.
type PostedEntry struct {
	Seq       int64
	JournalID string
	AccountID string
	Direction Direction
	Amount    int64
	Currency  string
}

// Ledger is an append-only set of posted entries plus the accounts they move.
type Ledger struct {
	accounts map[string]Account
	journals map[string]struct{}
	entries  []PostedEntry
	balances map[string]int64
	seq      int64
}

// New returns an empty ledger.
func New() *Ledger {
	return &Ledger{
		accounts: make(map[string]Account),
		journals: make(map[string]struct{}),
		balances: make(map[string]int64),
	}
}

// OpenAccount registers an account. Accounts cannot be modified afterwards;
// close and reopen with a new id instead.
func (l *Ledger) OpenAccount(a Account) error {
	if a.ID == "" {
		return ErrInvalidAccountID
	}
	if !a.Type.Valid() {
		return fmt.Errorf("%w: %q", ErrInvalidAccountType, a.Type)
	}
	if _, err := money.Lookup(a.Currency); err != nil {
		return err
	}
	if _, dup := l.accounts[a.ID]; dup {
		return fmt.Errorf("%w: %s", ErrDuplicateAccount, a.ID)
	}
	l.accounts[a.ID] = a
	return nil
}

// Account returns the account with the given id.
func (l *Ledger) Account(id string) (Account, bool) {
	a, ok := l.accounts[id]
	return a, ok
}

// Balance returns the derived balance of an account, signed along its normal
// side (positive means the account holds value in its usual direction).
func (l *Ledger) Balance(accountID string) (int64, error) {
	if _, ok := l.accounts[accountID]; !ok {
		return 0, fmt.Errorf("%w: %s", ErrUnknownAccount, accountID)
	}
	return l.balances[accountID], nil
}

// Balances returns a copy of every account balance.
func (l *Ledger) Balances() map[string]int64 {
	out := make(map[string]int64, len(l.balances))
	for id, v := range l.balances {
		out[id] = v
	}
	return out
}

// Entries returns a copy of the append-only entry log in commit order.
func (l *Ledger) Entries() []PostedEntry {
	out := make([]PostedEntry, len(l.entries))
	copy(out, l.entries)
	return out
}

// EntryCount returns the number of committed entries.
func (l *Ledger) EntryCount() int { return len(l.entries) }

// TotalsPerCurrency returns, per currency, the sum of debit entries and the sum
// of credit entries. A healthy ledger has equal totals for every currency.
func (l *Ledger) TotalsPerCurrency() map[string][2]int64 {
	out := make(map[string][2]int64)
	for _, e := range l.entries {
		t := out[e.Currency]
		if e.Direction == Debit {
			t[0] += e.Amount
		} else {
			t[1] += e.Amount
		}
		out[e.Currency] = t
	}
	return out
}

// Post validates a journal and, only if it is fully valid, commits it. Post is
// all-or-nothing: a rejected journal leaves the ledger byte-for-byte unchanged.
func (l *Ledger) Post(j Journal) error {
	if j.ID == "" {
		return ErrMissingJournalID
	}
	if len(j.Entries) == 0 {
		return ErrEmptyJournal
	}
	if _, dup := l.journals[j.ID]; dup {
		return fmt.Errorf("%w: %s", ErrDuplicateJournal, j.ID)
	}
	if _, err := money.Lookup(j.Currency); err != nil {
		return err
	}

	// --- Validation phase: nothing is mutated here. ---
	var debits, credits int64
	touched := make([]string, 0, len(j.Entries))
	seen := make(map[string]struct{}, len(j.Entries))

	for _, e := range j.Entries {
		acc, ok := l.accounts[e.AccountID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownAccount, e.AccountID)
		}
		if acc.Frozen {
			return fmt.Errorf("%w: %s", ErrAccountFrozen, e.AccountID)
		}
		if acc.Currency != j.Currency {
			return fmt.Errorf("%w: account %s is %s, journal is %s",
				ErrCurrencyMismatch, e.AccountID, acc.Currency, j.Currency)
		}
		if e.Amount <= 0 {
			return fmt.Errorf("%w: %s got %d", ErrNonPositiveAmount, e.AccountID, e.Amount)
		}
		var err error
		switch e.Direction {
		case Debit:
			if debits, err = money.Add(debits, e.Amount); err != nil {
				return err
			}
		case Credit:
			if credits, err = money.Add(credits, e.Amount); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: %d", ErrInvalidDirection, uint8(e.Direction))
		}
		if _, ok := seen[e.AccountID]; !ok {
			seen[e.AccountID] = struct{}{}
			touched = append(touched, e.AccountID)
		}
	}

	if debits != credits {
		return fmt.Errorf("%w: debits=%d credits=%d %s", ErrUnbalanced, debits, credits, j.Currency)
	}

	// Project the resulting balance of every touched account before committing,
	// so an overdraft or overflow rejects the journal without side effects.
	next := make(map[string]int64, len(touched))
	for _, id := range touched {
		next[id] = l.balances[id]
	}
	for _, e := range j.Entries {
		acc := l.accounts[e.AccountID]
		v, err := money.Add(next[e.AccountID], balanceDelta(acc.Type, e.Direction, e.Amount))
		if err != nil {
			return err
		}
		next[e.AccountID] = v
	}
	for _, id := range touched {
		if next[id] < 0 && !l.accounts[id].AllowNegative {
			return fmt.Errorf("%w: account %s would be %d %s",
				ErrOverdraft, id, next[id], l.accounts[id].Currency)
		}
	}

	// --- Commit phase. ---
	for _, e := range j.Entries {
		l.seq++
		l.entries = append(l.entries, PostedEntry{
			Seq:       l.seq,
			JournalID: j.ID,
			AccountID: e.AccountID,
			Direction: e.Direction,
			Amount:    e.Amount,
			Currency:  j.Currency,
		})
		l.balances[e.AccountID] = next[e.AccountID]
	}
	l.journals[j.ID] = struct{}{}
	return nil
}

// Replay recomputes every balance from the entry log alone. Comparing Replay
// with Balances is the ledger's self-check: derived state must be reproducible.
func (l *Ledger) Replay() (map[string]int64, error) {
	out := make(map[string]int64, len(l.accounts))
	for _, e := range l.entries {
		acc, ok := l.accounts[e.AccountID]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnknownAccount, e.AccountID)
		}
		v, err := money.Add(out[e.AccountID], balanceDelta(acc.Type, e.Direction, e.Amount))
		if err != nil {
			return nil, err
		}
		out[e.AccountID] = v
	}
	return out, nil
}

// balanceDelta is the signed effect of an entry on the account balance, along
// the account's normal side.
func balanceDelta(t AccountType, d Direction, amount int64) int64 {
	if d == t.NormalSide() {
		return amount
	}
	return -amount
}
