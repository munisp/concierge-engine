-- DDPortugal BKG-08 (2026-12-21): cancellation and no-show charges, one per booking, with the policy as it stood.

CREATE TABLE IF NOT EXISTS booking_cancellations (
    tenant_id       uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    booking_id      uuid NOT NULL,
    request_id      uuid NOT NULL,
    kind            text NOT NULL CHECK (kind IN ('late_cancellation', 'free_cancellation', 'no_show')),
    booking_minor   bigint NOT NULL,
    fee_pct         int NOT NULL CHECK (fee_pct BETWEEN 0 AND 100),
    fee_minor       bigint NOT NULL CHECK (fee_minor >= 0),
    currency        text NOT NULL,
    hours_to_pickup double precision NOT NULL,
    policy          text NOT NULL,
    billed_to       text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, booking_id)
);

ALTER TABLE booking_cancellations ENABLE ROW LEVEL SECURITY;
ALTER TABLE booking_cancellations FORCE ROW LEVEL SECURITY;

CREATE POLICY booking_cancellations_tenant_isolation ON booking_cancellations
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
