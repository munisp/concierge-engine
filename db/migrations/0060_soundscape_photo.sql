-- 2026-12-16: "a song about me" from a photo (like the reel: a song about how the rider looks). The photo is taken
-- by the rider (selfie on the tracking page) or by the chauffeur once the rider agrees, kept as the track's cover
-- art and deleted with the audio after the ride. tone: hype (flattering) | roast (playful); '' = no photo song.
ALTER TABLE soundscapes ADD COLUMN IF NOT EXISTS photo_media_id text NOT NULL DEFAULT '';
ALTER TABLE soundscapes ADD COLUMN IF NOT EXISTS photo_by text NOT NULL DEFAULT '';
ALTER TABLE soundscapes ADD COLUMN IF NOT EXISTS tone text NOT NULL DEFAULT '';
