package db

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func capJSONOrEmpty(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "{}"
	}
	return trimmed
}

func hydrateDeviceCapabilities(d *Device) {
	if d == nil {
		return
	}
	raw := strings.TrimSpace(d.CapabilitiesJSON)
	if raw != "" && raw != "{}" {
		var spec protocol.DeviceCapabilitiesSpec
		if json.Unmarshal([]byte(raw), &spec) == nil {
			env := protocol.DeviceCapabilitiesEnvelope{
				Platform:      d.Platform,
				RuntimeEngine: d.RuntimeEngine,
				Capabilities:  spec,
			}
			if env.Platform == "" {
				env.Platform = protocol.DefaultCapabilitiesForPlatform(d.OSType).Platform
			}
			d.Platform = env.Platform
			d.DeviceCapabilities = &env
			return
		}
		var fullEnv protocol.DeviceCapabilitiesEnvelope
		if json.Unmarshal([]byte(raw), &fullEnv) == nil && fullEnv.Platform != "" {
			if d.Platform == "" {
				d.Platform = fullEnv.Platform
			}
			if d.RuntimeEngine == "" {
				d.RuntimeEngine = fullEnv.RuntimeEngine
			}
			d.DeviceCapabilities = &fullEnv
			return
		}
	}

	def := protocol.DefaultCapabilitiesForPlatform(d.OSType)
	if d.Platform != "" {
		def.Platform = d.Platform
	} else {
		d.Platform = def.Platform
	}
	if d.RuntimeEngine != "" {
		def.RuntimeEngine = d.RuntimeEngine
	} else {
		d.RuntimeEngine = def.RuntimeEngine
	}
	d.DeviceCapabilities = &def
}

// UpdateDeviceCapabilities stores the live capability envelope reported via pairing or telemetry.
func (r *Repository) UpdateDeviceCapabilities(ctx context.Context, deviceID string, env protocol.DeviceCapabilitiesEnvelope) error {
	specBytes, err := json.Marshal(env.Capabilities)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `
		UPDATE devices
		SET platform = COALESCE(NULLIF(?, ''), platform),
		    runtime_engine = COALESCE(NULLIF(?, ''), runtime_engine),
		    capabilities_json = ?
		WHERE id = ?`,
		strings.TrimSpace(env.Platform),
		strings.TrimSpace(env.RuntimeEngine),
		string(specBytes),
		deviceID,
	)
	return err
}
