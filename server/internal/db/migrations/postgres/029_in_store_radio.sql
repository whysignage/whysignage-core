ALTER TABLE devices ADD COLUMN IF NOT EXISTS device_mode TEXT NOT NULL DEFAULT 'signage';
ALTER TABLE devices ADD COLUMN IF NOT EXISTS billing_profile TEXT NOT NULL DEFAULT 'screen';
ALTER TABLE devices ADD COLUMN IF NOT EXISTS audio_profile_id TEXT NOT NULL DEFAULT '';

ALTER TABLE device_groups ADD COLUMN IF NOT EXISTS audio_profile_id TEXT NOT NULL DEFAULT '';

ALTER TABLE media_assets ADD COLUMN IF NOT EXISTS loudness_lufs DOUBLE PRECISION;

ALTER TABLE proof_of_play ADD COLUMN IF NOT EXISTS jingle_id TEXT NOT NULL DEFAULT '';
ALTER TABLE proof_of_play ADD COLUMN IF NOT EXISTS strategy_used TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS audio_profiles (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	config_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audio_profiles_workspace ON audio_profiles(workspace_id, name);
CREATE INDEX IF NOT EXISTS idx_devices_audio_profile ON devices(workspace_id, audio_profile_id);
