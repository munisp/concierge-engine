-- DDPortugal CON-01..04 (2026-12-30): supplier terms, experiences and experiences booked (add-ons).
CREATE TABLE IF NOT EXISTS supplier_terms (
    tenant_id  uuid NOT NULL,
    partner_id uuid NOT NULL,
    doc        jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, partner_id)
);
CREATE TABLE IF NOT EXISTS experiences (
    tenant_id   uuid NOT NULL,
    id          uuid NOT NULL,
    supplier_id uuid NOT NULL,
    doc         jsonb NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);
CREATE TABLE IF NOT EXISTS experience_bookings (
    tenant_id     uuid NOT NULL,
    id            uuid NOT NULL,
    experience_id uuid NOT NULL,
    booking_id    uuid,
    slot_at       timestamptz NOT NULL,
    guests        int NOT NULL CHECK (guests > 0),
    status        text NOT NULL CHECK (status IN ('BOOKED','CANCELLED')),
    doc           jsonb NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS experience_bookings_slot ON experience_bookings (tenant_id, experience_id, slot_at);
CREATE INDEX IF NOT EXISTS experience_bookings_booking ON experience_bookings (tenant_id, booking_id);
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['supplier_terms','experiences','experience_bookings'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON %I', t || '_tenant_isolation', t);
    EXECUTE format('CREATE POLICY %I ON %I USING (tenant_id = current_setting(''app.tenant_id'')::uuid) WITH CHECK (tenant_id = current_setting(''app.tenant_id'')::uuid)', t || '_tenant_isolation', t);
  END LOOP;
END $$;
