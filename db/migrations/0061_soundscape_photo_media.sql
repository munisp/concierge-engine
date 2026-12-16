-- 2026-12-16: photo songs store the rider's photo in tenant_media as kind 'soundscape_photo' (the song's cover; deleted
-- with the audio after the ride). It is never listed in the media library (List filters to hero/service/misc).
ALTER TABLE tenant_media DROP CONSTRAINT IF EXISTS tenant_media_kind_type_check;
ALTER TABLE tenant_media ADD CONSTRAINT tenant_media_kind_type_check CHECK (
    (kind IN ('hero', 'service', 'misc', 'soundscape_photo') AND content_type IN ('image/jpeg', 'image/png', 'image/webp'))
    OR (kind = 'soundscape' AND content_type = 'audio/mpeg'));
