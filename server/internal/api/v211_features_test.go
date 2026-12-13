package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV211ExternalPluginUpgradePreservesConfigAndBulkReboot(t *testing.T) {
	h, repo, _ := newTestServer(t)
	token := setupAdminToken(t, h)
	ctx := context.Background()
	ws, err := repo.GetDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("get default workspace: %v", err)
	}

	// 1. Install external plugin passing both plugin_id and manifest (v1.0.0)
	v1Manifest := plugin.Manifest{
		ID:          "com.community.weather-ticker",
		Name:        "External Weather Ticker",
		Version:     "1.0.0",
		Author:      "Community",
		License:     "MIT",
		Description: "Custom community ticker",
		Categories:  []string{"widgets"},
		Permissions: []string{"events.emit"},
		Layers: plugin.Layers{
			ClientWidget: &plugin.ClientWidgetLayer{Entrypoint: "index.html"},
		},
	}
	inst1 := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", token, map[string]any{
		"plugin_id": v1Manifest.ID,
		"manifest":  v1Manifest,
	})
	if inst1.Code != http.StatusCreated {
		t.Fatalf("external plugin v1.0.0 install failed: %d %s", inst1.Code, inst1.Body.String())
	}

	// Configure plugin -> {"api_key":"secret"}
	cfgRec := doJSON(t, h, http.MethodPut, "/api/v1/plugins/"+v1Manifest.ID+"/config", token, map[string]any{
		"config": map[string]string{"api_key": "secret"},
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("update plugin config failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	// Upgrade 1-click to v2.0.0 passing plugin_id + new manifest
	v2Manifest := v1Manifest
	v2Manifest.Version = "2.0.0"
	upRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", token, map[string]any{
		"plugin_id": v2Manifest.ID,
		"manifest":  v2Manifest,
	})
	if upRec.Code != http.StatusCreated {
		t.Fatalf("plugin upgrade v2.0.0 failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var updatedPlugin db.InstalledPlugin
	_ = json.Unmarshal(upRec.Body.Bytes(), &updatedPlugin)
	if updatedPlugin.Version != "2.0.0" || strings.Contains(updatedPlugin.ConfigJSON, `"api_key":"secret"`) {
		t.Fatalf("expected upgraded plugin v2.0.0 without returning the credential, got %+v", updatedPlugin)
	}

	storedConfig, err := repo.GetInstalledPlugin(t.Context(), ws.ID, v2Manifest.ID)
	if err != nil || !strings.Contains(storedConfig.ConfigJSON, "secret") {
		t.Fatalf("expected stored configuration to preserve the credential: %v", err)
	}

	// 2. Bulk reboot action on approved devices
	for _, id := range []string{"dev-bulk-reb-1", "dev-bulk-reb-2"} {
		if err := repo.UpsertPendingDevice(ctx, &db.Device{
			ID: id, WorkspaceID: ws.ID, Name: id, Hostname: id,
			OSType: "linux", Resolution: "1920x1080", PubEd25519: "pk-" + id,
			PairingStatus: "pending", Status: "online", TelemetryJSON: "{}",
		}); err != nil {
			t.Fatal(err)
		}
		if err := repo.ApproveDevice(ctx, id, id, "", ""); err != nil {
			t.Fatal(err)
		}
	}

	bulkRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/bulk", token, map[string]any{
		"device_ids": []string{"dev-bulk-reb-1", "dev-bulk-reb-2"},
		"action":     "reboot",
	})
	if bulkRec.Code != http.StatusOK {
		t.Fatalf("bulk reboot failed: %d %s", bulkRec.Code, bulkRec.Body.String())
	}
	var bulkRes struct {
		Action  string   `json:"action"`
		Updated []string `json:"updated"`
	}
	_ = json.Unmarshal(bulkRec.Body.Bytes(), &bulkRes)
	if bulkRes.Action != "reboot" || len(bulkRes.Updated) != 2 {
		t.Fatalf("unexpected bulk reboot response: %+v", bulkRes)
	}

	logsRec := doJSON(t, h, http.MethodGet, "/api/v1/audit-logs", token, nil)
	logsBody := logsRec.Body.String()
	if !strings.Contains(logsBody, "PLUGIN_UPDATED") || !strings.Contains(logsBody, "FLEET_BULK_ACTION") {
		t.Fatalf("expected PLUGIN_UPDATED and FLEET_BULK_ACTION in audit logs, got %s", logsBody)
	}
}
