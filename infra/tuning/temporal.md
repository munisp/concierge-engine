# Temporal tuning — Concierge Engine

## Role
Durable orchestration of the payout saga (Master Spec §11.3).
Go core-api references Temporal in `partnerbridge/client.go`; the
worker lives in `workers/temporal_worker/`.

## Worker tuning

```python
# workers/temporal_worker/worker.py
worker = Worker(
    client,
    task_queue="payout-saga",
    activities=[quote_payout, execute_payout, compensate_payout, get_payout],
    workflows=[PayoutSagaWorkflow],
    # Max concurrent activity executions per worker pod.
    #   10 is conservative; raise to 50 if CPU profiling shows idle
    #   time during I/O waits (httpx calls to core-api).
    max_concurrent_activities=10,
    # Max concurrent workflow tasks.  Payout sagas are state-machine
    #   heavy but not CPU-bound; 20 is safe.
    max_concurrent_workflow_tasks=20,
)
```

## History retention

Payout sagas are financial records.  Retain history for:
- **30 days** in dev (disk budget).
- **7 years** in production (audit / regulatory requirement).

Set on namespace creation:
```bash
temporal operator namespace create \
  --retention 30d \
  --search-attribute "TenantId=Keyword" \
  payout-saga
```

## Matching the payout-saga worker

The saga has 4 steps (quote → execute → await → settle) with:
- `CALLBACK_WAIT_TIMEOUT = 17 min` (outlives Mojaloop adapter 15-min sweep)
- `POLL_INTERVAL = 30 s`
- `FAST_RETRY`: 5 attempts, 2 s initial, 2x backoff
- `COMPENSATE_RETRY`: 10 attempts, 5 s initial, 2x backoff

**Tuning levers:**
1. **Poll interval**: 30 s is the sweet spot between API load and
   settlement latency.  Do not drop below 10 s — core-api `get_payout`
   does a DB round-trip and the adapter may queue.
2. **Callback wait timeout**: Must be > adapter sweep TTL + 2 min margin.
   If adapter TTL changes (e.g., 15 min → 10 min), update this constant.
3. **Retry policy**: `CoreAPIError` (4xx) is non-retryable by design.
   Do NOT add `ApplicationError` to non-retryable — transient 5xx from
   core-api must retry.

## Server tuning (compose / K8s)

```yaml
# docker-compose additions for temporal service:
  temporal:
    # ... existing env ...
    environment:
      # Frontend gRPC connection pool (core-api -> Temporal)
      TEMPORAL_FRONTEND_KEEP_ALIVE_INTERVAL: "10s"
      TEMPORAL_FRONTEND_KEEP_ALIVE_TIMEOUT: "20s"
      # History cache: 512 MB for dev; 4 GB for production.
      TEMPORAL_HISTORY_CACHE_SIZE: "512"
```

Production (Helm / K8s):
- 3 history nodes, 2 matching nodes, 2 frontend nodes.
- Postgres persistence: connection pool 20, `max_connections` raised to 300
  (see infra/tuning/postgresql.conf).
- Elasticsearch for visibility (advanced search) — optional until
  >10k workflows/day.
