# TigerBeetle tuning — Concierge Engine

## Role
Money truth: double-entry ledger with deterministic, idempotent postings.
The adapter lives in `crates/ledger-adapter/`; it connects via the TB
wire protocol (or falls back to `DevJournal` in dev/tests).

## Replica / cluster notes

TigerBeetle uses the Raft consensus protocol.

| Environment | Replicas | Clients | Notes |
|---|---|---|---|
| Dev (compose) | 1 | 1 | `start --development` flag; NO durability guarantees. |
| Staging | 3 | 1 | Minimum Raft quorum; survives 1-node failure. |
| Production | 5 | 2+ | Survives 2-node failure; separate read replicas for balance queries. |

**Cluster formation:**
```bash
# Production bootstrap (5 replicas)
tigerbeetle format --cluster=0 --replica=0 --replica-count=5 /data/0_0.tigerbeetle
tigerbeetle format --cluster=0 --replica=1 --replica-count=5 /data/1_0.tigerbeetle
# ... etc for replicas 2–4
tigerbeetle start --addresses=10.0.0.1:3000,10.0.0.2:3000,10.0.0.3:3000,10.0.0.4:3000,10.0.0.5:3000
```

## Wire-protocol client (ACTIVATED)

`crates/ledger-adapter/src/ledger.rs` holds a live `tigerbeetle_unofficial::Client`
(pinned `=0.11.6` matching the 0.16.40 server image; bump both in lockstep).

- **Connect** validates the handshake on startup (`lookup_accounts`) — a
  lazy client that only fails on first posting is how silent ledger
  outages start.
- **Post** creates the deterministic accounts idempotently
  (`exists` = success), then creates the transfer. A TigerBeetle
  `exists` result maps to `duplicate: true` — the exactly-once contract
  for retried postings, NOT an error.
- **Balance** calls `lookup_accounts([account_id])` and maps
  `debits_posted - credits_posted` to the signed balance in minor units;
  an account that has never been posted to returns `Ok(0)`.
- **Currency discipline**: one TigerBeetle ledger per currency
  (EUR=1, NGN=2); unknown currencies are refused in `ledger_id()` —
  never converted, never blended.

**Account ID mapping:**
- `(tenant_id, LedgerCode, currency)` → sha256 → first 16 bytes → u128
- Transfer ids: `sha256(idempotency_key)` → first 16 bytes → u128
- Both deterministic, so retries and replays converge on the same
  account/transfer.

## DevJournal fallback

`DevJournal` (in `crates/ledger-adapter/src/journal.rs`) is an in-memory
HashMap ledger used for local development and unit tests.  It is NOT for
production.  The fallback is triggered when `TB_ADDRESSES` is unset or
`TigerBeetleLedger::connect()` fails.

## Performance envelope (estimate)

- TB single-replica throughput: ~1 M transfers/sec (measured by TB team
  on NVMe + 10 Gbps; actual CE throughput is bounded by the Go domain
  layer and HTTP surface, not TB).
- TB latency (p99): ~1 ms for `create_transfers` batch of 8191.
- CE realistic ceiling: ~1k payouts/sec (bounded by core-api Postgres
  outbox insert + Mojaloop adapter HTTP round-trip).

## Storage sizing

- Each transfer ~64 bytes on disk.
- 1 M transfers/day × 365 days = ~23 GB/year.
- Provision 100 GB for 4 years of history with 4× headroom.
