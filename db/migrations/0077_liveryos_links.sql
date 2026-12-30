-- Each business's own LiveryOS fleet (2026-12-30), set up when the business is approved. Platform-level: no tenant RLS.
-- doc holds the fleet id, market and the partner key sealed with AES-GCM (never in clear).
CREATE TABLE IF NOT EXISTS liveryos_links (
    tenant_id  uuid PRIMARY KEY,
    fleet_id   text NOT NULL,
    doc        jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT liveryos_links_fleet UNIQUE (fleet_id)
);
