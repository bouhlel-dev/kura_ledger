package ledger_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/kura-project/kura/api/internal/ledger"
	"pgregory.net/rapid"
)

var accountIDs = []string{"cash", "fees", "w1", "w2", "w3"}

var accountTypes = map[string]ledger.AccountType{
	"cash": ledger.Asset,
	"fees": ledger.Revenue,
	"w1":   ledger.Liability,
	"w2":   ledger.Liability,
	"w3":   ledger.Liability,
}

// newTestLedger opens the account set; when allowNegative is false the three
// customer wallets enforce the no-overdraft rule while the bank's own accounts
// stay unconstrained.
func newTestLedger(allowNegative bool) *ledger.Ledger {
	l := ledger.New()
	for _, id := range accountIDs {
		al := allowNegative || id == "cash" || id == "fees"
		_ = l.OpenAccount(ledger.Account{
			ID: id, Type: accountTypes[id], Currency: "USD", AllowNegative: al,
		})
	}
	return l
}

// genJournal draws a journal that is balanced by construction: each leg debits
// one account and credits another for the same amount.
func genJournal(t *rapid.T, id string) ledger.Journal {
	legs := rapid.IntRange(1, 4).Draw(t, "legs")
	entries := make([]ledger.Entry, 0, legs*2)
	for i := 0; i < legs; i++ {
		from := rapid.SampledFrom(accountIDs).Draw(t, "from")
		to := rapid.SampledFrom(accountIDs).Draw(t, "to")
		amount := rapid.Int64Range(1, 1_000_000).Draw(t, "amount")
		entries = append(entries,
			ledger.Entry{AccountID: from, Direction: ledger.Debit, Amount: amount},
			ledger.Entry{AccountID: to, Direction: ledger.Credit, Amount: amount})
	}
	return ledger.Journal{ID: id, Kind: "PROPERTY", Currency: "USD", Entries: entries}
}

func reverse(j ledger.Journal) ledger.Journal {
	out := ledger.Journal{ID: j.ID + ":reversal", Kind: "REVERSAL", Currency: j.Currency}
	for _, e := range j.Entries {
		e.Direction = e.Direction.Opposite()
		out.Entries = append(out.Entries, e)
	}
	return out
}

// requireInvariants is the ledger's core contract: every currency balances
// (debits == credits) and derived balances are reproducible by replaying the
// append-only entry log.
func requireInvariants(t *rapid.T, l *ledger.Ledger) {
	totals := l.TotalsPerCurrency()
	for cur, tt := range totals {
		if tt[0] != tt[1] {
			t.Fatalf("%s debits=%d credits=%d, want equal", cur, tt[0], tt[1])
		}
	}
	replayed, err := l.Replay()
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	live := l.Balances()
	for _, id := range accountIDs {
		if replayed[id] != live[id] {
			t.Fatalf("account %s: replayed %d != live %d", id, replayed[id], live[id])
		}
	}
}

// TestPropertyBalancedJournalsAlwaysPost asserts that when nothing blocks the
// journal, posting never fails and never breaks conservation or replayability.
func TestPropertyBalancedJournalsAlwaysPost(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		l := newTestLedger(true)
		n := rapid.IntRange(1, 20).Draw(t, "journals")
		for i := 0; i < n; i++ {
			j := genJournal(t, fmt.Sprintf("j%d", i))
			before := l.EntryCount()
			if err := l.Post(j); err != nil {
				t.Fatalf("balanced journal rejected: %v", err)
			}
			if got := l.EntryCount() - before; got != len(j.Entries) {
				t.Fatalf("committed %d entries, want %d", got, len(j.Entries))
			}
			requireInvariants(t, l)
		}
	})
}

