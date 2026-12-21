-- DDPortugal (2026-12-21): guest e-mails (confirmation, chauffeur details, cancellation) and the details they carry.

ALTER TABLE fleet_resources ADD COLUMN IF NOT EXISTS plate text NOT NULL DEFAULT '';
ALTER TABLE crew_members ADD COLUMN IF NOT EXISTS phone text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS notice_settings (
    tenant_id  uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    settings   jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS booking_notices (
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    booking_id uuid NOT NULL,
    key        text NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('confirmation', 'chauffeur', 'cancellation')),
    lang       text NOT NULL,
    recipients jsonb NOT NULL DEFAULT '[]',
    status     text NOT NULL,
    subject    text NOT NULL,
    sent_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, booking_id, key)
);

ALTER TABLE notice_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE notice_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY notice_settings_tenant_isolation ON notice_settings
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

ALTER TABLE booking_notices ENABLE ROW LEVEL SECURITY;
ALTER TABLE booking_notices FORCE ROW LEVEL SECURITY;
CREATE POLICY booking_notices_tenant_isolation ON booking_notices
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
