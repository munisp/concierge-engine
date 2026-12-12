-- 0052_ops_views.sql — activation layer for the n8n ops sidecar (ops/n8n/).
--
-- The flows read five documented views (ops/n8n/README.md is the contract).
-- Three are pure VIEWS over existing tables; two are backed by new TABLES
-- because no upstream table tracks that state today (tenant hypercare
-- window, DSAR request register).
--
-- Honesty notes:
-- - ops_money_discrepancies is STATELESS: a discrepancy that stops being
--   true disappears from the view (resolved_at is therefore always NULL —
--   resolution is absence, not a flag anyone can forget to clear).
-- - The amount-mismatch check is restricted to FULL-mode intents: deposit
--   and milestone modes legitimately post partial amounts and must not
--   page ops as false drift.

-- ---------------------------------------------------------------- tenants
-- (existing) tenants, payment_intents, ledger_postings, payouts, outbox

-- 1. money drift: paid/captured intent with NO posting for its booking,
--    or FULL-mode intent whose posting sum differs from the intent amount.
CREATE OR REPLACE VIEW ops_money_discrepancies AS
SELECT md5('paid_without_posting:' || pi.id::text) AS run_id,
       pi.booking_id,
       'paid_without_posting'::text AS kind,
       format('payment_intent %s is %s (%s %s minor) but no ledger posting exists for booking %s',
              pi.id, pi.state, pi.amount_minor, pi.currency, pi.booking_id) AS detail,
       pi.created_at AS detected_at,
       NULL::timestamptz AS resolved_at
FROM payment_intents pi
WHERE pi.state IN ('PAID', 'CAPTURED')
  AND pi.booking_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM ledger_postings lp
                  WHERE lp.booking_id = pi.booking_id)
UNION ALL
SELECT md5('posting_amount_mismatch:' || pi.id::text),
       pi.booking_id,
       'posting_amount_mismatch'::text,
       format('FULL-mode payment_intent %s amount %s != ledger posting sum %s for booking %s',
              pi.id, pi.amount_minor, s.total, pi.booking_id),
       pi.created_at,
       NULL::timestamptz
FROM payment_intents pi
JOIN (SELECT booking_id, sum(amount_minor) AS total
      FROM ledger_postings GROUP BY booking_id) s
  ON s.booking_id = pi.booking_id
WHERE pi.mode = 'FULL'
  AND pi.state IN ('PAID', 'CAPTURED')
  AND s.total <> pi.amount_minor;

-- 2. saga radar: payouts in terminal-human states.
--    compensation_errors is synthesized from the payout context (the
--    payouts table has no free-text error column — documented, not faked).
CREATE OR REPLACE VIEW ops_failed_sagas AS
SELECT p.id::text AS saga_id,
       p.booking_id::text AS booking_id,
       p.tenant_id::text AS tenant,
       p.currency,
       lower(p.state) AS state,
       format('rail=%s transfer_id=%s quote_id=%s fx_rate=%s',
              p.rail, p.transfer_id, p.quote_id, p.fx_rate) AS compensation_errors,
       p.updated_at
FROM payouts p
WHERE p.state IN ('FAILED', 'COMPENSATED');

-- 3. webhook dead letters: outbox rows unpublished beyond the threshold.
--    The outbox has no attempts/error columns; attempts is 0 and
--    last_error states the threshold — documented, not fabricated.
CREATE OR REPLACE VIEW ops_webhook_deadletters AS
SELECT o.id::text AS delivery_id,
       o.tenant_id::text AS tenant,
       o.event_type,
       0 AS attempts,
       'unpublished beyond 10-minute threshold' AS last_error,
       o.created_at AS failed_at
FROM outbox o
WHERE o.published_at IS NULL
  AND o.created_at < now() - interval '10 minutes';

-- 4. hypercare window (NEW TABLE — nothing tracks cutover health today).
CREATE TABLE IF NOT EXISTS tenant_hypercare (
    tenant_id       uuid PRIMARY KEY REFERENCES tenants(id),
    cutover_at      timestamptz NOT NULL DEFAULT now(),
    clean_nights    integer NOT NULL DEFAULT 0,
    required_nights integer NOT NULL DEFAULT 7,
    had_drift       boolean NOT NULL DEFAULT false,
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE OR REPLACE VIEW ops_hypercare_watch AS
SELECT t.slug AS tenant_slug,
       h.cutover_at,
       h.clean_nights,
       h.required_nights,
       h.had_drift
FROM tenant_hypercare h
JOIN tenants t ON t.id = h.tenant_id;

-- 5. DSAR request register (NEW TABLE — statutory deadline tracking).
CREATE TABLE IF NOT EXISTS dsar_requests (
    request_id  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    client_id   uuid NOT NULL REFERENCES clients(id),
    received_at timestamptz NOT NULL DEFAULT now(),
    deadline    timestamptz NOT NULL DEFAULT (now() + interval '30 days'),
    status      text NOT NULL DEFAULT 'received'
                CHECK (status IN ('received','in_progress','complete','rejected')),
    evidence    jsonb NOT NULL DEFAULT '{}',
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE OR REPLACE VIEW ops_dsar_requests AS
SELECT request_id,
       client_id,
       tenant_id::text AS tenant,
       received_at,
       deadline,
       status
FROM dsar_requests;

-- RLS parity with the rest of the schema (app.tenant_id scoping).
ALTER TABLE tenant_hypercare ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_hypercare
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid);
ALTER TABLE dsar_requests ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON dsar_requests
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid);
