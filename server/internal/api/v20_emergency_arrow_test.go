package api_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestV20EmergencyArrowDirectionConfigAndManifest(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Uscita Nord")

	// Reject invalid direction values
	badRes := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", token, map[string]any{
		"rotation_degrees":          0,
		"master_volume":             80,
		"bandwidth_kbps":            0,
		"emergency_arrow_direction": "diagonal",
	})
	if badRes.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for invalid direction, got %d %s", badRes.Code, badRes.Body.String())
	}

	// Persist valid 8-way direction ("up_right")
	okRes := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", token, map[string]any{
		"rotation_degrees":          0,
		"master_volume":             80,
		"bandwidth_kbps":            0,
		"emergency_arrow_direction": "up_right",
	})
	if okRes.Code != http.StatusOK {
		t.Fatalf("expected 200 OK saving emergency arrow, got %d %s", okRes.Code, okRes.Body.String())
	}

	// Signed manifest includes emergency_arrow_direction
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("manifest fetch failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	raw, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(raw, &man)
	if man.DeviceConfig == nil || man.DeviceConfig.EmergencyArrowDirection != "up_right" {
		t.Fatalf("expected emergency_arrow_direction=up_right in manifest, got %+v", man.DeviceConfig)
	}

	// Clearing back to empty omits emergency_arrow_direction
	clearRes := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", token, map[string]any{
		"rotation_degrees":          0,
		"master_volume":             80,
		"bandwidth_kbps":            0,
		"emergency_arrow_direction": "",
	})
	if clearRes.Code != http.StatusOK {
		t.Fatalf("expected 200 OK clearing emergency arrow, got %d", clearRes.Code)
	}
	man2Rec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env2 protocol.SignedManifestEnvelope
	_ = json.Unmarshal(man2Rec.Body.Bytes(), &env2)
	raw2, _ := base64.StdEncoding.DecodeString(env2.ManifestBytesB64)
	var man2 protocol.Manifest
	_ = json.Unmarshal(raw2, &man2)
	if man2.DeviceConfig == nil || man2.DeviceConfig.EmergencyArrowDirection != "" {
		t.Fatalf("expected empty emergency_arrow_direction after clear, got %+v", man2.DeviceConfig)
	}
}
