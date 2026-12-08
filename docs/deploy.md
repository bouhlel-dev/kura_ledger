# Deploying and observing Kura

Kura ships as three containers on a private network: **PostgreSQL**, the **API**
(`kura-api`), the **worker** (`kura-worker`), plus a fourth **web** container
(nginx) that serves the dashboard and reverse-proxies the API on the same
origin. The API applies migrations and seeds the demo data on first boot, so a
fresh `docker compose up` is a working ledger.

An optional `observability` profile adds **Prometheus** and **Grafana**, with
the datasource and the Kura operations dashboard provisioned from this
repository.

```mermaid
flowchart LR
    B[Browser] -->|:8088| W[web / nginx]
    W -->|/v1, /healthz, /readyz| A[kura-api]
    A --> DB[(PostgreSQL)]
    K[kura-worker] --> DB
    P[Prometheus] -.scrape.-> A
    P -.scrape.-> K
    G[Grafana] -->|PromQL| P
```

The web server does **not** proxy `/metrics`; the scrape endpoints stay on the
internal network.

## Quick start

```sh
cp .env.example .env      # optional; every value has a default
docker compose up --build
```

Then open <http://localhost:8088>. The seeded demo key is already in the UI.

| Service | Host port (default) | What it is |
| --- | --- | --- |
| `web` | `8088` | Dashboard + same-origin API proxy |
| `api` | `8081` | REST API, `/healthz`, `/readyz`, `/metrics` |
| `postgres` | `5433` | Database (for `psql`/inspection) |
| `worker` | `9091` | Outbox, webhooks, reconciliation; `/metrics` |
| `prometheus` | `9095` | Optional, only with the `observability` profile |
| `grafana` | `9096` | Optional; provisioned Kura dashboard on Prometheus |

Stop the stack with `docker compose down`; add `-v` to remove the database,
metrics and Grafana volumes too.

### With metrics and dashboards

```sh
docker compose --profile observability up --build
```

Prometheus then scrapes both processes at <http://localhost:9095>. Grafana is at
<http://localhost:9096> and opens the provisioned **Kura — Operations**
dashboard. The datasource (`deploy/grafana/provisioning`) and the dashboard
(`deploy/grafana/dashboards/kura.json`) are mounted read-only, so changes belong
in Git. Anonymous viewers get the Viewer role; sign in as `admin` with
`KURA_GRAFANA_PASSWORD` (default `kura`) to edit.

## Configuration

All runtime configuration is environment variables. The binaries also accept
flags (`-addr`, `-dsn`, `-metrics-addr`, …) which take precedence for local
runs.

### API (`kura-api`)

