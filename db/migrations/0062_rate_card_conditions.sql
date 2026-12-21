-- DDPortugal PRT-04/PRT-08 (2026-12-21): rate-card conditions. Several cards per (partner, vertical), each
-- with optional conditions; the empty rule_key is the base card, so every existing card keeps working as is.

ALTER TABLE partner_rate_cards
    ADD COLUMN IF NOT EXISTS vehicle_class text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS valid_from    text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS valid_to      text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS days          text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS time_from     text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS time_to       text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS rule_key      text NOT NULL DEFAULT '';

ALTER TABLE partner_rate_cards DROP CONSTRAINT IF EXISTS partner_rate_cards_pkey;
ALTER TABLE partner_rate_cards ADD CONSTRAINT partner_rate_cards_pkey PRIMARY KEY (tenant_id, partner_id, vertical, rule_key);
