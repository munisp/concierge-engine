-- DDPortugal Release 2 (2026-12-21): costs and extras per booking, and a general settings table
-- (profitability formula, partner desk limits; later releases add their own names).

CREATE TABLE IF NOT EXISTS booking_money (
    tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    id           uuid NOT NULL,
    booking_id   uuid NOT NULL,
    side         text NOT NULL CHECK (side IN ('cost', 'extra')),
    category     text NOT NULL,
    quantity     double precision NOT NULL DEFAULT 0,
    unit_minor   bigint NOT NULL DEFAULT 0,
    amount_minor bigint NOT NULL CHECK (amount_minor >= 0),
    currency     text NOT NULL,
    note         text NOT NULL DEFAULT '',
    on_statement boolean NOT NULL DEFAULT false,
    created_by   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS booking_money_booking ON booking_money (tenant_id, booking_id);

CREATE TABLE IF NOT EXISTS tenant_settings (
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name       text NOT NULL,
    settings   jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, name)
);

ALTER TABLE booking_money ENABLE ROW LEVEL SECURITY;
ALTER TABLE booking_money FORCE ROW LEVEL SECURITY;
CREATE POLICY booking_money_tenant_isolation ON booking_money
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

ALTER TABLE tenant_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_settings_tenant_isolation ON tenant_settings
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
