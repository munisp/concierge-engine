-- DDPortugal gaps wave 2 (2026-12-30): TRK-06 the provider's message id on each guest e-mail, so delivery
-- reports (delivered / failed) can be matched to it.
ALTER TABLE booking_notices ADD COLUMN IF NOT EXISTS external_ref text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS booking_notices_recent ON booking_notices (tenant_id, sent_at);
