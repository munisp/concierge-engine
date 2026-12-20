-- DDPortugal DSP-07 (2026-12-21): in-house chauffeurs confirm the jobs they are given.

CREATE TABLE IF NOT EXISTS trip_acks (
    tenant_id       uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    assignment_id   uuid NOT NULL,
    crew_member_id  text NOT NULL DEFAULT '',
    acknowledged_at timestamptz NOT NULL DEFAULT now(),
    via             text NOT NULL CHECK (via IN ('button', 'trip_started')),
    PRIMARY KEY (tenant_id, assignment_id)
);

ALTER TABLE trip_acks ENABLE ROW LEVEL SECURITY;
ALTER TABLE trip_acks FORCE ROW LEVEL SECURITY;

CREATE POLICY trip_acks_tenant_isolation ON trip_acks
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
