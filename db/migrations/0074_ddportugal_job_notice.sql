-- DDPortugal DSP-02: the chauffeur's job e-mail is recorded with the booking's other e-mails.
ALTER TABLE booking_notices DROP CONSTRAINT IF EXISTS booking_notices_kind_check;
ALTER TABLE booking_notices ADD CONSTRAINT booking_notices_kind_check
    CHECK (kind IN ('confirmation', 'chauffeur', 'cancellation', 'on_the_way', 'arrived', 'changed', 'job'));
