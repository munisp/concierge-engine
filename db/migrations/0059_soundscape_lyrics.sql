-- 2026-12-16: riders can ask for "a song about my ride" instead of the instrumental soundtrack. The music service
-- writes the lyrics; they are kept with the render so the rider sees what is sung. '' = instrumental.
ALTER TABLE soundscapes ADD COLUMN IF NOT EXISTS lyrics text NOT NULL DEFAULT '';
