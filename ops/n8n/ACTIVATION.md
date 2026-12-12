# n8n sidecar — activation runbook

Turns the versioned flows into a running ops watchdog. Staging task, ~30 min.
Everything here maps to files in this repo; nothing is done ad-hoc in the UI.

## 0. Preconditions

- CE Postgres reachable (dev: compose service `postgres`; staging: your DSN)
- Migration `db/migrations/0052_ops_views.sql` applied (CI applies the whole
  `db/migrations/` directory; staging must apply it explicitly):

```bash
PGPASSWORD=... psql -h <host> -U postgres -d concierge \
  -v ON_ERROR_STOP=1 -f db/migrations/0052_ops_views.sql
PGPASSWORD=... psql -h <host> -U postgres -d concierge \
  -v ON_ERROR_STOP=1 -f db/migrations/0053_ops_views2.sql
```

## 1. Read-only ops role

The flows read cross-tenant (RLS is tenant-scoped), so the ops role needs
BYPASSRLS. It is read-only — it cannot write money or state:

```sql
CREATE ROLE n8n_ops LOGIN PASSWORD '<generate>' BYPASSRLS;
GRANT USAGE ON SCHEMA public TO n8n_ops;
GRANT SELECT ON ops_money_discrepancies, ops_failed_sagas,
                ops_webhook_deadletters, ops_hypercare_watch,
                ops_dsar_requests, ops_stuck_payouts TO n8n_ops;
-- hypercare + DSAR registers are ops-maintained state:
GRANT SELECT, INSERT, UPDATE ON tenant_hypercare, dsar_requests TO n8n_ops;
```

## 2. Sidecar env + start

```bash
export N8N_USER=ops N8N_PASSWORD=... N8N_ENCRYPTION_KEY=$(openssl rand -hex 32)
export OPS_ALERT_WEBHOOK_URL=https://hooks.slack.com/...
export GITHUB_OPS_PAT=github_pat_...        # read-only, for ci-watch
export CE_API_URL=http://core-api:8000      # for migration + DSAR flows
docker compose -f docker-compose.yml -f deploy/n8n/docker-compose.n8n.yml up -d n8n
./ops/n8n/import.sh
```

## 3. Bind credential + activate

In `http://127.0.0.1:5678` (basic auth from step 2):
1. Create credential **CE Postgres (ops read-only)** → host `postgres`,
   db `concierge`, user `n8n_ops`.
2. Open each imported workflow, confirm the Postgres nodes use that
   credential, and **Activate**.

## 4. Verify each flow (do not skip — an unwatched watchdog is worse than none)

| Flow | Live check |
|---|---|
| 01 recon-watch | Insert a synthetic `payment_intents` row (state `PAID`, no posting) in a scratch tenant → alert fires within 15 min → delete row → alert stops (stateless view). |
| 02 saga-failed-radar | Set a scratch payout to `FAILED` → page within 5 min. |
| 03 ci-watch | Runs against live GitHub — confirm first execution is green (no alert) in the executions list. |
| 04 staging-smoke | `N8N_WEBHOOK_URL=http://127.0.0.1:5678/webhook/staging-smoke-result ./scripts/staging_smoke.sh` → ack `{"recorded":true}`. |
| 05 migration | POST a small bundle to `/webhook/ga-migration` without `auto_commit` → "plan ready" alert; with `auto_commit:true` → commit report. |
| 06 dead-letters | Insert an outbox row with `created_at = now() - interval '11 minutes'`, `published_at NULL` → consolidated alert within 10 min. |
| 07 hypercare | Insert a `tenant_hypercare` row (`clean_nights=7`) → next 08:00 run reports completion candidate. |
| 08 dsar | POST to `/webhook/dsar-request` → erasure executes on CE and evidence alert fires; insert an overdue `dsar_requests` row → daily 09:00 page. |
| 09 payout-settlement-watch | Update a scratch payout to `IN_FLIGHT` with `updated_at = now() - interval '2 hours'` → alert within 15 min → set it `SETTLED` → alert stops (stateless). |
| 10 weekly-ops-digest | Manually "Execute workflow" once → digest arrives even with zero items (reads "ALL CLEAR"). No IF gate exists by design. |
| 11 hypercare-drift-action | Set a scratch `tenant_hypercare` row to `had_drift=true, clean_nights=5` → next 08:30 run resets `clean_nights` to 0 and pages; `had_drift` must STILL be true (human-cleared only). |

After verification, remove all synthetic rows — the views are stateless,
so cleanup is deletion, not flag-flipping.

## Failure mode

If a view is dropped or the role's grants lapse, the flows fail LOUDLY in
n8n's execution list (red) — they never report "all clear" against a
broken query. Watch the executions page during the first week.
