-- v2.54.3: Encrypt workspace X25519 private key at rest alongside Ed25519 and ML-DSA-65
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS server_priv_x25519_enc TEXT NOT NULL DEFAULT '';
