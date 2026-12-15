-- Ride soundscape upkeep (2026-12-15). A track's audio is removed 3 days after the ride's pick-up (30 days after it
-- was made when the ride has no pick-up time); the row stays as EXPIRED so the provenance (provider, AI-composed) is
-- kept and nothing claims audio that is gone. A re-render (POST /v1/bookings/{id}/soundscape) makes a new row.
ALTER TABLE soundscapes DROP CONSTRAINT IF EXISTS soundscapes_status_check;
ALTER TABLE soundscapes ADD CONSTRAINT soundscapes_status_check
    CHECK (status IN ('RENDERING', 'RENDERED', 'DEGRADED', 'FAILED', 'EXPIRED'));
-- the upkeep sweep reads by status, oldest first
CREATE INDEX IF NOT EXISTS idx_soundscapes_status ON soundscapes (tenant_id, status, updated_at);
