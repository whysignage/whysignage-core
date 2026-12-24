package api

import (
	"testing"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestSuppliedPluginConfigSchema(t *testing.T) {
	existing := &db.InstalledPlugin{
		ManifestJSON: `{"settings_schema":[{"key":"mode","type":"select","options":["a","b"]},{"key":"n","type":"number","min":0,"max":10}]}`,
	}

	tests := []struct {
		name    string
		next    map[string]any
		wantErr bool
	}{
		{"valid_min_boundary", map[string]any{"mode": "a", "n": float64(0)}, false},
		{"valid_max_boundary", map[string]any{"mode": "b", "n": float64(10)}, false},
		{"valid_mid_and_unknown", map[string]any{"mode": "a", "n": float64(5.5), "extra": "ok", "num": float64(99)}, false},
		{"unknown_only", map[string]any{"unknown": true}, false},
		{"empty_config", map[string]any{}, false},
		{"reject_below_min", map[string]any{"n": float64(-0.0001)}, true},
		{"reject_above_max", map[string]any{"n": float64(10.0001)}, true},
		{"reject_number_wrong_type", map[string]any{"n": "5"}, true},
		{"reject_select_invalid_option", map[string]any{"mode": "c"}, true},
		{"reject_select_wrong_type", map[string]any{"mode": float64(1)}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSuppliedPluginConfigSchema(existing, "test-plugin", tc.next)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}
