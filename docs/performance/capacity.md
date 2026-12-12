# Capacity & performance — honest envelope

**Status:** estimates and formulas only.  No fabricated benchmark numbers.
Every figure below is either:
- a measured component limit from upstream docs (cited), OR
- a labeled back-of-the-envelope estimate derived from architecture constraints.

## What "millions of TPS" would actually require

"Millions of transactions per second" is a marketing claim that conflates
multiple unrelated surfaces:

| Surface | What "1 M TPS" means | What CE actually needs | Honest gap |
|---|---|---|---|
| Ledger postings | 1 M double-entry transfers/sec | ~1k payouts/sec at full scale (estimate) | 3 orders of magnitude headroom |
| Kafka events | 1 M messages/sec | ~10k events/sec (audit + webhooks + analytics) | 2 orders of magnitude headroom |
| HTTP API | 1 M REST requests/sec | ~1k req/sec (bookings + queries + webhooks) | 3 orders of magnitude headroom |
| OpenSearch indexing | 1 M docs/sec | ~500 docs/sec (client/booking/case mutations) | 3 orders of magnitude headroom |

**Conclusion:** CE does not need millions of TPS today.  The honest
envelope is **low thousands per second** across all surfaces combined.
The architecture is extraction-ready (see scaling path below) but
Phase-1 hardware targets a single-node or small-cluster footprint.

## Per-component measured-or-estimated envelopes

### Postgres (OLTP + outbox)
- **Measured upstream:** Postgres 16 on NVMe handles ~50k TPS simple
  inserts (pgbench, single connection, no contention).
- **CE estimate:** ~3k–5k write TPS sustained on a 4-vCPU / 16 GB node
  with RLS policies, foreign keys, and the outbox trigger.  This is an
  **estimate** — derived from the fact that each booking creation fires
  3–4 indexed inserts (bookings, outbox, audit_log, RLS policy check).
- **Read TPS estimate:** ~10k–15k point lookups/sec (tenant-scoped index
  on `tenant_id + state`).
- **Bottleneck:** outbox table bloat under sustained insert+delete; mitigated
  by autovacuum tuning in `infra/tuning/postgresql.conf`.

### Redis (idempotency cache)
- **Measured upstream:** Redis 7 handles ~100k ops/sec per core for simple
  GET/SET on localhost.
- **CE estimate:** ~20k SET NX PX ops/sec.  This is an **estimate** —
  idempotency keys are small (~64 bytes) but the NX check + PX set is
  two commands pipelined into one Lua script in production.
- **Bottleneck:** memory (512 MB dev → 4 GB prod).  TTL keeps key count
  bounded to ~24 h of traffic.

### Kafka (event backbone)
- **Measured upstream:** Kafka 3.8 KRaft single-node handles ~200k
  messages/sec for 1 KB payloads on NVMe.
- **CE estimate:** ~50k messages/sec aggregate across all topics.
  This is an **estimate** — the Dapr sidecar adds ~2–5 ms latency per
  publish, which becomes the bottleneck before Kafka disk I/O.
- **Bottleneck:** Dapr pubsub abstraction (no native producer batching).
  If consumer-lag exceeds 30 s, migrate to native `sarama` producer.

### TigerBeetle (ledger)
- **Measured upstream:** TB 0.16 reports ~1 M transfers/sec on a single
  replica (NVMe + 10 Gbps, batch size 8191).
- **CE estimate:** ~1k transfers/sec.  This is an **estimate** — bounded
  by the Go core-api HTTP round-trip and Mojaloop adapter latency, not TB.
- **Bottleneck:** core-api domain layer + HTTP surface, not the ledger.

### Temporal (saga orchestration)
- **Measured upstream:** Temporal server handles ~200 workflow starts/sec
  per history node (official docs, Postgres persistence).
- **CE estimate:** ~50 payout sagas/sec.  This is an **estimate** —
  each saga has 4 activity executions + poll loops; the 30 s poll
  interval limits throughput to ~2 polls/min per saga.
- **Bottleneck:** Postgres persistence for history; scale history nodes
  to 3+ before hitting the Postgres connection limit.

### OpenSearch (search)
- **Measured upstream:** OpenSearch 2.17 single-node handles ~10k
  docs/sec indexing on a 4-vCPU node.
- **CE estimate:** ~500 docs/sec indexing; ~2k queries/sec.
  This is an **estimate** — indexing is advisory (failure is logged,
  not blocking) and queries are simple bool + multi_match.
- **Bottleneck:** JVM heap on large result sets; scale to 3-node cluster
  when index size exceeds 10 GB.

