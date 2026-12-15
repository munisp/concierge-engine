-- 0057 (2026-12-15): chauffeurs must be vetted before they can be assigned (business decision: everyone is
-- vetted, partners and drivers alike). New crew members start unvetted; a staff member marks them vetted.
-- Crew that already existed were added by the business's own staff and have been driving: they are kept
-- vetted so live dispatch doesn't stop. Unvet any of them from the dispatch board if needed.
ALTER TABLE crew_members ADD COLUMN IF NOT EXISTS vetted boolean NOT NULL DEFAULT false;
ALTER TABLE crew_members ADD COLUMN IF NOT EXISTS vetted_at timestamptz;

-- crew_members is tenant-walled with FORCE ROW LEVEL SECURITY and migrations run as the app role, so the
-- grandfathering runs tenant by tenant (a plain UPDATE would match no rows).
DO $$
DECLARE t uuid; n bigint;
BEGIN
  FOR t IN SELECT id FROM tenants LOOP
    PERFORM set_config('app.tenant_id', t::text, true);
    UPDATE crew_members SET vetted = true, vetted_at = now() WHERE tenant_id = t AND NOT vetted AND vetted_at IS NULL;
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n > 0 THEN RAISE NOTICE 'tenant %: % existing chauffeur(s) kept vetted', t, n; END IF;
  END LOOP;
  PERFORM set_config('app.tenant_id', '', true);
END $$;
