-- Phase AR: affiliate settlement statement projection.
-- LiveryOS emits affiliate.statement_ready (weekly statements job); CE
-- folds each into this table so operators can query statement history
-- without calling back into LiveryOS. Same platform-level no-RLS
-- discipline as the other seam tables (Phase 75).
CREATE TABLE IF NOT EXISTS liveryos_affiliate_statements (
  statement_id   text PRIMARY KEY,
  tenant         text NOT NULL,
  partner_ref    text NOT NULL,
  line_count     int  NOT NULL,
  unpriced_count int  NOT NULL DEFAULT 0,
  nets           jsonb NOT NULL,           -- currency -> net minor, never blended
  markdown       text NOT NULL DEFAULT '',
  received_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS liveryos_affiliate_statements_partner_idx
  ON liveryos_affiliate_statements (tenant, partner_ref, received_at DESC);
