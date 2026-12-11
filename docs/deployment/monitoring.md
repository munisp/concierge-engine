# Concierge-Engine Monitoring & Alerting Runbook

> **Scope:** What to watch across the CE stack (core-api Go, Rust adapters, Python AI workers, Postgres, Kafka, Temporal, TigerBeetle).  
> **Start small:** A single-node deployment can begin with Uptime Kuma or a simple cron health checker; Prometheus/Grafana is the growth path.

---

## 1. Health endpoints (verified from compose + code)

| Service | Endpoint | Method | Expected | Notes |
|---------|----------|--------|----------|-------|
| **core-api** | `GET /healthz` | GET | `200 {"status":"ok"}` | Exempt from rate limiting (Phase 50) |
| **Keycloak** | `GET /health/ready` | GET | `200 OK` | Quarkus smallrye-health |
| **Postgres** | `pg_isready -U concierge` | CMD | `0` exit | Docker healthcheck already present |
| **Kafka** | `kafka-broker-api-versions.sh` | CMD | `0` exit | No HTTP health endpoint in dev compose |
| **Temporal** | `tctl cluster health` | CMD | `0` exit | Temporal frontend health |
| **TigerBeetle** | TCP connect `:3000` | TCP | Open | No HTTP surface |
| **OpenSearch** | `GET /_cluster/health` | GET | `200` | Built-in cluster health |
| **Redis** | `redis-cli ping` | CMD | `PONG` | No HTTP health endpoint |
| **email-adapter** | `GET /v1/sandbox/outbox` | GET | `200` | Dev-only introspection endpoint |
| **voice-adapter** | Process uptime | — | Running | No dedicated health endpoint |
| **whatsapp-adapter** | Process uptime | — | Running | No dedicated health endpoint |

**Honest gaps:**
- Rust adapters (`blob-adapter`, `ledger-adapter`, `mojaloop-adapter`, `policy-engine`, `ingestion-parser`) expose gRPC or HTTP surfaces but no standardized `/healthz` — monitor by process/container state or proxy a trivial request.
- AI workers (concierge-agent, email-adapter, voice-adapter, whatsapp-adapter) are monitored via container health, not HTTP probes.

---

## 2. Alert rules

### 2.1 Critical — page immediately

| Alert | Source / metric | Threshold | Action |
|-------|-----------------|-----------|--------|
| **core-api down** | `GET /healthz` non-200 | 2 consecutive failures | Check container logs; verify Postgres connectivity |
| **Booking sync failures** | LiveryOS webhook → CE `/webhooks/liveryos` returns 4xx/5xx | > 5% error rate over 5 min | Check `partnerbridge` logs; verify HMAC secret; inspect for `ErrProjectionConflict` |
| **ErrProjectionConflict** | `partnerbridge` log contains `ErrProjectionConflict` | Any occurrence | Human reconciliation required — the event stream contradicts recorded state |
| **Outbox dead-letter depth** | `SELECT COUNT(*) FROM outbox WHERE published_at IS NULL AND attempts >= max_attempts` | > 0 for > 15 min | Inspect `outbox_unpublished` endpoint; check subscriber health |
| **Webhook 4xx/5xx rate** | `webhooks` delivery log — non-2xx responses | > 10% over 5 min | Check subscriber URLs; verify signatures; look for revoked secrets |
| **Payout batches stuck > 48h** | `SELECT COUNT(*) FROM payouts WHERE state = 'PENDING' AND created_at < now() - interval '48 hours'` | > 0 | Check Mojaloop adapter health; verify FX quote expiry; inspect `payout.quote_failed` events |
| **Disk > 85%** | `df` on host | > 85% | Clean old backups; prune Docker images; expand volume |
| **TigerBeetle ledger lag** | `tbcli` balance query vs Postgres mirror | Mismatch | Reconcile from Postgres; check `ledger-adapter` logs |

### 2.2 Warning — Slack/email, page if sustained

| Alert | Source / metric | Threshold | Action |
|-------|-----------------|-----------|--------|
| **Payment intent stale** | `payment_intents` in `CREATED` > 1h | > 0 | Check PSP webhook delivery; verify Stripe secret |
| **Kafka consumer lag** | `kafka-consumer-groups.sh --describe` | > 1000 messages | Scale consumer workers; check for poison-pill messages |
| **Temporal workflow backlog** | Temporal UI — pending workflows | > 50 | Check worker pool health; inspect for stuck saga compensations |
| **OpenSearch index lag** | Last indexed event timestamp vs `now()` | > 5 min | Check indexer worker; rebuild from outbox if needed |
| **Backup failed** | `scripts/backup.sh` exit code | non-zero | Check disk space; verify `RCLONE_REMOTE` credentials |
| **DB slow queries** | Postgres `pg_stat_statements` — mean time | > 500 ms | Add index; optimize query; check connection pool |

### 2.3 Info — dashboard only

| Metric | Source |
|--------|--------|
| Request rate per tenant | core-api access logs (Phase 50 structured logging) |
| Payout state breakdown | `payouts` table group by `state` |
| Partner bridge stats | `GET /webhooks/liveryos/stats` — `Processed`, `DuplicateAck`, `Rejected`, `ProjectionRefused` |
| Conversation volume | `conversations` table count per tenant |
| KYC decision accuracy | `kyc_decisions` outcome rate |

