package config

import _ "embed"

// DefaultPluginEntitlementsYAML embeds the canonical declarative feature-gating matrix.
//
//go:embed plugin_entitlements.yaml
var DefaultPluginEntitlementsYAML []byte
