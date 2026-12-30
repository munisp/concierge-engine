-- DDPortugal guest e-mails (2026-12-30): the chauffeur's photo shown in the "chauffeur assigned" e-mail.
ALTER TABLE crew_members ADD COLUMN IF NOT EXISTS photo_url text NOT NULL DEFAULT '';
