-- DDPortugal fleet release (2026-12-22): vehicle/chauffeur records (expiries, maintenance, downtime),
-- chauffeur shifts, and a trip log (status times, problems reported, distance).

CREATE TABLE IF NOT EXISTS fleet_records (
    tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    id           uuid NOT NULL,
    subject_kind text NOT NULL CHECK (subject_kind IN ('vehicle', 'chauffeur')),
    subject_id   text NOT NULL,
    kind         text NOT NULL,
    title        text NOT NULL DEFAULT '',
    reference    text NOT NULL DEFAULT '',
    expires_at   timestamptz,
    start_at     timestamptz,
    end_at       timestamptz,
    downtime     boolean NOT NULL DEFAULT false,
    cost_minor   bigint NOT NULL DEFAULT 0,
    currency     text NOT NULL DEFAULT '',
    note         text NOT NULL DEFAULT '',
    created_by   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS fleet_records_subject ON fleet_records (tenant_id, subject_kind, subject_id);

CREATE TABLE IF NOT EXISTS crew_shifts (
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    id         uuid NOT NULL,
    crew_id    text NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('shift', 'off', 'leave')),
    start_at   timestamptz NOT NULL,
    end_at     timestamptz NOT NULL CHECK (end_at > start_at),
    note       text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS crew_shifts_time ON crew_shifts (tenant_id, start_at);

CREATE TABLE IF NOT EXISTS trip_log (
    tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    id            uuid NOT NULL,
    assignment_id text NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('status', 'exception', 'distance')),
    value         text NOT NULL,
    note          text NOT NULL DEFAULT '',
    by_whom       text NOT NULL DEFAULT '',
    at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS trip_log_assignment ON trip_log (tenant_id, assignment_id);

ALTER TABLE fleet_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE fleet_records FORCE ROW LEVEL SECURITY;
CREATE POLICY fleet_records_tenant_isolation ON fleet_records
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

ALTER TABLE crew_shifts ENABLE ROW LEVEL SECURITY;
ALTER TABLE crew_shifts FORCE ROW LEVEL SECURITY;
CREATE POLICY crew_shifts_tenant_isolation ON crew_shifts
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

ALTER TABLE trip_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE trip_log FORCE ROW LEVEL SECURITY;
CREATE POLICY trip_log_tenant_isolation ON trip_log
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
