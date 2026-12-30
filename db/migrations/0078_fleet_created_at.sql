-- When a car or chauffeur was added (2026-12-31), so the Fleet page can show the newest first.
-- Rows that existed before this get the migration time.
ALTER TABLE fleet_resources ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE crew_members ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();
