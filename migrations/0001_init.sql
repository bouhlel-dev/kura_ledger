-- Kura schema: the append-only double-entry core plus the surrounding
-- resources (transfers, holds, FX, idempotency, outbox, webhooks, audit).
--
-- Invariants enforced by the database itself:
--   * every journal balances per currency (deferred constraint trigger)
--   * entries are immutable (BEFORE UPDATE/DELETE trigger)
--   * every amount is a positive integer count of minor units

BEGIN;

-- ---------------------------------------------------------------------------
-- Reference data
-- ---------------------------------------------------------------------------

CREATE TABLE currencies (
    code     text     PRIMARY KEY,
    exponent smallint NOT NULL CHECK (exponent BETWEEN 0 AND 4),
    symbol   text     NOT NULL
);

-- ---------------------------------------------------------------------------
-- Accounts: one currency each, one accounting type that fixes the normal side
-- ---------------------------------------------------------------------------

CREATE TABLE accounts (
    id             text        PRIMARY KEY,
    type           text        NOT NULL
                   CHECK (type IN ('ASSET', 'LIABILITY', 'EQUITY', 'REVENUE', 'EXPENSE')),
    currency       text        NOT NULL REFERENCES currencies (code),
    owner_id       text,
    allow_negative boolean     NOT NULL DEFAULT false,
    status         text        NOT NULL DEFAULT 'ACTIVE'
                   CHECK (status IN ('ACTIVE', 'FROZEN', 'CLOSED')),
    etag           bigint      NOT NULL DEFAULT 1,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX accounts_owner_idx ON accounts (owner_id) WHERE owner_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- Journals and entries
-- ---------------------------------------------------------------------------

CREATE TABLE journals (
    id                  text        PRIMARY KEY,
    kind                text        NOT NULL
                        CHECK (kind IN ('DEPOSIT', 'WITHDRAWAL', 'TRANSFER', 'HOLD_CAPTURE',
                                        'HOLD_RELEASE', 'REFUND', 'FEE', 'FX_GAIN_LOSS',
                                        'REVERSAL', 'ADJUSTMENT')),
    currency            text        NOT NULL REFERENCES currencies (code),
    reverses_journal_id text        REFERENCES journals (id),
    request_id          text        NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX journals_request_idx ON journals (request_id);

CREATE TABLE entries (
    seq          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    journal_id   text        NOT NULL REFERENCES journals (id),
    account_id   text        NOT NULL REFERENCES accounts (id),
    direction    text        NOT NULL CHECK (direction IN ('DEBIT', 'CREDIT')),
    amount_minor bigint      NOT NULL CHECK (amount_minor > 0),
    currency     text        NOT NULL REFERENCES currencies (code),
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Balances are derived by scanning an account's entries; this index is the
-- hot path for both live balances and snapshot catch-up.
CREATE INDEX entries_account_seq_idx ON entries (account_id, seq);
CREATE INDEX entries_journal_idx ON entries (journal_id);

-- Every journal must balance per currency: the debits and credits of each
-- currency present in a journal must be equal. Grouping by currency is what
-- makes a cross-currency (FX) journal correct, because it forbids netting a
-- USD debit against a EUR credit. The check is deferred to commit so multi-row
-- inserts stay simple, and it is a constraint trigger so it runs inside the
-- same transaction as the entries themselves.
CREATE OR REPLACE FUNCTION check_journal_balanced() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    r RECORD;
BEGIN
    FOR r IN
        SELECT currency,
               coalesce(sum(amount_minor) FILTER (WHERE direction = 'DEBIT'), 0)  AS debits,
               coalesce(sum(amount_minor) FILTER (WHERE direction = 'CREDIT'), 0) AS credits
          FROM entries
         WHERE journal_id = NEW.journal_id
         GROUP BY currency
    LOOP
        IF r.debits <> r.credits THEN
            RAISE EXCEPTION 'journal % does not balance in %: debits=% credits=%',
                NEW.journal_id, r.currency, r.debits, r.credits
                USING ERRCODE = 'check_violation';
        END IF;
    END LOOP;
    RETURN NULL;
END $$;

CREATE CONSTRAINT TRIGGER entries_journal_balanced
    AFTER INSERT ON entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_journal_balanced();

-- Entries are append-only: a correction is a new reversing journal.
CREATE OR REPLACE FUNCTION reject_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only; post a reversing journal instead', TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END $$;

CREATE TRIGGER entries_append_only
    BEFORE UPDATE OR DELETE ON entries
    FOR EACH ROW EXECUTE FUNCTION reject_mutation();

-- ---------------------------------------------------------------------------
-- Balance snapshots: a materialised cache of the entry log, never the truth
-- ---------------------------------------------------------------------------

CREATE TABLE balance_snapshots (
    account_id    text        NOT NULL REFERENCES accounts (id),
    upto_seq      bigint      NOT NULL,
    balance_minor bigint      NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, upto_seq)
);

-- ---------------------------------------------------------------------------
-- Transfers, holds, FX rates
-- ---------------------------------------------------------------------------

CREATE TABLE transfers (
    id                text        PRIMARY KEY,
    kind              text        NOT NULL
                      CHECK (kind IN ('INTERNAL', 'DEPOSIT', 'WITHDRAWAL', 'REFUND', 'FX')),
    status            text        NOT NULL
                      CHECK (status IN ('PENDING', 'COMPLETED', 'FAILED', 'REFUNDED')),
    source_id         text        REFERENCES accounts (id),
    destination_id    text        REFERENCES accounts (id),
    amount_minor      bigint      NOT NULL CHECK (amount_minor > 0),
    currency          text        NOT NULL REFERENCES currencies (code),
    dest_amount_minor bigint      CHECK (dest_amount_minor IS NULL OR dest_amount_minor > 0),
    dest_currency     text        REFERENCES currencies (code),
    fx_rate_num       bigint      CHECK (fx_rate_num IS NULL OR fx_rate_num > 0),
    fx_rate_den       bigint      CHECK (fx_rate_den IS NULL OR fx_rate_den > 0),
    journal_id        text        REFERENCES journals (id),
    refund_of         text        REFERENCES transfers (id),
    refunded_minor    bigint      NOT NULL DEFAULT 0 CHECK (refunded_minor >= 0),
    request_id        text        NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    CHECK (dest_amount_minor IS NULL OR dest_currency IS NOT NULL),
    CHECK (refund_of IS NULL OR kind = 'REFUND')
);

CREATE INDEX transfers_source_idx ON transfers (source_id, created_at DESC);
CREATE INDEX transfers_dest_idx ON transfers (destination_id, created_at DESC);
CREATE INDEX transfers_refund_of_idx ON transfers (refund_of) WHERE refund_of IS NOT NULL;

CREATE TABLE holds (
    id                  text        PRIMARY KEY,
    account_id          text        NOT NULL REFERENCES accounts (id),
    amount_minor        bigint      NOT NULL CHECK (amount_minor > 0),
    captured_minor      bigint      NOT NULL DEFAULT 0 CHECK (captured_minor >= 0),
    currency            text        NOT NULL REFERENCES currencies (code),
    status              text        NOT NULL
                        CHECK (status IN ('OPEN', 'CAPTURED', 'RELEASED', 'EXPIRED')),
    -- Deferred because a capture marks the hold CAPTURED (recording the journal
    -- it settled through) before inserting that journal, so both writes stay in
    -- one transaction and the reference is valid at commit.
    captured_journal_id text        REFERENCES journals (id) DEFERRABLE INITIALLY DEFERRED,
    etag                bigint      NOT NULL DEFAULT 1,
    expires_at          timestamptz,
    request_id          text        NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (captured_minor <= amount_minor)
);

CREATE INDEX holds_account_open_idx ON holds (account_id) WHERE status = 'OPEN';

-- Rates are exact rationals; floats never touch money.
CREATE TABLE fx_rates (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    base         text        NOT NULL REFERENCES currencies (code),
    quote        text        NOT NULL REFERENCES currencies (code),
    rate_num     bigint      NOT NULL CHECK (rate_num > 0),
    rate_den     bigint      NOT NULL CHECK (rate_den > 0),
    source       text        NOT NULL DEFAULT 'manual',
    effective_at timestamptz NOT NULL DEFAULT now(),
    CHECK (base <> quote)
);

CREATE INDEX fx_rates_pair_idx ON fx_rates (base, quote, effective_at DESC);

-- ---------------------------------------------------------------------------
-- Idempotency: required on every mutating call
-- ---------------------------------------------------------------------------

CREATE TABLE idempotency_keys (
    key           text        PRIMARY KEY,
    request_hash  bytea       NOT NULL,
    method        text        NOT NULL,
    path          text        NOT NULL,
    state         text        NOT NULL DEFAULT 'IN_PROGRESS'
                  CHECK (state IN ('IN_PROGRESS', 'COMPLETED', 'FAILED')),
    status_code   integer,
    response_body jsonb,
    resource_id   text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);

CREATE INDEX idempotency_expiry_idx ON idempotency_keys (expires_at);

-- ---------------------------------------------------------------------------
-- Transactional outbox: events are written in the same transaction as the
-- ledger change, then published by the worker exactly once.
-- ---------------------------------------------------------------------------

CREATE TABLE outbox_events (
    id             bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    aggregate_type text        NOT NULL,
    aggregate_id   text        NOT NULL,
    event_type     text        NOT NULL,
    payload        jsonb       NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    published_at   timestamptz,
    attempts       integer     NOT NULL DEFAULT 0
);

CREATE INDEX outbox_unpublished_idx ON outbox_events (id) WHERE published_at IS NULL;

-- ---------------------------------------------------------------------------
-- Webhooks, audit, API keys, long-running operations, reconciliation
-- ---------------------------------------------------------------------------

CREATE TABLE webhook_endpoints (
    id         text        PRIMARY KEY,
    url        text        NOT NULL,
    secret     text        NOT NULL,
    events     text[]      NOT NULL DEFAULT '{}',
    status     text        NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'DISABLED')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE webhook_deliveries (
    id              text        PRIMARY KEY,
    endpoint_id     text        NOT NULL REFERENCES webhook_endpoints (id),
    event_id        bigint      REFERENCES outbox_events (id),
    event_type      text        NOT NULL,
    payload         jsonb       NOT NULL,
    status          text        NOT NULL
                    CHECK (status IN ('PENDING', 'DELIVERED', 'RETRYING', 'DEAD')),
    attempts        integer     NOT NULL DEFAULT 0,
    response_code   integer,
    last_error      text,
    next_attempt_at timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    completed_at    timestamptz
);

CREATE INDEX webhook_due_idx ON webhook_deliveries (next_attempt_at)
    WHERE status IN ('PENDING', 'RETRYING');

CREATE TABLE api_keys (
    id                    text        PRIMARY KEY,
    key_hash              bytea       NOT NULL UNIQUE,
    name                  text        NOT NULL,
    scopes                text[]      NOT NULL DEFAULT '{}',
    rate_limit_per_minute integer     NOT NULL DEFAULT 600,
    status                text        NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'REVOKED')),
    created_at            timestamptz NOT NULL DEFAULT now(),
    last_used_at          timestamptz
);

CREATE TABLE audit_log (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor      text        NOT NULL,
    action     text        NOT NULL,
    resource   text        NOT NULL,
    request_id text        NOT NULL,
    before     jsonb,
    after      jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX audit_log_resource_idx ON audit_log (resource, created_at DESC);

CREATE TABLE operations (
    id         text        PRIMARY KEY,
    kind       text        NOT NULL,
    state      text        NOT NULL
               CHECK (state IN ('PENDING', 'RUNNING', 'DONE', 'FAILED', 'CANCELLED')),
    response   jsonb,
    error      jsonb,
    request_id text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE reconciliations (
    id             text        PRIMARY KEY,
    operation_id   text        REFERENCES operations (id),
    status         text        NOT NULL CHECK (status IN ('RUNNING', 'COMPLETED', 'FAILED')),
    total_debits   bigint      NOT NULL DEFAULT 0,
    total_credits  bigint      NOT NULL DEFAULT 0,
    snapshot_drift integer     NOT NULL DEFAULT 0,
    csv_mismatches integer     NOT NULL DEFAULT 0,
    details        jsonb,
    created_at     timestamptz NOT NULL DEFAULT now()
);

COMMIT;
