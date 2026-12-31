-- Register your business + New business (2026-12-30). Platform-level, not a tenant's data: no tenant RLS.
CREATE TABLE IF NOT EXISTS business_registrations (
    id         uuid PRIMARY KEY,
    email      text NOT NULL,
    status     text NOT NULL,
    doc        jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS business_registrations_status ON business_registrations (status, created_at DESC);
CREATE INDEX IF NOT EXISTS business_registrations_email ON business_registrations (lower(email));
