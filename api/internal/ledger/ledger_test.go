package ledger_test

import (
	"errors"
	"testing"

	"github.com/kura-project/kura/api/internal/ledger"
	"github.com/kura-project/kura/api/internal/money"
)

// demo builds the ledger used by the deterministic tests: the bank's cash
// asset, a revenue account, and three customer wallets (liabilities).
func demo(t *testing.T) *ledger.Ledger {
	t.Helper()
	l := ledger.New()
	for _, a := range []ledger.Account{
		{ID: "cash", Type: ledger.Asset, Currency: "USD", AllowNegative: true},
		{ID: "fees", Type: ledger.Revenue, Currency: "USD", AllowNegative: true},
		{ID: "alice", Type: ledger.Liability, Currency: "USD"},
		{ID: "bob", Type: ledger.Liability, Currency: "USD"},
		{ID: "reserve", Type: ledger.Asset, Currency: "EUR", AllowNegative: true},
	} {
		if err := l.OpenAccount(a); err != nil {
			t.Fatalf("OpenAccount(%s): %v", a.ID, err)
		}
	}
	return l
}

func deposit(t *testing.T, l *ledger.Ledger, id, wallet string, amount int64) {
	t.Helper()
	err := l.Post(ledger.Journal{
		ID: id, Kind: "DEPOSIT", Currency: "USD",
		Entries: []ledger.Entry{
			{AccountID: "cash", Direction: ledger.Debit, Amount: amount},
			{AccountID: wallet, Direction: ledger.Credit, Amount: amount},
		},
	})
	if err != nil {
		t.Fatalf("deposit %s: %v", id, err)
	}
}

func balance(t *testing.T, l *ledger.Ledger, id string) int64 {
	t.Helper()
	v, err := l.Balance(id)
	if err != nil {
		t.Fatalf("Balance(%s): %v", id, err)
	}
	return v
}

func TestDepositThenTransferMovesMoney(t *testing.T) {
	l := demo(t)
	deposit(t, l, "j1", "alice", 10_000)

	if got := balance(t, l, "alice"); got != 10_000 {
		t.Fatalf("alice = %d, want 10000", got)
	}
	if got := balance(t, l, "cash"); got != 10_000 {
		t.Fatalf("cash = %d, want 10000 (asset is debit-normal)", got)
	}

	err := l.Post(ledger.Journal{
		ID: "j2", Kind: "TRANSFER", Currency: "USD",
		Entries: []ledger.Entry{
			{AccountID: "alice", Direction: ledger.Debit, Amount: 4_000},
			{AccountID: "bob", Direction: ledger.Credit, Amount: 4_000},
		},
	})
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if got := balance(t, l, "alice"); got != 6_000 {
		t.Errorf("alice = %d, want 6000", got)
	}
	if got := balance(t, l, "bob"); got != 4_000 {
		t.Errorf("bob = %d, want 4000", got)
	}
	if got := balance(t, l, "cash"); got != 10_000 {
		t.Errorf("cash = %d, want 10000; internal transfer must not touch cash", got)
	}
}

func TestReversalRestoresBalances(t *testing.T) {
	l := demo(t)
	deposit(t, l, "j1", "alice", 5_000)
	if err := l.Post(ledger.Journal{
		ID: "j2", Kind: "TRANSFER", Currency: "USD",
		Entries: []ledger.Entry{
			{AccountID: "alice", Direction: ledger.Debit, Amount: 5_000},
			{AccountID: "bob", Direction: ledger.Credit, Amount: 5_000},
		},
	}); err != nil {
		t.Fatalf("transfer: %v", err)
	}

	// Corrections are new journals with the opposite sides, never updates.
	if err := l.Post(ledger.Journal{
		ID: "j3", Kind: "REVERSAL", Currency: "USD",
		Entries: []ledger.Entry{
			{AccountID: "alice", Direction: ledger.Credit, Amount: 5_000},
			{AccountID: "bob", Direction: ledger.Debit, Amount: 5_000},
		},
	}); err != nil {
		t.Fatalf("reversal: %v", err)
	}
	if got := balance(t, l, "alice"); got != 5_000 {
		t.Errorf("alice = %d, want 5000 after reversal", got)
	}
	if got := balance(t, l, "bob"); got != 0 {
		t.Errorf("bob = %d, want 0 after reversal", got)
	}
	if l.EntryCount() != 6 {
		t.Errorf("entry count = %d, want 6; entries are append-only", l.EntryCount())
	}
}

