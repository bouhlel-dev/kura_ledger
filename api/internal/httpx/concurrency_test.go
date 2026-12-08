package httpx_test

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kura-project/kura/api/internal/aip"
	"github.com/kura-project/kura/api/internal/id"
	"github.com/kura-project/kura/api/internal/service"
	"github.com/kura-project/kura/api/internal/store"
)

// These tests exercise Kura's concurrency contract: read-committed isolation
// plus a deterministic lock order. PostJournal locks every account a journal
// touches with SELECT ... FOR UPDATE in ascending id order, so two transactions
// that share accounts always queue in the same order (no deadlocks) and the
// balance each reads cannot change before it commits (no lost updates, no
// overdrafts). The tests below fire thousands of concurrent transfers at a
// small set of hot accounts and assert the ledger survives intact.

// errClass buckets the outcome of one attempted transfer so the assertions can
// tell an expected failure (spending money the account does not have) from a
// real one (a deadlock or serialization conflict, which must never happen).
type errClass int

const (
	classOK errClass = iota
	classInsufficient
	classConflict
	classOther
)

func classify(err error) errClass {
	if err == nil {
		return classOK
	}
	var aerr *aip.Error
	if errors.As(err, &aerr) && aerr.Reason == "INSUFFICIENT_FUNDS" {
		return classInsufficient
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "40P01", // deadlock_detected
			"40001": // serialization_failure
			return classConflict
		}
	}
	return classOther
}

// createWallets opens n empty USD customer wallets and returns their ids.
func createWallets(t *testing.T, st *store.Store, n int) []string {
	t.Helper()
	ctx := context.Background()
	svc := service.New()
	wallets := make([]string, 0, n)
	for i := 0; i < n; i++ {
		acct, err := svc.CreateAccount(ctx, st, service.CreateAccountRequest{
			Type: "LIABILITY", Currency: "USD", RequestID: id.New("req"),
		})
		if err != nil {
			t.Fatalf("create wallet %d: %v", i, err)
		}
		wallets = append(wallets, acct.ID)
	}
	return wallets
}

// fundWallet credits a wallet from Kura's cash account in a transaction.
func fundWallet(t *testing.T, st *store.Store, accountID string, amountMinor int64) {
	t.Helper()
	ctx := context.Background()
	svc := service.New()
	if err := st.Run(ctx, func(tx *store.Tx) error {
		_, err := svc.Deposit(ctx, tx, service.SettlementRequest{
			AccountID: accountID, AmountMinor: amountMinor, Currency: "USD", RequestID: id.New("req"),
		})
		return err
	}); err != nil {
		t.Fatalf("fund wallet %s: %v", accountID, err)
	}
}

