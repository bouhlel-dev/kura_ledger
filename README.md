<div align="center">

# Kura

**A self-hosted, double-entry payments ledger for balances, transfers, holds, FX and reconciliation — with an operations dashboard and Prometheus metrics out of the box.**

![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-19-61DAFB?logo=react&logoColor=black)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?logo=postgresql&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white)
![Prometheus](https://img.shields.io/badge/Prometheus-metrics-E6522C?logo=prometheus&logoColor=white)

</div>

https://github.com/user-attachments/assets/10a6cc52-f93b-441c-90ba-c622f213d009

<p align="center">
  <strong>▶ 100-second walkthrough</strong> &nbsp;·&nbsp; 1440×900 &nbsp;·&nbsp; H.264 &nbsp;·&nbsp; no audio
  <br>
  <a href="https://cdn.jsdelivr.net/gh/bouhlel-dev/kura_ledger@main/docs/walkthrough.mp4">Stream in a new tab</a>
  &nbsp;·&nbsp;
  <a href="https://github.com/bouhlel-dev/kura_ledger/raw/main/docs/walkthrough.mp4">Download the MP4</a>
</p>

---

## What Kura is

Kura is a complete ledger you can run locally with one command. Every movement of money is a balanced journal in an append-only entry log; balances, holds, reconciliation reports and webhooks are all derived from that log. It is built for people who want to see how a payments ledger actually works — and for teams that need a small, auditable ledger they can extend.

- **Double-entry by construction.** Every transfer, deposit, withdrawal, hold capture and FX conversion posts one journal whose debits equal its credits, per currency.
- **Multi-currency with exact arithmetic.** Amounts are integer minor units, currencies carry their real exponents (JPY has 0, TND has 3), and FX rates are stored as exact rationals rather than floats.
- **Holds that reserve without moving money.** The API reports both ledger balance and available balance, so reserved funds cannot be spent twice.
- **Safe retries.** Every mutation requires an `Idempotency-Key`; replaying a request returns the original response instead of moving money again.
- **Cursor pagination everywhere.** Long lists use `page_size` / `page_token` (max 100), with field filters and stable ordering.
- **Events, not polling.** A transactional outbox feeds HMAC-signed webhooks with exponential backoff, dead-lettering and manual redelivery.
- **Reconciliation built in.** Compare the entry log, account snapshots and a settlement statement, then inspect drift by currency and account.
- **Observability included.** The API and worker expose Prometheus metrics; Compose can start Prometheus and a provisioned Grafana dashboard.
- **A real dashboard.** React 19 + Material Design 3, light and dark themes, English/French/Japanese, paginated tables and accessible controls.
- **Self-hosted.** PostgreSQL, two Go binaries and an nginx front end — all orchestrated by Docker Compose.

## Architecture

```mermaid
flowchart LR
    B[Browser<br/>React dashboard] -->|:8088| W[web / nginx]
    W -->|/v1 · /healthz · /readyz| A[kura-api]
    A -->|journals · idempotency · reads| DB[(PostgreSQL)]
    K[kura-worker] -->|outbox · webhooks · reconciliation| DB
    K -->|signed HTTP events| H[Your webhook endpoints]
    P[Prometheus] -.scrape /metrics.-> A
    P -.scrape /metrics.-> K
    G[Grafana] -->|PromQL| P
```

The browser talks to the dashboard on `:8088`; nginx serves the static bundle and reverse-proxies the API on the same origin, so there is no CORS in production. `/metrics` is deliberately **not** proxied — scrapes stay on the internal network. The worker claims outbox events, webhook deliveries and reconciliation jobs with `FOR UPDATE SKIP LOCKED`, so it is safe to scale independently of the API.

## Quick start

```sh
git clone https://github.com/bouhlel-dev/kura_ledger.git
cd kura_ledger
docker compose up --build
```

Open **<http://localhost:8088>**. The demo API key is pre-filled in the UI, and the first boot applies migrations and seeds a chart of accounts, currencies and demo wallets.

Optional configuration:

```sh
cp .env.example .env
# edit host ports or credentials, then:
docker compose up --build
```

| Service | Default host URL | Purpose |
| --- | --- | --- |
| Web dashboard | <http://localhost:8088> | Dashboard + same-origin API proxy |
| API | <http://localhost:8081> | REST API, `/healthz`, `/readyz`, `/metrics` |
| PostgreSQL | `localhost:5433` | Database (inspect with `psql`) |
| Worker metrics | <http://localhost:9091/metrics> | Outbox, webhook and reconciliation metrics |

Stop the stack with `docker compose down`; add `-v` to also delete the database volume.

### With Prometheus and Grafana

```sh
docker compose --profile observability up --build
```

- Prometheus: <http://localhost:9095>
- Grafana: <http://localhost:9096> — the **Kura — Operations** dashboard is provisioned automatically. Anonymous viewers get read access; sign in as `admin` / `kura` (or `KURA_GRAFANA_PASSWORD`) to edit.

## Using the API

The seeded demo key is:

```sh
export KURA_API=http://localhost:8081
export KURA_KEY=kura_dev_key_2f8a1c9e4b7d6a3f
```

> The demo key is **for local evaluation only**. It has `read`, `write` and `admin` scopes and is stored in `migrations/seed.sql`. Rotate or disable it before exposing the API.

### List accounts

```sh
curl -s "$KURA_API/v1/accounts?page_size=5" \
  -H "Authorization: Bearer $KURA_KEY"
```

Lists are cursor-paginated. Pass the returned `nextPageToken` as `page_token` to continue; `page_size` is capped at 100.

### Deposit and transfer

Every mutation needs an `Idempotency-Key`. A retry with the same key and body replays the original response; the same key with a different body is rejected.

```sh
curl -s -X POST "$KURA_API/v1/accounts/acct-alice-usd:deposit" \
  -H "Authorization: Bearer $KURA_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-deposit-001" \
  -d '{"amount":{"currencyCode":"USD","minorUnits":25000}}'
```

```sh
curl -s -X POST "$KURA_API/v1/transfers" \
  -H "Authorization: Bearer $KURA_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-transfer-001" \
  -d '{
    "transferId": "tr_demo_001",
    "sourceId": "acct-alice-usd",
    "destinationId": "acct-bob-usd",
    "amount": {"currencyCode": "USD", "minorUnits": 1250}
  }'
```

A successful transfer returns the transaction and the journal it posted:

```json
{
  "name": "transfers/tr_demo_001",
  "transferId": "tr_demo_001",
  "kind": "INTERNAL",
  "status": "COMPLETED",
  "sourceId": "acct-alice-usd",
  "destinationId": "acct-bob-usd",
  "amount": { "currencyCode": "USD", "minorUnits": 1250 },
  "journalId": "jrnl_01J...",
  "refundedAmount": { "currencyCode": "USD", "minorUnits": 0 },
  "requestId": "...",
  "createTime": "2026-12-08T20:00:00Z"
}
```

### Convert currencies

Same request shape, different endpoint and destination account:

```sh
curl -s -X POST "$KURA_API/v1/transfers:convert" \
  -H "Authorization: Bearer $KURA_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-fx-001" \
  -d '{
    "transferId": "tr_demo_fx_001",
    "sourceId": "acct-alice-usd",
    "destinationId": "acct-bob-jpy",
    "amount": {"currencyCode": "USD", "minorUnits": 10000}
  }'
```

The response includes `destinationAmount` and the exact rate used. Each leg balances in its own currency; FX position, gain/loss and rounding accounts absorb the margin and sub-minor-unit remainder explicitly.

### Reserve funds with a hold

```sh
curl -s -X POST "$KURA_API/v1/holds" \
  -H "Authorization: Bearer $KURA_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-hold-001" \
  -d '{
    "holdId": "hold_demo_001",
    "accountId": "acct-alice-usd",
    "amount": {"currencyCode": "USD", "minorUnits": 5000},
    "expireTime": "2026-12-31T23:59:59Z"
  }'
```

Then capture it (fully or partially) or release it:

```sh
curl -s -X POST "$KURA_API/v1/holds/hold_demo_001:capture" \
  -H "Authorization: Bearer $KURA_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-hold-capture-001" \
  -d '{"amount":{"currencyCode":"USD","minorUnits":2000}}'
```

```sh
curl -s -X POST "$KURA_API/v1/holds/hold_demo_001:release" \
  -H "Authorization: Bearer $KURA_KEY" \
  -H "Idempotency-Key: demo-hold-release-001"
```

### Check a balance

```sh
curl -s "$KURA_API/v1/accounts/acct-alice-usd/balance" \
  -H "Authorization: Bearer $KURA_KEY"
```

The response separates `minorUnits` (ledger balance), `holdsMinorUnits` and `availableMinorUnits` (what can be spent right now).

### Register a webhook

```sh
curl -s -X POST "$KURA_API/v1/webhookEndpoints" \
  -H "Authorization: Bearer $KURA_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-webhook-001" \
  -d '{
    "url": "http://host.docker.internal:9099/hooks",
    "events": ["transfer.completed", "hold.created", "hold.captured"]
  }'
```

The signing secret is returned **once** on creation. Deliveries carry `X-Kura-Signature`, `X-Kura-Event-Type`, `X-Kura-Event-Id` and `X-Kura-Delivery-Id`; retries use jittered exponential backoff and dead-lettered deliveries can be replayed with `POST /v1/webhookDeliveries/{id}:redeliver`.

## API reference

All `/v1` routes require `Authorization: Bearer <api-key>`. Mutations additionally require `Idempotency-Key`.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/v1/accounts` | List accounts (`page_size`, `page_token`, `filter`) |
| `POST` | `/v1/accounts` | Create an account |
| `GET` | `/v1/accounts/{account}` | Get an account |
| `GET` | `/v1/accounts/{account}/balance` | Ledger, hold and available balance |
| `POST` | `/v1/accounts/{account}:deposit` | Deposit from Kura cash |
| `POST` | `/v1/accounts/{account}:withdraw` | Withdraw to Kura cash |
| `POST` | `/v1/accounts/{account}:freeze` | Freeze an account (ETag-conditional) |
| `POST` | `/v1/accounts/{account}:unfreeze` | Reactivate an account |
| `POST` | `/v1/accounts/{account}:close` | Close an account |
| `GET` | `/v1/transfers` | List transfers |
| `POST` | `/v1/transfers` | Same-currency transfer |
| `POST` | `/v1/transfers:convert` | Cross-currency conversion |
| `GET` | `/v1/transfers/{transfer}` | Get a transfer |
| `POST` | `/v1/transfers/{transfer}:refund` | Refund all or part of a transfer |
| `GET` | `/v1/holds` | List holds |
| `POST` | `/v1/holds` | Create a hold |
| `GET` | `/v1/holds/{hold}` | Get a hold |
| `POST` | `/v1/holds/{hold}:capture` | Capture (optionally partially) |
| `POST` | `/v1/holds/{hold}:release` | Release without moving money |
| `GET` | `/v1/journals/{journal}` | Get a journal and its entries |
| `GET` | `/v1/webhookEndpoints` | List endpoints |
| `POST` | `/v1/webhookEndpoints` | Create an endpoint (secret returned once) |
| `GET` | `/v1/webhookEndpoints/{id}` | Get an endpoint |
| `POST` | `/v1/webhookEndpoints/{id}:enable` | Enable delivery |
| `POST` | `/v1/webhookEndpoints/{id}:disable` | Disable delivery |
| `GET` | `/v1/webhookDeliveries` | List deliveries (newest first) |
| `GET` | `/v1/webhookDeliveries/{id}` | Get a delivery and its attempts |
| `POST` | `/v1/webhookDeliveries/{id}:redeliver` | Replay a dead-lettered delivery |
| `GET` | `/v1/operations` | List long-running operations |
| `GET` | `/v1/operations/{id}` | Poll an operation |
| `GET` | `/v1/reconciliations` | List reconciliation reports |
| `POST` | `/v1/reconciliations` | Start a reconciliation (returns an operation) |
| `GET` | `/v1/reconciliations/{id}` | Get a report |
| `GET` | `/healthz` | Liveness (no database access) |
| `GET` | `/readyz` | Readiness (pings PostgreSQL) |
| `GET` | `/metrics` | Prometheus exposition (internal) |

## How the ledger stays correct

Kura runs PostgreSQL at read-committed isolation and uses deterministic row locks instead of serializable transactions:

```sql
SELECT ... FROM accounts WHERE id = ANY($1) ORDER BY id FOR UPDATE
```

Because every writer locks the accounts it touches in the same global order, two transfers cannot deadlock; because the overdraft check reads the **available** balance after the lock is held, concurrent debits cannot both pass against the same starting balance. A deferred PostgreSQL constraint trigger re-checks that each journal balances **per currency** at commit time — which is what makes FX journals correct, since a USD debit may not be netted against a EUR credit.

Holds subtract from available balance without touching the entry log. Capturing a hold posts the real journal; releasing it posts nothing. Reconciliation compares three independent views — the entry log, account snapshots and an optional settlement CSV — and reports snapshot drift and settlement mismatches by currency and account.

The design and its concurrency tests are documented in [docs/design.md](docs/design.md), including a 10,000-transfer stress test that asserts money is conserved with zero deadlocks.

## Observability

The API and worker expose Prometheus metrics on `/metrics`; the Compose `observability` profile provisions Prometheus and Grafana from `deploy/`.

| Metric | Type | What it shows |
| --- | --- | --- |
| `kura_http_requests_total` | counter | Requests by method, route and status |
| `kura_http_request_duration_seconds` | histogram | Latency by method and route |
| `kura_http_in_flight_requests` | gauge | Concurrent requests |
| `kura_db_pool_connections` | gauge | Pool size by state |
| `kura_outbox_published_total` | counter | Outbox events published |
| `kura_outbox_publish_errors_total` | counter | Outbox publish failures |
| `kura_webhook_deliveries_total` | counter | Delivered, retrying and dead-lettered |
| `kura_webhook_delivery_duration_seconds` | histogram | Delivery latency |
| `kura_reconciliations_total` | counter | Completed and failed runs |
| `kura_reconciliation_snapshot_drift` | gauge | Drift from the most recent run |
| `kura_reconciliation_settlement_mismatches` | gauge | Settlement mismatches from the most recent run |

Useful starting queries:

```promql
# Request rate by route.
sum(rate(kura_http_requests_total[5m])) by (route)

# 5xx ratio.
sum(rate(kura_http_requests_total{status=~"5.."}[5m]))
  / sum(rate(kura_http_requests_total[5m]))

# p95 latency by route.
histogram_quantile(0.95,
  sum(rate(kura_http_request_duration_seconds_bucket[5m])) by (le, route))

# Webhook health.
sum(rate(kura_webhook_deliveries_total{result="dead_lettered"}[5m]))
```

Deployment details, configuration variables, probes and production notes live in [docs/deploy.md](docs/deploy.md).

## Screenshots

All screenshots are captured from the running stack in this repository.

### Dashboard

![Overview — balances by currency and recent activity](screenshots/01-home.png)

| Dark theme | Collapsed sidebar |
| --- | --- |
| <img src="screenshots/13-home-dark.png" alt="Overview in dark theme" width="100%"> | <img src="screenshots/14-home-collapsed.png" alt="Overview with the sidebar collapsed" width="100%"> |

### Accounts

![Accounts — every ledger account, paginated](screenshots/02-accounts.png)

![Account detail — available balance, open holds and the entry log](screenshots/03-account-detail.png)

### Transfers

![Transfers — movements and FX conversions](screenshots/04-transfers.png)

| New transfer | Transfer detail |
| --- | --- |
| <img src="screenshots/05-transfer-new.png" alt="New transfer form" width="100%"> | <img src="screenshots/06-transfer-detail.png" alt="Transfer detail with its balanced journal" width="100%"> |

### Holds and reconciliation

![Holds — reserve funds, then capture or release](screenshots/07-holds.png)

![Reconciliation — entry log, snapshots and settlement](screenshots/08-reconciliation.png)

### Webhooks

| Endpoints | Delivery log |
| --- | --- |
| <img src="screenshots/09-webhooks.png" alt="Webhook endpoints — URL, event subscriptions and status" width="100%"> | <img src="screenshots/12-webhooks-deliveries.png" alt="Webhook delivery log — attempts, response and next retry" width="100%"> |

### Settings, theme and error states

| Settings | Not found |
| --- | --- |
| <img src="screenshots/10-settings.png" alt="Settings — API key, appearance and language" width="100%"> | <img src="screenshots/11-not-found.png" alt="Not found page" width="100%"> |

### Observability

![Grafana — Kura operations dashboard with live traffic, latency and webhook health](screenshots/15-grafana-dashboard.png)

![Prometheus — API and worker scrape targets both UP](screenshots/16-prometheus-targets.png)

## Project layout

```text
.
├── api/
│   ├── cmd/
│   │   ├── kura-api/          # REST API entrypoint
│   │   └── kura-worker/       # outbox, webhooks and reconciliation worker
│   └── internal/
│       ├── aip/               # pagination, filtering, errors, custom methods
│       ├── httpx/             # handlers, middleware and idempotency
│       ├── ledger/            # journal posting and double-entry invariants
│       ├── money/             # minor units and exact FX arithmetic
│       ├── obs/               # Prometheus metrics
│       ├── outbox/            # transactional outbox publisher
│       ├── reconcile/         # log vs snapshots vs settlement
│       ├── service/           # use cases
│       ├── store/             # PostgreSQL persistence
│       └── webhook/           # HMAC signing, retries and delivery
├── deploy/
│   ├── nginx.conf             # static bundle + same-origin API proxy
│   ├── prometheus.yml
│   └── grafana/               # provisioned datasource and dashboard
├── migrations/                # schema and demo seed data
├── web/                       # React 19 + Material Design 3 dashboard
├── packages/ui-theme/         # shared Material 3 theme tokens
├── screenshots/               # images used in this README
├── docs/
│   ├── design.md              # locking, invariants and concurrency tests
│   ├── deploy.md              # deployment, configuration and metrics
│   └── walkthrough.mp4        # 100-second product walkthrough
├── docker-compose.yml
├── Dockerfile                 # API + worker image
└── web/Dockerfile             # dashboard image (nginx)
```

## Development

Prerequisites: Go 1.27, Node.js 22, Docker (for PostgreSQL), and optionally FFmpeg for re-recording the walkthrough.

```sh
# Database only
docker compose up postgres

# API (applies migrations and seeds on first boot)
go run ./api/cmd/kura-api

# Worker
go run ./api/cmd/kura-worker

# Dashboard — Vite proxies /v1 to localhost:8080
npm ci
npm run dev
```

Build and type-check the dashboard:

```sh
npm run typecheck
npm run build
```

Run the Go tests. Unit and property tests run anywhere; the integration and concurrency suites use a real database:

```sh
go test ./...

KURA_TEST_DATABASE_URL=postgres://kura:kura@localhost:5433/kura?sslmode=disable \
  go test ./...
```

The stress test runs 10,000 parallel transfers by default; set `KURA_STRESS_TRANSFERS` to change the count for a quicker local run.

## Documentation

- [Design notes](docs/design.md) — locking order, overdraft guard, idempotency, reconciliation and the tests that hold them in place.
- [Deploying and observing Kura](docs/deploy.md) — configuration, ports, health probes, metrics and production guidance.
- [Walkthrough video](docs/walkthrough.mp4) — a 100-second tour of the dashboard, Grafana and Prometheus.

## Security notes

Kura is a demo-grade self-hosted ledger, not a certified financial system. Before exposing it beyond localhost:

- Rotate the seeded demo API key and disable `key_demo`.
- Terminate TLS in front of the `web` container.
- Keep `/metrics` on the internal network or protect it at the network layer.
- Change the Grafana admin password, or disable anonymous access.
- Run a single API replica (it applies migrations on boot and uses an in-memory rate limiter per key) and back up the `kura-pgdata` volume.
