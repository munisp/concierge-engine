-- Phase 75: Postgres durability for the LiveryOS seam.
-- These tables are platform/system-level (the webhook arrives without a
-- tenant context), so they carry no RLS — access is through the service
-- layer only.

-- webhook dedupe (at-least-once delivery -> exactly-once processing,
-- now restart-safe)
CREATE TABLE IF NOT EXISTS liveryos_seen_events (
  event_id     text PRIMARY KEY,
  first_seen_at timestamptz NOT NULL DEFAULT now()
);

-- farm-in projection: CE's folded view of each LiveryOS booking
CREATE TABLE IF NOT EXISTS liveryos_farm_ins (
  booking_id    text PRIMARY KEY,
  tenant        text NOT NULL,
  quote_id      text NOT NULL,
  amount_minor  bigint NOT NULL,
  currency      text NOT NULL,
  driver_id     text NOT NULL DEFAULT '',
  vehicle_plate text NOT NULL DEFAULT '',
  invoice_id    text NOT NULL DEFAULT '',
  status        text NOT NULL,
  updated_at    timestamptz NOT NULL DEFAULT now()
);

-- CE farm-in records: request/item -> booking link (idempotent per item)
CREATE TABLE IF NOT EXISTS farm_in_records (
  id           text PRIMARY KEY,
  tenant_id    text NOT NULL,
  request_id   text NOT NULL,
  item_id      text NOT NULL,
  quote_id     text NOT NULL,
  booking_id   text NOT NULL,
  amount_minor bigint NOT NULL,
  currency     text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, request_id, item_id)
);