// TestPropertyNoOverdraftAndAtomicFailure asserts that over thousands of random
// journals every rejection is an overdraft that leaves the ledger untouched,
// protected balances never go negative, and conservation always holds.
func TestPropertyNoOverdraftAndAtomicFailure(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		l := newTestLedger(false)
		rejections := 0
		n := rapid.IntRange(1, 30).Draw(t, "journals")
		for i := 0; i < n; i++ {
			j := genJournal(t, fmt.Sprintf("j%d", i))
			beforeCount := l.EntryCount()
			beforeBalances := l.Balances()

			err := l.Post(j)
			switch {
			case err == nil:
				for _, id := range []string{"w1", "w2", "w3"} {
					v, _ := l.Balance(id)
					if v < 0 {
						t.Fatalf("protected wallet %s went negative: %d", id, v)
					}
				}
				requireInvariants(t, l)
			case errors.Is(err, ledger.ErrOverdraft):
				rejections++
				if l.EntryCount() != beforeCount {
					t.Fatalf("entry log changed on a rejected journal")
				}
				after := l.Balances()
				for id, v := range beforeBalances {
					if after[id] != v {
						t.Fatalf("balance of %s changed from %d to %d on a rejected journal", id, v, after[id])
					}
				}
			default:
				t.Fatalf("unexpected error from a balanced journal: %v", err)
			}
		}
		_ = rejections
	})
}

// TestPropertyUnbalancedJournalsAlwaysRejected asserts that breaking the
// balance of a single entry is always detected and never partially applied.
func TestPropertyUnbalancedJournalsAlwaysRejected(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		l := newTestLedger(true)
		for i := 0; i < 5; i++ {
			if err := l.Post(genJournal(t, fmt.Sprintf("seed%d", i))); err != nil {
				t.Fatalf("seed journal: %v", err)
			}
		}

		j := genJournal(t, "unbalanced")
		idx := rapid.IntRange(0, len(j.Entries)-1).Draw(t, "index")
		j.Entries[idx].Amount++

		beforeCount := l.EntryCount()
		beforeBalances := l.Balances()

		err := l.Post(j)
		if !errors.Is(err, ledger.ErrUnbalanced) {
			t.Fatalf("Post err = %v, want ErrUnbalanced", err)
		}
		if l.EntryCount() != beforeCount {
			t.Fatalf("entry log changed on an unbalanced journal")
		}
		after := l.Balances()
		for id, v := range beforeBalances {
			if after[id] != v {
				t.Fatalf("balance of %s changed from %d to %d on an unbalanced journal", id, v, after[id])
			}
		}
		requireInvariants(t, l)
	})
}

// TestPropertyReversalRestoresBalances asserts that corrections made by posting
// a reversing journal return every account exactly to its previous balance.
func TestPropertyReversalRestoresBalances(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		l := newTestLedger(true)
		j := genJournal(t, "forward")
		if err := l.Post(j); err != nil {
			t.Fatalf("forward journal: %v", err)
		}
		if err := l.Post(reverse(j)); err != nil {
			t.Fatalf("reversal journal: %v", err)
		}
		for _, id := range accountIDs {
			if v, _ := l.Balance(id); v != 0 {
				t.Fatalf("account %s = %d after reversal, want 0", id, v)
			}
		}
		requireInvariants(t, l)
	})
}

// TestPropertyReplayReproducesBalances asserts that deriving balances from the
// entry log alone always matches the incrementally maintained balances, for
// arbitrary interleavings of accepted and rejected journals.
func TestPropertyReplayReproducesBalances(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		l := newTestLedger(false)
		n := rapid.IntRange(1, 40).Draw(t, "journals")
		for i := 0; i < n; i++ {
			_ = l.Post(genJournal(t, fmt.Sprintf("j%d", i)))
		}
		replayed, err := l.Replay()
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		live := l.Balances()
		if len(replayed) != len(live) {
			t.Fatalf("replay touched %d accounts, live has %d", len(replayed), len(live))
		}
		for id, v := range live {
			if replayed[id] != v {
				t.Fatalf("account %s: replayed %d != live %d", id, replayed[id], v)
			}
		}
	})
}
