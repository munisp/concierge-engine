# Payments & ledger (Master Spec §11)

## Model

- **Platform-of-record**: the platform contracts with PSPs (Stripe first) and
  holds sub-merchant accounts per tenant; BYO-PSP mode for flagships.
- **PCI SAQ-A posture**: hosted payment links/fields only — no PAN ever touches
  platform servers (chat included).
- **TigerBeetle** holds money truth: client balances, deposits, pre-auths,
  partner payables, platform fees. Postgres mirrors the reconciled projection
  for queries/dashboards. Temporal workflows reconcile PSP settlement reports
  against clearing accounts nightly; mismatches open ops tickets.

## Settlement walkthrough (implemented)

1. Client pays hosted link (deposit or full).
2. PSP webhook -> `core-api` -> intent `CAPTURED`.
3. Split settlement posts (idempotent, deterministic transfer ids):
   - debit `CLIENT_CLEARING` -> credit `TENANT_REVENUE` (net)
   - debit `CLIENT_CLEARING` -> credit `PLATFORM_FEES` (take rate 2–5%)
4. Refunds post the mirror-image transfer. `TIER-3` — human-only via policy engine.

## TigerBeetle client crate

`crates/ledger-adapter` speaks HTTP/JSON to core-api and the TigerBeetle
wire protocol to the ledger of record. The client crate
(`tigerbeetle-unofficial = "=0.11.6"`) is pinned to the 0.16.40 server
image; the adapter validates the handshake on connect, creates accounts
idempotently (`exists` = success), and maps a TigerBeetle `exists` on
transfer creation to `duplicate: true` — exactly-once on retried
postings. Accounts are deterministic 128-bit ids per
(tenant, ledger code, currency); idempotency keys map to transfer ids.
One TigerBeetle ledger per currency (EUR=1, NGN=2); unknown currencies
are refused, never converted. The dev journal (`journal.rs`) implements
the same contract for local dev/tests when `TB_ADDRESSES` is unset or
unreachable.

## Mojaloop (Phase 2+)

Un-defer triggers are in the deferred register. The adapter interface is
PSP/Mojaloop-agnostic from day one — un-deferring is an adapter project, not
a ledger migration: partner payout via FSPIOP quote -> accept -> fulfill,
posting through `IN_FLIGHT_SETTLEMENT` with compensating workflows on timeout.
