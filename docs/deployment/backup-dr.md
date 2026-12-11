# Concierge-Engine Backup & Disaster-Recovery Runbook

> **Scope:** Core-api Postgres, TigerBeetle ledger, Kafka topics, Temporal history, and realm state needed to rebuild the CE stack.  
> **Owner:** Platform ops. Review quarterly.  
> **RTO target:** 2 hours. **RPO target:** 24 hours (nightly logical dumps); 1 hour with WAL archiving (env-gated).

---

## 1. What state exists

| Service | Store | Volatile? | Backup method | Volume / path (compose) |
|---------|-------|-----------|---------------|------------------------|
| **core-api Postgres** | `postgres` container — `concierge` DB | No | `pg_dump -Fc` logical + WAL-E if configured | `pgdata` |
| **TigerBeetle** | Single-node ledger file | No | `cp` of data file + replay log | `tbdata` |
| **Kafka** | Log segments (topics: `events`, `commands`, `outbox`) | Partial | Topic replication + MirrorMaker 2 (env-gated) | Kafka log dir (ephemeral in dev compose) |
| **Temporal** | History + visibility in Postgres | No | Covered by Postgres dump (`temporal` schema) | Shared `pgdata` |
| **Keycloak** | Realm JSON import + runtime state | No | Realm export JSON + Postgres dump | `./infra/keycloak/` (bind-mount) |
| **OpenSearch** | Indexes (conversations, audit) | Rebuildable | Snapshot API (env-gated) | Built-in data dir |
| **Redis** | Cache / session store | **Yes** | Ephemeral-only | In-memory (no volume in compose) |

**Honest gaps:**
- Kafka in the dev compose runs with `KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR: 1` and no persistent volume. In production, use a 3-broker cluster with `min.insync.replicas=2` and MirrorMaker 2 for cross-region replication.
- Redis has no volume in the dev compose; sessions/cache are lost on restart (acceptable for idempotent APIs).
- OpenSearch indexes can be rebuilt from the Postgres outbox stream if snapshotting is not configured.

---

## 2. Backup schedule

### Nightly (01:00 UTC)
Run the backup script from the repo root via cron:

```cron
0 1 * * * cd /opt/concierge-engine && ./scripts/backup.sh >> /var/log/ce-backup.log 2>&1
```

What the script captures each night:
1. **Postgres logical dump** (`pg_dump -Fc`) of the `concierge` database (includes all 50 migrations, Temporal schema, and outbox tables).
2. **TigerBeetle data file** copy (`0_0.tigerbeetle`).
3. **Keycloak realm export** — `bin/kc.sh export` for `concierge` realm.
4. **Kafka topic list** — metadata only (offsets + topic names), not full log segments. Full log replication requires MirrorMaker 2 (env-gated).
5. **OpenSearch snapshot** (env-gated — requires `OPENSEARCH_SNAPSHOT_REPO` configured).
6. **Row-count manifest** for money tables (`payouts`, `payments_intents`, `corporate_invoices`, `ledger_postings`).
7. **SHA-256 manifest** of every artifact.

### WAL archiving (env-gated)
If `WAL_S3_BUCKET` is set, Postgres `archive_command` pushes WAL segments for PITR. Without it, RPO is 24 hours.

### Monthly archive
On the 1st of each month, the nightly dump is tagged as `monthly/` and retention extends to 12 months offsite.

---

## 3. Retention

| Tier | Frequency | Retention | Storage |
|------|-----------|-----------|---------|
| Daily | Every night | 30 days | Local + offsite (`RCLONE_REMOTE`) |
| Monthly | 1st of month | 12 months | Offsite only |
| WAL | Continuous | 7 days | Object storage (env-gated) |
| TigerBeetle | Nightly | 30 days | Local + offsite |

---

## 4. Restore procedure

### 4.1 Pre-requisites
- Target host with Docker + Compose plugin installed.
- `.env` file populated (`POSTGRES_PASSWORD`, etc.).
- Backup directory available at `RESTORE_DIR`.

### 4.2 Full stack rebuild

