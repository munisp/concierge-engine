-- DDPortugal FLT-01 / FLT-02: vehicle capacity and features; the chauffeur's e-mail (job e-mails, DSP-02)
-- and the vehicles a chauffeur may drive (empty = any).
ALTER TABLE fleet_resources ADD COLUMN IF NOT EXISTS capacity int NOT NULL DEFAULT 0;
ALTER TABLE fleet_resources ADD COLUMN IF NOT EXISTS features jsonb NOT NULL DEFAULT '[]';
ALTER TABLE crew_members ADD COLUMN IF NOT EXISTS email text NOT NULL DEFAULT '';
ALTER TABLE crew_members ADD COLUMN IF NOT EXISTS vehicle_ids jsonb NOT NULL DEFAULT '[]';
