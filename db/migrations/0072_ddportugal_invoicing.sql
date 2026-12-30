-- DDPortugal FIN-07 (2026-12-30): who is invoiced (legal name, tax number, address) and the number the certified
-- invoicing software gave each statement or direct booking.
CREATE TABLE IF NOT EXISTS billing_details (
    tenant_id  uuid NOT NULL,
    party_id   uuid NOT NULL,
    doc        jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, party_id)
);
CREATE TABLE IF NOT EXISTS invoice_refs (
    tenant_id  uuid NOT NULL,
    doc_kind   text NOT NULL CHECK (doc_kind IN ('statement','booking')),
    doc_id     uuid NOT NULL,
    doc        jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, doc_kind, doc_id)
);
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['billing_details','invoice_refs'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS %I ON %I', t || '_tenant_isolation', t);
    EXECUTE format('CREATE POLICY %I ON %I USING (tenant_id = current_setting(''app.tenant_id'')::uuid) WITH CHECK (tenant_id = current_setting(''app.tenant_id'')::uuid)', t || '_tenant_isolation', t);
  END LOOP;
END $$;