```bash
# 1. Clone / checkout the same git revision recorded in MANIFEST.txt
git checkout <revision-from-manifest>

# 2. Bootstrap empty infra
docker compose up -d postgres redis kafka temporal keycloak tigerbeetle opensearch

# 3. Restore Postgres (concierge DB — includes Temporal schema)
docker compose exec -T postgres pg_restore -U concierge -d concierge --clean --if-exists \
  < "$RESTORE_DIR/concierge.dump"

# 4. Restore TigerBeetle ledger
docker compose stop tigerbeetle
docker run --rm -v concierge-engine_tbdata:/data -v "$RESTORE_DIR":/in alpine \
  cp /in/0_0.tigerbeetle /data/0_0.tigerbeetle
docker compose start tigerbeetle

# 5. Keycloak realm import (idempotent)
docker compose exec keycloak /opt/keycloak/bin/kc.sh import \
  --file /opt/keycloak/data/import/realm-concierge.json

# 6. Start remaining services
docker compose up -d

# 7. Verify
curl -sf http://localhost:8080/healthz || echo "core-api not ready"
curl -sf http://localhost:8080/health/ready || echo "keycloak not ready"
```

### 4.3 Partial restore (single database corruption)
Follow step 3 for the affected database only; other services continue running.

### 4.4 Kafka topic recovery
If Kafka log segments are lost (dev compose scenario):
1. Re-create topics from application defaults (CE services auto-create missing topics).
2. Rebuild consumer offsets from Postgres outbox state (`outbox_unpublished` endpoint).
3. For production: restore from MirrorMaker 2 target cluster or S3-backed log segments.

---

## 5. DR runbook — single node total loss

**Scenario:** The host is unrecoverable.

| Step | Action | ETA |
|------|--------|-----|
| 0 | Alert fired by uptime monitor | 0 min |
| 1 | Provision replacement node (4 vCPU, 16 GB, 200 GB SSD) | 15 min |
| 2 | Install Docker, docker-compose-plugin, git | 15 min |
| 3 | `git clone` repo, checkout MANIFEST revision | 5 min |
| 4 | Copy `.env` from secret store | 5 min |
| 5 | Pull latest nightly backup from offsite | 20 min |
| 6 | Execute §4.2 restore procedure | 45 min |
| 7 | Rebuild OpenSearch indexes from outbox if snapshot unavailable | 20 min |
| 8 | Smoke tests: healthz, create tenant, quote request | 15 min |
| 9 | Post-incident review within 24 h | — |

**RTO target:** 2 hours.  
**RPO target:** 24 hours without WAL; 1 hour with WAL archiving.

---

## 6. Quarterly restore drill

**Cadence:** First Monday of each quarter at 09:00 UTC.

**Drill script:**
1. Spin up an isolated throwaway VM.
2. Pick a random nightly backup from the past 30 days.
3. Perform full restore per §4.2.
4. Verify row counts for money tables match the manifest.
5. Run smoke tests: `curl` healthz, create a test payout, verify TigerBeetle balance.
6. Document pass/fail in `ops/drills/YYYY-QN.md`.
7. **Fail criteria:** Any verification mismatch, missing service, or non-200 health endpoint.

---

## 7. Env-gated features (honest)

| Feature | Environment variable | Without it |
|---------|---------------------|------------|
| Offsite backup | `RCLONE_REMOTE` | Local disk only |
| WAL archiving / PITR | `WAL_S3_BUCKET` | RPO = 24 h |
| Kafka log replication | `KAFKA_MIRRORMAKER_TARGET` | RPO = message replay from outbox |
| OpenSearch snapshots | `OPENSEARCH_SNAPSHOT_REPO` | Rebuild indexes from Postgres |
| GPU inference | `COMPOSE_PROFILES=gpu` | CPU fallback (slower) |

---

## 8. Service & volume name reference

**Services** (from `docker-compose.yml`):
`postgres`, `redis`, `kafka`, `temporal`, `temporal-ui`, `keycloak`, `tigerbeetle`, `opensearch`

**Volumes**:
`pgdata`, `tbdata`

**Databases in Postgres**:
`concierge` (main — includes Temporal schema)

**Migrations**: 50 files in `db/migrations/` (latest: `0050_phase_ar.sql`)
