package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV214MultiTenantPluginIsolation(t *testing.T) {
	h, repo, _ := newTestServer(t)
	tokenA := setupAdminToken(t, h)
	_, tokenB := seedSecondaryWorkspaceAndToken(t, h, repo, "Tenant Beta", "en", "beta-admin@whysignage.com")

	const pluginID = "com.whysignage.ai-audience-counter"

	// Install same plugin ID in both Tenant A and Tenant B
	instA := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", tokenA, map[string]string{"plugin_id": pluginID})
	if instA.Code != http.StatusCreated {
		t.Fatalf("install plugin in tenant A failed: %d %s", instA.Code, instA.Body.String())
	}
	instB := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", tokenB, map[string]string{"plugin_id": pluginID})
	if instB.Code != http.StatusCreated {
		t.Fatalf("install plugin in tenant B failed: %d %s", instB.Code, instB.Body.String())
	}

	// Update config independently in A and B
	cfgA := doJSON(t, h, http.MethodPut, "/api/v1/plugins/"+pluginID+"/config", tokenA, map[string]any{
		"config": map[string]string{"zone": "Lobby-A"},
	})
	if cfgA.Code != http.StatusOK {
		t.Fatalf("update config A failed: %d %s", cfgA.Code, cfgA.Body.String())
	}
	cfgB := doJSON(t, h, http.MethodPut, "/api/v1/plugins/"+pluginID+"/config", tokenB, map[string]any{
		"config": map[string]string{"zone": "Lobby-B"},
	})
	if cfgB.Code != http.StatusOK {
		t.Fatalf("update config B failed: %d %s", cfgB.Code, cfgB.Body.String())
	}

	// Disable Tenant B's copy and confirm Tenant A remains enabled with its own config
	togB := doJSON(t, h, http.MethodPatch, "/api/v1/plugins/"+pluginID+"/toggle", tokenB, map[string]bool{"enabled": false})
	if togB.Code != http.StatusOK {
		t.Fatalf("toggle B failed: %d %s", togB.Code, togB.Body.String())
	}

	listARec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", tokenA, nil)
	var listA []db.InstalledPlugin
	_ = json.Unmarshal(listARec.Body.Bytes(), &listA)
	if len(listA) != 1 || !listA[0].Enabled || !strings.Contains(listA[0].ConfigJSON, "Lobby-A") {
		t.Fatalf("tenant A plugin state corrupted by tenant B mutations: %+v", listA)
	}

	listBRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", tokenB, nil)
	var listB []db.InstalledPlugin
	_ = json.Unmarshal(listBRec.Body.Bytes(), &listB)
	if len(listB) != 1 || listB[0].Enabled || !strings.Contains(listB[0].ConfigJSON, "Lobby-B") {
		t.Fatalf("tenant B plugin state unexpected: %+v", listB)
	}

	// Uninstall Tenant B's copy and verify Tenant A's plugin is preserved
	delB := doJSON(t, h, http.MethodDelete, "/api/v1/plugins/"+pluginID, tokenB, nil)
	if delB.Code != http.StatusNoContent {
		t.Fatalf("delete B failed: %d %s", delB.Code, delB.Body.String())
	}

	listBAfter := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", tokenB, nil)
	var listBEmpty []db.InstalledPlugin
	_ = json.Unmarshal(listBAfter.Body.Bytes(), &listBEmpty)
	if len(listBEmpty) != 0 {
		t.Fatalf("expected 0 plugins in tenant B after uninstall, got %d", len(listBEmpty))
	}

	listAAfter := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", tokenA, nil)
	var listAStill []db.InstalledPlugin
	_ = json.Unmarshal(listAAfter.Body.Bytes(), &listAStill)
	if len(listAStill) != 1 || !strings.Contains(listAStill[0].ConfigJSON, "Lobby-A") {
		t.Fatalf("expected tenant A plugin preserved after tenant B uninstall, got %+v", listAStill)
	}
}

