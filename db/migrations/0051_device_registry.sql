-- Gap 4: tenant-scoped push device token registry.
CREATE TABLE IF NOT EXISTS device_tokens (
  id         text PRIMARY KEY,
  tenant_id  text NOT NULL,
  client_id  text NOT NULL,
  token      text NOT NULL,
  platform   text NOT NULL DEFAULT 'ios',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, client_id, token)
);
CREATE INDEX IF NOT EXISTS device_tokens_client_idx ON device_tokens (tenant_id, client_id);
