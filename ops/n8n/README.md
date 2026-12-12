# n8n ops-automation sidecar

Internal operations automation for the LiveryOS program (concierge-engine +
liveryos). Flows are versioned in git under `flows/` — the repo is the source
of truth, the n8n instance is a runtime.

## LICENSE BOUNDARY (read first)

n8n ships under the **Sustainable Use License**:

- ✅ **Permitted (what we do here):** internal business automation — running
  n8n inside our own infrastructure to automate OUR operations, for any
  commercial purpose, free.
- ❌ **Not permitted without n8n's paid Embed license:** offering n8n (or
  workflow automation built on it) to tenants/customers as a hosted
  product feature.

Hard rules keeping us on the right side of that line:

1. The sidecar binds to `127.0.0.1` only and is behind basic auth — it is
   never exposed via APISIX/ingress or any tenant-reachable surface.
2. n8n never appears in tenant-facing product surfaces, the pricing page,
   or investor feature lists.
3. If tenant-facing workflow automation ever becomes a roadmap item, do NOT
   quietly expose this sidecar — either buy n8n Embed, or evaluate Windmill
   (AGPL) / Activepieces (MIT) for that surface. Record the decision in the
   deferred register.

## The flows

Tranche 1 (money + CI protection):

| Flow | Trigger | What it does |
|---|---|---|
| `01-recon-watch` | every 15 min | Queries `ops_money_discrepancies` (unresolved, last 15 min) and alerts the ops channel on any row — money drift is never allowed to sit in a table unread. |
| `02-saga-failed-radar` | every 5 min | Queries `ops_failed_sagas` for `compensating`/`failed` states and pages ops with the compensation errors attached (these are page-a-human events by design). |
| `03-ci-watch` | every 10 min | Polls GitHub check-runs on `main` for BOTH repos and alerts on any completed check whose conclusion is not success — zero-red-CI enforced outside CI minutes. |
| `04-staging-smoke-reporter` | webhook | `scripts/staging_smoke.sh` POSTs its result to this webhook; failures alert with the failing check name, passes are just acked. |

Tranche 2 (migration + partner seam + compliance):

| Flow | Trigger | What it does |
|---|---|---|
| `05-ga-migration-pipeline` | webhook | Runs the GA import as DRY-RUN first; a clean plan (rejected=0) alerts "plan ready, awaiting human commit" and only executes the commit when the request carries `auto_commit: true`. Rejected plans alert with the counts — never auto-commits on drift. |
| `06-webhook-deadletter-monitor` | every 10 min | Reads `ops_webhook_deadletters` (partner-seam deliveries that exhausted retries) and sends ONE consolidated alert per window instead of silent loss. |
| `07-hypercare-clock` | daily 08:00 | Reads `ops_hypercare_watch`: tenants with drift during hypercare page ops; tenants reaching their required clean nights are reported as cutover-complete candidates. |
| `08-dsar-workflow` | webhook + daily 09:00 | Executes `POST /v1/clients/{id}/erase` on request and alerts with the evidence bundle; a daily check reads `ops_dsar_requests` and pages on any request past its statutory deadline. |

Tranche 3 (settlement silence + heartbeat + drift response):

| Flow | Trigger | What it does |
|---|---|---|
| `09-payout-settlement-watch` | every 15 min | Reads `ops_stuck_payouts` — payouts with NO state change beyond their rail's window (IN_FLIGHT 1h, QUOTED/PENDING 24h). Covers the silent failure mode `02` cannot see: stuck with no error at all. |
| `10-weekly-ops-digest` | Monday 07:30 | Counts open items across all ops views and ALWAYS sends the digest — zero items reads "ALL CLEAR". There is no IF gate: silence means n8n is down, never "nothing wrong". |
| `11-hypercare-drift-action` | daily 08:30 | After `07` reports drift, resets the clean-night counter for drifted tenants (`UPDATE tenant_hypercare SET clean_nights = 0`). `had_drift` stays set until a HUMAN clears it — the flow never erases evidence. |

Flow 05 env: `CE_API_URL` (e.g. `http://core-api:8000`) on the sidecar.

## Required Postgres views (ops must create these once)

The flows read two documented views over the money/saga state. Create them
against the core Postgres (names are the contract; columns are what the
flows select):

```sql
-- Money-drift: rows the reconciler (or a manual diff) flags as unresolved.
CREATE VIEW ops_money_discrepancies AS
SELECT run_id, booking_id, kind, detail, detected_at, resolved_at
FROM reconciliation_discrepancies;          -- adjust to your table

-- Saga radar: payment sagas that need a human.
CREATE VIEW ops_failed_sagas AS
SELECT saga_id, booking_id, tenant, currency, state,
       compensation_errors, updated_at
FROM payment_sagas                          -- adjust to your table
WHERE state IN ('compensating', 'failed');

-- Partner-seam dead letters: webhook deliveries that exhausted retries.
CREATE VIEW ops_webhook_deadletters AS
SELECT delivery_id, tenant, event_type, attempts, last_error, failed_at
FROM webhook_dead_letters;                  -- adjust to your table

-- Hypercare watch: one row per tenant in the post-cutover window.
CREATE VIEW ops_hypercare_watch AS
SELECT tenant_slug, cutover_at, clean_nights, required_nights, had_drift
FROM tenant_hypercare;                      -- adjust to your table

-- DSAR tracker: statutory-deadline monitoring for data-subject requests.
CREATE VIEW ops_dsar_requests AS
SELECT request_id, client_id, tenant, received_at, deadline, status
FROM dsar_requests;                         -- adjust to your table

-- Stuck payouts: no state change beyond the rail's own window (silent stall).
CREATE VIEW ops_stuck_payouts AS
SELECT payout_id, tenant, booking_id, state, amount_minor, currency, rail,
       stuck_since, stuck_for
FROM payouts                                -- adjust to your table
WHERE (state = 'IN_FLIGHT' AND updated_at < now() - interval '1 hour')
   OR (state IN ('QUOTED','PENDING') AND updated_at < now() - interval '24 hours');
```

If either view is missing, the corresponding flow errors loudly in n8n
(failed executions list) — it never silently reports "all clear."

## Setup

Follow **`ACTIVATION.md`** (step-by-step runbook: apply migration
`0052_ops_views.sql`, create the `n8n_ops` read-only role, start the
sidecar, bind credentials, verify every flow live). Summary:

```bash
export N8N_USER=ops N8N_PASSWORD=... N8N_ENCRYPTION_KEY=...   # required
export OPS_ALERT_WEBHOOK_URL=https://hooks.slack.com/...      # alert sink
export GITHUB_OPS_PAT=github_pat_...                          # read-only, ci-watch

docker compose -f docker-compose.yml -f deploy/n8n/docker-compose.n8n.yml up -d n8n
./ops/n8n/import.sh        # imports flows/ into the sidecar
# open http://127.0.0.1:5678, activate each workflow once,
# and bind the "CE Postgres (ops read-only)" credential.
```

## Credentials model

No secrets live in the flow JSON. Postgres access uses an n8n credential
named `CE Postgres (ops read-only)` (create a read-only DB role for it).
The alert sink and GitHub token are environment variables on the sidecar
container, referenced via `{{$env...}}` expressions.
