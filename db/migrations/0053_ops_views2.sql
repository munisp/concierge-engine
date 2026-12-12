-- 0053_ops_views2.sql — n8n tranche 3 activation (ops/n8n/ flows 09–11).
--
-- One new view. No new tables: everything these flows need is derivable
-- from the existing payouts table (0002_phase2.sql).
--
-- Honesty notes:
-- - ops_stuck_payouts is STATELESS like its 0052 siblings: a payout that
--   moves to SETTLED/COMPENSATED/FAILED simply leaves the view. Recovery
--   is absence, not a flag.
-- - Thresholds are deliberately conservative (IN_FLIGHT 1h, QUOTED/
--   PENDING 24h) so a slow-but-progressing rail does not page ops. A
--   payout appears here only when no state change has happened beyond
--   the rail's own expected window.
-- - COMPENSATED is terminal-human and already covered by
--   ops_failed_sagas; this view covers the *silent* failure mode: stuck
--   with no error at all.

CREATE OR REPLACE VIEW ops_stuck_payouts AS
SELECT p.id::text AS payout_id,
       p.tenant_id::text AS tenant,
       p.booking_id::text AS booking_id,
       lower(p.state) AS state,
       p.amount_minor,
       p.currency,
       p.rail,
       p.updated_at AS stuck_since,
       now() - p.updated_at AS stuck_for
FROM payouts p
WHERE (p.state = 'IN_FLIGHT' AND p.updated_at < now() - interval '1 hour')
   OR (p.state = 'QUOTED'    AND p.updated_at < now() - interval '24 hours')
   OR (p.state = 'PENDING'   AND p.updated_at < now() - interval '24 hours');
