ALTER TABLE adv_eco_power_configs ADD COLUMN IF NOT EXISTS timezone TEXT NOT NULL DEFAULT 'UTC';

ALTER TABLE adv_comms_bridges ADD COLUMN IF NOT EXISTS oauth_tenant_id TEXT NOT NULL DEFAULT '';
ALTER TABLE adv_comms_bridges ADD COLUMN IF NOT EXISTS oauth_client_id TEXT NOT NULL DEFAULT '';
ALTER TABLE adv_comms_bridges ADD COLUMN IF NOT EXISTS oauth_client_secret_enc TEXT NOT NULL DEFAULT '';
ALTER TABLE adv_comms_bridges ADD COLUMN IF NOT EXISTS oauth_scope TEXT NOT NULL DEFAULT '';
ALTER TABLE adv_comms_bridges ADD COLUMN IF NOT EXISTS oauth_token_expires_at TEXT NOT NULL DEFAULT '';
