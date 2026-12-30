-- DDPortugal gaps (2026-12-30): FIN-06 disputed statements.
ALTER TABLE partner_folios ADD COLUMN IF NOT EXISTS disputes jsonb NOT NULL DEFAULT '[]';

-- TRK-05: trip and change e-mails.
ALTER TABLE booking_notices DROP CONSTRAINT IF EXISTS booking_notices_kind_check;
ALTER TABLE booking_notices ADD CONSTRAINT booking_notices_kind_check
    CHECK (kind IN ('confirmation', 'chauffeur', 'cancellation', 'on_the_way', 'arrived', 'changed'));

-- BKG-03: changes to a confirmed booking, with who, when, why and before/after.
CREATE TABLE IF NOT EXISTS booking_amendments (
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    id         uuid NOT NULL,
    booking_id uuid NOT NULL,
    actor      text NOT NULL,
    reason     text NOT NULL,
    changes    jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS booking_amendments_booking ON booking_amendments (tenant_id, booking_id, created_at);
ALTER TABLE booking_amendments ENABLE ROW LEVEL SECURITY;
ALTER TABLE booking_amendments FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS booking_amendments_tenant_isolation ON booking_amendments;
CREATE POLICY booking_amendments_tenant_isolation ON booking_amendments
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