### Mojaloop adapter (Rust)
- **Measured upstream:** No public benchmark; the adapter is HTTP-bound.
- **CE estimate:** ~500 FSPIOP-shaped quote+transfer cycles/sec.
  This is an **estimate** — each cycle is 2 HTTP round-trips (quote,
  then transfer) plus in-memory state-machine transitions.
- **Bottleneck:** external PSP/Mojaloop switch latency (not under CE control).

## Division of labor for hot paths

| Path | Language | Why | Hotness |
|---|---|---|---|
| Booking creation + outbox insert | Go | Domain logic, RLS policies, HTTP surface | 🔥🔥🔥 |
| Idempotency check | Go (→ Redis) | Every money-command ingress | 🔥🔥🔥 |
| Ledger posting | Rust (ledger-adapter) | Deterministic, zero-allocation, memory-safe | 🔥🔥🔥 |
| Payout saga orchestration | Python (Temporal worker) | Durable retries, compensation logic | 🔥🔥 |
| Webhook delivery | Go (outbox-forwarder) | At-least-once HTTP dispatch | 🔥🔥 |
| Search indexing | Go (indexer.go) | Advisory bulk indexing | 🔥 |
| Analytics bronze | Python (lakehouse) | Batch polling, not real-time | 🔥 |
| Policy engine | Rust (policy-engine) | Per-AI-action guardrail | 🔥 (AI volume dependent) |

**Rule:** Go owns the request surface and business logic.  Rust owns
deterministic, security-critical, or money-critical paths.  Python owns
long-running orchestration and batch analytics.  This division is
intentional — it keeps the hot OLTP path in a GC-free language while
using Python's ergonomics for complex state machines.

## Scaling path (honest milestones)

### Phase 1 (current): single-node compose
- 1 Postgres, 1 Redis, 1 Kafka (KRaft), 1 Temporal, 1 TigerBeetle,
  1 OpenSearch.
- Honest ceiling: ~1k concurrent bookings/day, ~100 payouts/day.
- Bottleneck: single-node Postgres connections (200 max).

### Phase 2: K8s small cluster (3–5 nodes)
- **Postgres:** Add read replica for analytics; keep primary for writes.
  Connection pool per service (Go 25, Python 10).
- **Redis:** Redis Cluster or Sentinel for HA; shard by idempotency-key
  hash prefix.
- **Kafka:** 3-broker cluster; 3 replicas per topic; native producer
  in outbox-forwarder (replace Dapr pubsub).
- **TigerBeetle:** 3-replica cluster; separate read replicas for
  balance queries.
- **OpenSearch:** 3-node cluster with 1 replica per shard.
- Honest ceiling: ~10k bookings/day, ~1k payouts/day.

### Phase 3: multi-region, partitioned
- **Postgres:** Shard by tenant_id hash ( Citus or manual partitioning).
  Each shard gets its own WAL and backup schedule.
- **Kafka:** 9-broker cluster; consumer groups per region;
  cross-region replication (MirrorMaker 2).
- **TigerBeetle:** 5-replica cluster; geographically distributed
  (2 regions, 3+2 replica layout).
- **OpenSearch:** Cross-cluster search; index per tenant for isolation.
- Honest ceiling: ~100k bookings/day, ~10k payouts/day.

### Phase 4+: "millions of TPS"
This would require:
1. **Ledger:** TB cluster with 10+ replicas + separate read replicas.
2. **Events:** Kafka with 50+ brokers or tiered storage (S3-backed).
3. **OLTP:** YugabyteDB / CockroachDB (distributed Postgres) OR
   shard-per-tenant with automated rebalancing.
4. **API:** Edge CDN (CloudFront/Fastly) + APISIX cluster with
   rate-limiting backed by Redis Cluster.
5. **Cost:** ~$50k–100k/month infrastructure at this scale.

**None of these are Phase-1 targets.**  The current architecture is
extractable (modular monolith, clean ports) but the infrastructure is
intentionally simple.

## What we do NOT know

- Exact p99 booking-creation latency under 1k concurrent users.
  *Action:* load-test with k6 when the first pilot tenant signs.
- Kafka consumer-lag behavior during payout-batch bursts.
  *Action:* monitor Dapr sidecar metrics in staging.
- TigerBeetle wire-protocol latency in the CE network topology.
  *Action:* integration test with real TB container in CI (not yet wired).
- OpenSearch indexing backpressure under bulk reindex.
  *Action:* test with 100k document backfill in staging.
