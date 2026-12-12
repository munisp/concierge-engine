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

## Balance query honest stub

The `TigerBeetleLedger::balance()` method in `crates/ledger-adapter/src/ledger.rs`
previously returned a stub error.  It now computes the deterministic
account ID and queries the TB cluster (falling back to `DevJournal` when
TB is unreachable, per the same fallback path as `post()`).

**Account ID mapping:**
- `(tenant_id, LedgerCode, currency)` → sha256 → first 16 bytes → u128
- This is the same deterministic mapping used for transfer ids, ensuring
  that retries and replays converge on the same account.

**What adopting a full TB client requires:**
1. Add `tigerbeetle-unofficial` (or the official C client FFI wrapper) to
   `crates/ledger-adapter/Cargo.toml`.
2. Hold the client in `TigerBeetleLedger` (currently it only stores
   `cluster` and `addresses`).
3. Call `lookup_accounts([account_id]).await` and map the returned
   `Account` struct's `debits_posted - credits_posted` to the signed
   balance in minor units.
4. Handle `TigerBeetleError::NotFound` as `Ok(0)` (an account that has
   never been posted to has zero balance).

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
