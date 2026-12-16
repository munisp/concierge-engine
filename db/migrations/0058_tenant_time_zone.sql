-- 0058 (2026-12-16): each business keeps its own time zone (IANA name, e.g. Europe/Lisbon).
-- Until now core-api kept none and the console showed every time in the viewer's computer zone, so a
-- Lisbon business looked at from Lagos saw its rides an hour late, and a pick-up typed in the console was
-- read in the typist's zone. Existing businesses get the zone that matches their catalog currency (the
-- same table core-api's public request form already used); '' means "not set" and core-api falls back to
-- that table at read time.
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS time_zone text NOT NULL DEFAULT '';

DO $$
DECLARE t uuid; cur text; zone text;
BEGIN
  FOR t IN SELECT id FROM tenants WHERE time_zone = '' LOOP
    -- catalog_services is row-level secured: read it as that business.
    PERFORM set_config('app.tenant_id', t::text, true);
    SELECT upper(currency) INTO cur FROM catalog_services WHERE tenant_id = t ORDER BY active DESC, id LIMIT 1;
    zone := CASE cur
      WHEN 'NGN' THEN 'Africa/Lagos'   WHEN 'EUR' THEN 'Europe/Lisbon' WHEN 'GBP' THEN 'Europe/London'
      WHEN 'AED' THEN 'Asia/Dubai'     WHEN 'GHS' THEN 'Africa/Accra'  WHEN 'KES' THEN 'Africa/Nairobi'
      WHEN 'ZAR' THEN 'Africa/Johannesburg' WHEN 'USD' THEN 'America/New_York'
      ELSE '' END;
    IF zone <> '' THEN
      UPDATE tenants SET time_zone = zone WHERE id = t;
      RAISE NOTICE 'tenant %: time zone %', t, zone;
    END IF;
  END LOOP;
  PERFORM set_config('app.tenant_id', '', true);
END $$;