func TestRejectedJournalsLeaveStateUnchanged(t *testing.T) {
	l := demo(t)
	deposit(t, l, "j1", "alice", 1_000)

	cases := []struct {
		name string
		jrn  ledger.Journal
		want error
	}{
		{"unbalanced", ledger.Journal{ID: "x1", Currency: "USD", Entries: []ledger.Entry{
			{AccountID: "cash", Direction: ledger.Debit, Amount: 100},
			{AccountID: "alice", Direction: ledger.Credit, Amount: 99},
		}}, ledger.ErrUnbalanced},
		{"overdraft", ledger.Journal{ID: "x2", Currency: "USD", Entries: []ledger.Entry{
			{AccountID: "alice", Direction: ledger.Debit, Amount: 1_001},
			{AccountID: "bob", Direction: ledger.Credit, Amount: 1_001},
		}}, ledger.ErrOverdraft},
		{"unknown account", ledger.Journal{ID: "x3", Currency: "USD", Entries: []ledger.Entry{
			{AccountID: "cash", Direction: ledger.Debit, Amount: 10},
			{AccountID: "carol", Direction: ledger.Credit, Amount: 10},
		}}, ledger.ErrUnknownAccount},
		{"currency mismatch", ledger.Journal{ID: "x4", Currency: "EUR", Entries: []ledger.Entry{
			{AccountID: "reserve", Direction: ledger.Debit, Amount: 10},
			{AccountID: "alice", Direction: ledger.Credit, Amount: 10},
		}}, ledger.ErrCurrencyMismatch},
		{"non-positive amount", ledger.Journal{ID: "x5", Currency: "USD", Entries: []ledger.Entry{
			{AccountID: "cash", Direction: ledger.Debit, Amount: 0},
			{AccountID: "alice", Direction: ledger.Credit, Amount: 0},
		}}, ledger.ErrNonPositiveAmount},
		{"empty journal", ledger.Journal{ID: "x6", Currency: "USD"}, ledger.ErrEmptyJournal},
		{"duplicate journal", ledger.Journal{ID: "j1", Currency: "USD", Entries: []ledger.Entry{
			{AccountID: "cash", Direction: ledger.Debit, Amount: 1},
			{AccountID: "alice", Direction: ledger.Credit, Amount: 1},
		}}, ledger.ErrDuplicateJournal},
	}

	beforeEntries := l.EntryCount()
	beforeBalances := l.Balances()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := l.Post(tc.jrn)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Post err = %v, want %v", err, tc.want)
			}
		})
	}

	if l.EntryCount() != beforeEntries {
		t.Fatalf("entry count changed from %d to %d on rejected posts", beforeEntries, l.EntryCount())
	}
	after := l.Balances()
	for id, want := range beforeBalances {
		if after[id] != want {
			t.Fatalf("balance of %s changed from %d to %d on rejected posts", id, want, after[id])
		}
	}
}

func TestFrozenAccountRejectsEntries(t *testing.T) {
	l := demo(t)
	deposit(t, l, "j1", "alice", 1_000)
	if err := l.OpenAccount(ledger.Account{ID: "frozen", Type: ledger.Liability, Currency: "USD", Frozen: true}); err != nil {
		t.Fatalf("OpenAccount: %v", err)
	}
	err := l.Post(ledger.Journal{ID: "j2", Currency: "USD", Entries: []ledger.Entry{
		{AccountID: "cash", Direction: ledger.Debit, Amount: 10},
		{AccountID: "frozen", Direction: ledger.Credit, Amount: 10},
	}})
	if !errors.Is(err, ledger.ErrAccountFrozen) {
		t.Fatalf("Post err = %v, want ErrAccountFrozen", err)
	}
}

func TestOpenAccountValidation(t *testing.T) {
	l := ledger.New()
	if err := l.OpenAccount(ledger.Account{Type: ledger.Asset, Currency: "USD"}); !errors.Is(err, ledger.ErrInvalidAccountID) {
		t.Errorf("missing id err = %v, want ErrInvalidAccountID", err)
	}
	if err := l.OpenAccount(ledger.Account{ID: "a", Type: "WAT", Currency: "USD"}); !errors.Is(err, ledger.ErrInvalidAccountType) {
		t.Errorf("bad type err = %v, want ErrInvalidAccountType", err)
	}
	if err := l.OpenAccount(ledger.Account{ID: "a", Type: ledger.Asset, Currency: "XYZ"}); !errors.Is(err, money.ErrUnknownCurrency) {
		t.Errorf("bad currency err = %v, want unknown currency", err)
	}
	if err := l.OpenAccount(ledger.Account{ID: "a", Type: ledger.Asset, Currency: "USD"}); err != nil {
		t.Fatalf("OpenAccount: %v", err)
	}
	if err := l.OpenAccount(ledger.Account{ID: "a", Type: ledger.Asset, Currency: "USD"}); !errors.Is(err, ledger.ErrDuplicateAccount) {
		t.Errorf("duplicate err = %v, want ErrDuplicateAccount", err)
	}
}

func TestTotalsPerCurrencyBalance(t *testing.T) {
	l := demo(t)
	deposit(t, l, "j1", "alice", 1_000)
	err := l.Post(ledger.Journal{ID: "j2", Kind: "FEE", Currency: "USD", Entries: []ledger.Entry{
		{AccountID: "alice", Direction: ledger.Debit, Amount: 25},
		{AccountID: "fees", Direction: ledger.Credit, Amount: 25},
	}})
	if err != nil {
		t.Fatalf("fee: %v", err)
	}
	for cur, t2 := range l.TotalsPerCurrency() {
		if t2[0] != t2[1] {
			t.Errorf("%s debits=%d credits=%d; must be equal", cur, t2[0], t2[1])
		}
	}
}
