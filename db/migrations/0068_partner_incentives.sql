-- DDPortugal INC-01..04 (2026-12-22): partner targets and growth credits.

CREATE TABLE IF NOT EXISTS partner_targets (
    tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    partner_id     text NOT NULL,
    period         text NOT NULL,
    target_minor   bigint NOT NULL DEFAULT 0 CHECK (target_minor >= 0),
    baseline_minor bigint CHECK (baseline_minor >= 0),
    currency       text NOT NULL DEFAULT '',
    note           text NOT NULL DEFAULT '',
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, partner_id, period)
);

CREATE TABLE IF NOT EXISTS incentive_awards (
    tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    id             uuid NOT NULL,
    partner_id     text NOT NULL,
    period         text NOT NULL,
    tier           text NOT NULL,
    actual_minor   bigint NOT NULL,
    baseline_minor bigint NOT NULL,
    growth_pct     double precision NOT NULL,
    credit_minor   bigint NOT NULL CHECK (credit_minor >= 0),
    currency       text NOT NULL,
    folio_id       text NOT NULL DEFAULT '',
    status         text NOT NULL CHECK (status IN ('applied', 'pending')),
    created_by     text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    applied_at     timestamptz,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, partner_id, period)
);

ALTER TABLE partner_targets ENABLE ROW LEVEL SECURITY;
ALTER TABLE partner_targets FORCE ROW LEVEL SECURITY;
CREATE POLICY partner_targets_tenant_isolation ON partner_targets
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);

ALTER TABLE incentive_awards ENABLE ROW LEVEL SECURITY;
ALTER TABLE incentive_awards FORCE ROW LEVEL SECURITY;
CREATE POLICY incentive_awards_tenant_isolation ON incentive_awards
    USING (tenant_id = current_setting('app.tenant_id')::uuid)
    WITH CHECK (tenant_id = current_setting('app.tenant_id')::uuid);
