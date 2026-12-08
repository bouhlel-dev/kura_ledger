# Kura design notes

Kura is a double-entry payments ledger. The append-only entry log is the single
source of truth; balances, snapshots and everything else are derived from it.
This document records the decisions that make the ledger correct, and the tests
that hold those decisions in place.

## Concurrency and consistency

Kura runs at PostgreSQL's default **read-committed** isolation and buys
correctness with **deterministic row locks** instead of serializable
transactions. Serializable would work, but it converts ordinary contention into
`40001` serialization failures that every caller would have to retry; ordered
row locks make the same workloads proceed without retries and without
deadlocks, which is a better contract for a payments API.

### One write path, one lock order

Every movement of money goes through `PostJournal`. It takes locks for the
accounts a journal touches in a single statement:

```sql
SELECT ... FROM accounts WHERE id = ANY($1) ORDER BY id FOR UPDATE
```

Two rules follow from that one line:

1. **No lost updates / no overdrafts.** The overdraft check reads the account's
   available balance *after* the lock is held, so two transfers out of the same
   wallet cannot both pass the check against the same starting balance. The
   second transaction blocks until the first commits, then re-reads.
2. **No deadlocks.** Because the `ORDER BY id` is part of the locking statement,
   every transaction acquires the shared accounts in the same global order. Two
   transactions that touch the same pair of accounts queue behind each other
   rather than forming a cycle.

```mermaid
sequenceDiagram
    participant T1 as Transfer A→B
    participant PG as PostgreSQL
    participant T2 as Transfer B→A
    T1->>PG: BEGIN
    T2->>PG: BEGIN
    T1->>PG: lock accounts ORDER BY id  (A, then B)
    T2->>PG: lock accounts ORDER BY id  (wants A — blocks)
    Note over PG: tx2 waits on A, the same first lock every writer takes
    T1->>PG: check available, INSERT journal + entries, COMMIT
    T2->>PG: lock (A, B) granted, re-reads the new balance
    T2->>PG: check available, INSERT journal + entries, COMMIT
```

### The overdraft guard

The check is deliberately against the **available** balance — the derived ledger
balance minus money reserved by open holds — so a hold cannot be spent twice.

```mermaid
flowchart TD
    L[Lock touched accounts, id order] --> S[Read available balance per account]
    S --> D{ledger balance + signed delta < 0?}
    D -- "no" --> W[INSERT journal + entries]
    D -- "yes, and allow_negative is false" --> R[InsufficientFundsError]
    W --> C[COMMIT: deferred trigger re-checks per-currency balance]
```

Two independent layers enforce the double-entry invariant: `PostJournal` checks
balances in Go while holding the locks (giving a precise, localizable error), and
a **deferred constraint trigger** in PostgreSQL re-checks that every journal
balances *per currency* at commit time. The trigger is what makes a
cross-currency (FX) journal correct, since it forbids netting a USD debit against
a EUR credit.

### What the tests prove

- `TestConcurrentTransfersConserveMoney` fires 10,000 parallel transfers among a
  small set of hot accounts and asserts that the total money is unchanged, no
  account is negative, the whole ledger still balances per currency, and the
  database reported **zero** deadlocks or serialization failures.
  (`KURA_STRESS_TRANSFERS` overrides the count.)
- `TestConcurrentDebitsCannotOverdraw` hits a wallet holding exactly 100 with
  eight simultaneous 60-unit debits: exactly one may succeed, the rest are
  refused for insufficient funds, and the balance never goes negative.
- `TestIdempotentCreateUnderConcurrency` and `TestIdempotentTransferAppliedOnce`
  drive the same key concurrently and assert exactly one effect.