// assertLedgerBalanced checks the fundamental double-entry invariant straight
// from the append-only entry log: in every currency, debits equal credits. It
// is the independent, whole-database version of the per-journal trigger.
func assertLedgerBalanced(t *testing.T, st *store.Store) {
	t.Helper()
	rows, err := st.Pool().Query(context.Background(), `
		SELECT currency,
		       coalesce(sum(amount_minor) FILTER (WHERE direction = 'DEBIT'), 0)
		     - coalesce(sum(amount_minor) FILTER (WHERE direction = 'CREDIT'), 0)
		  FROM entries GROUP BY currency`)
	if err != nil {
		t.Fatalf("ledger totals: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var currency string
		var net int64
		if err := rows.Scan(&currency, &net); err != nil {
			t.Fatalf("scan ledger total: %v", err)
		}
		if net != 0 {
			t.Fatalf("ledger does not balance in %s: debits-credits = %d", currency, net)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("ledger totals: %v", err)
	}
}

// TestConcurrentTransfersConserveMoney fires many parallel transfers among a
// small set of hot accounts and asserts three things at once: no transfer is
// lost or applied twice (money is conserved), no account is overdrawn, and the
// deterministic lock order means the database never reports a deadlock or a
// serialization failure. Override the number of transfers with
// KURA_STRESS_TRANSFERS (default 10,000).
func TestConcurrentTransfersConserveMoney(t *testing.T) {
	_, st := newTestServer(t)
	ctx := context.Background()
	svc := service.New()

	const (
		hotAccounts = 32
		startFund   = 1_000_000
		workers     = 64
	)
	total := 10_000
	if v := os.Getenv("KURA_STRESS_TRANSFERS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			t.Fatalf("KURA_STRESS_TRANSFERS=%q is not a positive integer", v)
		}
		total = n
	}

	wallets := createWallets(t, st, hotAccounts)
	for _, w := range wallets {
		fundWallet(t, st, w, startFund)
	}

	var (
		applied      int64
		insufficient int64
		conflicts    int64
		otherErrs    int64
		firstOther   atomic.Value // string
	)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for w := 0; w < workers; w++ {
		lo, hi := w*total/workers, (w+1)*total/workers
		if lo == hi {
			continue
		}
		wg.Add(1)
		go func(seed, lo, hi int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(seed)))
			<-start
			for i := lo; i < hi; i++ {
				from := rng.Intn(len(wallets))
				to := rng.Intn(len(wallets) - 1)
				if to >= from {
					to++ // keep to != from
				}
				amount := int64(1 + rng.Intn(100))
				err := st.Run(ctx, func(tx *store.Tx) error {
					_, err := svc.Transfer(ctx, tx, service.TransferRequest{
						SourceID: wallets[from], DestinationID: wallets[to],
						AmountMinor: amount, Currency: "USD", RequestID: id.New("req"),
					})
					return err
				})
				switch classify(err) {
				case classOK:
					atomic.AddInt64(&applied, 1)
				case classInsufficient:
					atomic.AddInt64(&insufficient, 1)
				case classConflict:
					atomic.AddInt64(&conflicts, 1)
				default:
					atomic.AddInt64(&otherErrs, 1)
					firstOther.CompareAndSwap(nil, err.Error())
				}
			}
		}(w, lo, hi)
	}
	close(start)
	wg.Wait()

	if conflicts > 0 {
		t.Fatalf("got %d deadlock/serialization failures, want 0 (the lock order is not deterministic)", conflicts)
	}
	if otherErrs > 0 {
		t.Fatalf("got %d unexpected transfer errors, first: %v", otherErrs, firstOther.Load())
	}
	if got := applied + insufficient; got != int64(total) {
		t.Fatalf("accounted for %d outcomes, want %d", got, total)
	}

	// Money is conserved: the hot wallets only ever moved money between each
	// other, so their total must still equal what was deposited.
	balances, err := st.BalancesFor(ctx, wallets)
	if err != nil {
		t.Fatalf("balances: %v", err)
	}
	var sum int64
	for _, id := range wallets {
		if balances[id] < 0 {
			t.Fatalf("wallet %s went negative: %d", id, balances[id])
		}
		sum += balances[id]
	}
	if want := int64(hotAccounts) * startFund; sum != want {
		t.Fatalf("hot wallet total = %d, want %d (money was created or lost)", sum, want)
	}
	assertLedgerBalanced(t, st)

	t.Logf("%d transfers: %d applied, %d refused for insufficient funds, 0 conflicts",
		total, applied, insufficient)
}

// TestConcurrentDebitsCannotOverdraw is the deterministic companion: a wallet
// holding exactly 100 is hit by eight simultaneous 60-unit debits. At most one
// can succeed, so the account must never go negative and the rest must be
// refused for insufficient funds, never by a lost update.
func TestConcurrentDebitsCannotOverdraw(t *testing.T) {
	_, st := newTestServer(t)
	ctx := context.Background()
	svc := service.New()

	source := createWallets(t, st, 1)[0]
	fundWallet(t, st, source, 100)
	dests := createWallets(t, st, 8)

	const amount = 60
	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
		ok    int64
	)
	for _, dst := range dests {
		wg.Add(1)
		go func(dst string) {
			defer wg.Done()
			<-start
			err := st.Run(ctx, func(tx *store.Tx) error {
				_, err := svc.Transfer(ctx, tx, service.TransferRequest{
					SourceID: source, DestinationID: dst, AmountMinor: amount,
					Currency: "USD", RequestID: id.New("req"),
				})
				return err
			})
			if err == nil {
				atomic.AddInt64(&ok, 1)
				return
			}
			if classify(err) != classInsufficient {
				t.Errorf("transfer to %s: %v, want insufficient funds", dst, err)
			}
		}(dst)
	}
	close(start)
	wg.Wait()

	if ok != 1 {
		t.Fatalf("%d out of %d concurrent %d-unit debits succeeded from a 100-unit wallet, want exactly 1",
			ok, len(dests), amount)
	}

	ids := append([]string{source}, dests...)
	balances, err := st.BalancesFor(ctx, ids)
	if err != nil {
		t.Fatalf("balances: %v", err)
	}
	var sum int64
	for _, id := range ids {
		if balances[id] < 0 {
			t.Fatalf("account %s went negative: %d", id, balances[id])
		}
		sum += balances[id]
	}
	if balances[source] != 100-amount {
		t.Fatalf("source balance = %d, want %d", balances[source], 100-amount)
	}
	if sum != 100 {
		t.Fatalf("total = %d, want 100", sum)
	}
	assertLedgerBalanced(t, st)
}