| Variable | Default | Purpose |
| --- | --- | --- |
| `KURA_ADDR` | `:8080` | Listen address |
| `KURA_DATABASE_URL` | `postgres://kura:kura@localhost:5432/kura?sslmode=disable` | PostgreSQL DSN |
| `KURA_MIGRATE` | `true` | Apply pending migrations on boot |
| `KURA_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

### Worker (`kura-worker`)

| Variable | Default | Purpose |
| --- | --- | --- |
| `KURA_DATABASE_URL` | local DSN | PostgreSQL DSN |
| `KURA_MIGRATE` | `false` | Apply migrations on boot |
| `KURA_METRICS_ADDR` | `:9091` | Metrics/health listener; empty disables it |
| `KURA_WORKER_POLL_INTERVAL_MS` | `1000` | How often to poll for work |
| `KURA_WEBHOOK_MAX_ATTEMPTS` | `8` | Attempts before a delivery is dead-lettered |
| `KURA_WEBHOOK_TIMEOUT_SECONDS` | `10` | Per-request webhook timeout |
| `KURA_LOG_LEVEL` | `info` | Log verbosity |

### Grafana (Compose only)

| Variable | Default | Purpose |
| --- | --- | --- |
| `KURA_GRAFANA_PORT` | `9096` | Host port for the Grafana UI |
| `KURA_GRAFANA_USER` | `admin` | Admin login |
| `KURA_GRAFANA_PASSWORD` | `kura` | Admin password; change it outside local use |

Both processes log JSON to stdout, one line per event, with request ids,
delivery ids and operation ids where relevant. No bodies, headers or secrets are
logged.

## Health probes

| Endpoint | Process | Meaning |
| --- | --- | --- |
| `GET /healthz` | API, worker | Liveness; never touches the database |
| `GET /readyz` | API | Readiness; pings the database |
| `GET /metrics` | API, worker | Prometheus exposition |

The Compose API healthcheck uses `/readyz`, and both the worker and the web
container wait for it, which also guarantees migrations have run before the
worker starts.

## Metrics

Everything is exposed at `GET /metrics` in Prometheus text format. The Go
runtime, process and database-pool collectors are included automatically.

### HTTP (API)

| Metric | Type | Labels |
| --- | --- | --- |
| `kura_http_requests_total` | counter | `method`, `route`, `status` |
| `kura_http_request_duration_seconds` | histogram | `method`, `route` |
| `kura_http_in_flight_requests` | gauge | — |

`route` is the `ServeMux` pattern (for example `GET /v1/accounts/{account}`),
not the raw path, so cardinality stays bounded. The `/metrics` scrape itself is
not counted.

### Database

| Metric | Type | Labels |
| --- | --- | --- |
| `kura_db_pool_connections` | gauge | `state` = `total`, `idle`, `acquired`, `max` |

### Worker

| Metric | Type | Labels |
| --- | --- | --- |
| `kura_outbox_published_total` | counter | — |
| `kura_outbox_publish_errors_total` | counter | — |
| `kura_webhook_deliveries_total` | counter | `result` = `delivered`, `retrying`, `dead_lettered` |
| `kura_webhook_delivery_duration_seconds` | histogram | `result` |
| `kura_reconciliations_total` | counter | `result` = `completed`, `failed` |
| `kura_reconciliation_snapshot_drift` | gauge | — (most recent run) |
| `kura_reconciliation_settlement_mismatches` | gauge | — (most recent run) |

Useful starting queries:

```promql
# Request rate and 5xx ratio over 5 minutes.
sum(rate(kura_http_requests_total[5m])) by (route)
sum(rate(kura_http_requests_total{status=~"5.."}[5m])) / sum(rate(kura_http_requests_total[5m]))

# p95 latency by route.
histogram_quantile(0.95, sum(rate(kura_http_request_duration_seconds_bucket[5m])) by (le, route))

# Webhook health.
sum(rate(kura_webhook_deliveries_total{result="dead_lettered"}[5m]))
sum(rate(kura_webhook_deliveries_total{result="retrying"}[5m]))

# Reconciliation drift.
kura_reconciliation_snapshot_drift
```

## Production notes

- **Rotate the demo API key.** `migrations/seed.sql` inserts a well-known demo
  key for local use. Hash a real key, insert it into `api_keys`, and disable the
  demo one before exposing the API.
- **Terminate TLS in front of `web`.** The container speaks plain HTTP on port
  80; put it behind a load balancer or reverse proxy that owns certificates.
- **Run one API replica by default.** The API applies migrations on boot and the
  rate limiter is an in-memory token bucket per key, so a fleet needs a shared
  limiter (for example Redis) and a single migration runner. The worker is
  already safe to scale: the publisher, deliverer and reconciler claim work with
  `FOR UPDATE SKIP LOCKED`.
- **The metrics endpoints are unauthenticated.** Keep them on the internal
  network (the provided nginx config does not proxy them) or protect them at the
  network layer.
- **Change the Grafana admin password** before exposing the UI, or disable
  anonymous access by removing `GF_AUTH_ANONYMOUS_ENABLED`. The default
  credentials are for local evaluation only.
- **Back up the `kura-pgdata` volume.** The ledger is the source of truth; the
  remaining containers are stateless.
