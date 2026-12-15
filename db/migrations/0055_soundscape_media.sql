-- Ride soundscapes (Phase 59) store their audio as tenant_media kind 'soundscape', audio/mpeg. The original
-- checks (0023) allowed only image kinds and image types, so every render failed to save with the Postgres store
-- ("media-store: ... tenant_media_content_type_check"), found 2026-12-15 when a real music provider was connected.
-- One combined rule: soundscapes are MP3, everything else is still an image (uploads stay image-only).
ALTER TABLE tenant_media DROP CONSTRAINT IF EXISTS tenant_media_content_type_check;
ALTER TABLE tenant_media DROP CONSTRAINT IF EXISTS tenant_media_kind_check;
ALTER TABLE tenant_media DROP CONSTRAINT IF EXISTS tenant_media_kind_type_check;
ALTER TABLE tenant_media ADD CONSTRAINT tenant_media_kind_type_check CHECK (
    (kind IN ('hero', 'service', 'misc') AND content_type IN ('image/jpeg', 'image/png', 'image/webp'))
    OR (kind = 'soundscape' AND content_type = 'audio/mpeg'));
