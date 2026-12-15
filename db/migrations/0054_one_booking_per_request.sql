-- 0054_one_booking_per_request.sql — a request is booked at most once.
--
-- Simultaneous confirms of one request (a partner desk double-submit, a
-- retried call) each created a booking — and each booking went onto the
-- partner's monthly statement. Confirm now returns the existing booking;
-- this index is the database's own guarantee behind it.
--
-- Rows that already broke the rule are KEPT (never deleted: they may sit on
-- statements and in the ledger) but marked state='DUPLICATE', oldest
-- booking of each request staying CONFIRMED. Bookings are tenant-walled
-- with FORCE ROW LEVEL SECURITY, so the marking runs tenant by tenant.

DO $$
DECLARE t uuid; n bigint;
BEGIN
  FOR t IN SELECT id FROM tenants LOOP
    PERFORM set_config('app.tenant_id', t::text, true);
    UPDATE bookings b SET state = 'DUPLICATE'
      FROM (SELECT id, row_number() OVER (PARTITION BY request_id ORDER BY created_at, id) AS rn
              FROM bookings WHERE tenant_id = t AND state = 'CONFIRMED') d
     WHERE b.id = d.id AND d.rn > 1;
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n > 0 THEN RAISE NOTICE 'tenant %: % duplicate booking(s) marked DUPLICATE', t, n; END IF;
  END LOOP;
  PERFORM set_config('app.tenant_id', '', true);
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS bookings_one_confirmed_per_request
    ON bookings (tenant_id, request_id) WHERE state = 'CONFIRMED';