---

## 3. Suggested monitoring stack

### Single-node start (lightweight)

**Uptime Kuma** (Docker container):
- HTTP monitors for `/healthz`, Keycloak `/health/ready`, OpenSearch `/_cluster/health`.
- TCP monitors for Kafka `:9092`, Temporal `:7233`, TigerBeetle `:3000`, Redis `:6379`.
- Notification via Slack webhook or email.

**Custom health cron** (every 5 min):
```bash
#!/bin/bash
# /etc/cron.d/ce-health-check
HEALTH=$(curl -sf http://localhost:8080/healthz || echo "FAIL")
if [ "$HEALTH" = "FAIL" ]; then
    echo "core-api healthz FAILED at $(date)" | mail -s "CE CRITICAL" ops@example.com
fi
```

### Growth path (Prometheus + Grafana)

1. **Prometheus** scrapes:
   - `node_exporter` on the host (CPU, RAM, disk, network).
   - `postgres_exporter` sidecar on `postgres`.
   - `redis_exporter` sidecar on `redis`.
   - `kafka_exporter` on the Kafka broker.
   - Blackbox exporter probing `/healthz`, Keycloak, OpenSearch.
   - Custom `core-api` metrics endpoint (Phase 50 exposes structured logs; Prometheus adapter can parse).

2. **Grafana dashboards:**
   - "CE Overview" — request rate, error rate, payout state machine, outbox depth.
   - "Payments" — intent lifecycle, PSP webhook latency, payout saga progress.
   - "Partner Bridge" — webhook delivery rate, projection conflict count, dead-letter depth.
   - "DB Health" — connections, slow queries, table bloat.

3. **Alertmanager** routes:
   - Critical → PagerDuty / phone.
   - Warning → Slack #ops-alerts.
   - Info → Grafana annotations only.

---

## 4. Log locations

| Component | Command to tail | Persistent? |
|-----------|-----------------|-------------|
| core-api | `docker compose logs -f core-api` | Yes (json-file driver) |
| Postgres | `docker compose logs -f postgres` | Yes |
| Kafka | `docker compose logs -f kafka` | Yes |
| Temporal | `docker compose logs -f temporal` | Yes |
| TigerBeetle | `docker compose logs -f tigerbeetle` | Yes |
| Keycloak | `docker compose logs -f keycloak` | Yes |
| OpenSearch | `docker compose logs -f opensearch` | Yes |
| AI workers | `docker compose logs -f concierge-agent` (etc.) | Yes |
| Backup script | `/var/log/ce-backup.log` | Yes (rotate with logrotate) |

**Log rotation:** Configure `logrotate` for `/var/log/ce-backup.log` and set Docker log driver options:
```yaml
logging:
  driver: "json-file"
  options:
    max-size: "100m"
    max-file: "3"
```

---

## 5. Runbook quick-reference

| Symptom | Check | Fix |
|---------|-------|-----|
| `/healthz` 503 | `docker compose ps core-api` | Restart container; check `DATABASE_URL` |
| `ErrProjectionConflict` in logs | `partnerbridge` projector logs | Reconcile LiveryOS ↔ CE booking state manually; do NOT auto-retry |
| Payout stuck `PENDING` | `SELECT * FROM payouts WHERE state='PENDING'` | Check Mojaloop adapter; verify partner is `VETTED`; inspect `payout.quote_failed` events |
| Webhook delivery failing | `webhooks` table — `last_error` column | Verify subscriber URL reachable; check HMAC secret; rotate if leaked |
| Kafka consumer lag | `kafka-consumer-groups.sh --describe` | Scale consumer replicas; skip poison-pill message after inspection |
| Temporal workflow stuck | Temporal UI → pending workflows | Inspect saga state; trigger compensation if needed |
| DB connection pool exhausted | `pg_stat_activity` | Restart app containers; check for leaked connections |
| Disk full | `df -h` | `docker system prune -a`; expand volume |

---

## 6. Metric / event name reference (verified from code)

These strings appear in source code and are referenced by alert rules above:

- `ErrProjectionConflict` — Go error variable (`services/core-api/internal/partnerbridge/projector.go`)
- `payout.created`, `payout.quote_failed`, `payout.settled`, `payout.compensated` — event types (`services/core-api/internal/domain/payouts.go`, `analytics/lakehouse/silver.py`)
- `PENDING`, `QUOTED`, `IN_FLIGHT`, `SETTLED`, `COMPENSATED`, `FAILED` — payout states (`db/migrations/0002_phase2.sql`, `services/core-api/internal/domain/payouts.go`)
- `outbox_unpublished`, `outboxMarkPublished` — platform outbox endpoints (`services/core-api/internal/server/server.go`)
- `WebhookStats.Processed`, `DuplicateAck`, `Rejected`, `ProjectionRefused` — counters (`services/core-api/internal/partnerbridge/webhook_handler.go`)
- `kyc.status_sync_failed` — event type (`services/core-api/internal/domain/kyc47.go`)
