package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func buildTestPluginZip(t *testing.T, version, dashHTML string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f1, _ := zw.Create("plugin.json")
	_, _ = f1.Write([]byte(`{
		"id":"com.acme.registrypanel",
		"name":"Acme Registry Panel",
		"version":"` + version + `",
		"description":"Signed registry multi-layer plugin",
		"author":"Acme",
		"license":"MIT",
		"min_core_version":"1.0.0",
		"categories":["widgets"],
		"permissions":["events.emit"],
		"layers":{
			"dashboard_ui":{"entrypoint":"dashboard/index.html","height_px":320},
			"client_widget":{"entrypoint":"widget/index.html","offline_bundle":true,"sdk_version":"2.6.0"}
		}
	}`))
	f2, _ := zw.Create("dashboard/index.html")
	_, _ = f2.Write([]byte(dashHTML))
	f3, _ := zw.Create("widget/index.html")
	_, _ = f3.Write([]byte(`<html><body><div>Widget ` + version + `</div></body></html>`))
	_ = zw.Close()

	zipBytes := buf.Bytes()
	sum := sha256.Sum256(zipBytes)
	return zipBytes, hex.EncodeToString(sum[:])
}

func TestV215SignedRegistryOneClickInstallAndConfigPreservation(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	pubReg, privReg, _ := wscrypto.GenerateEd25519KeyPair()
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64", wscrypto.EncodeBase64(pubReg))
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	zipV1, shaV1 := buildTestPluginZip(t, "1.0.0", "<html><body>Dash v1</body></html>")
	zipV2, shaV2 := buildTestPluginZip(t, "2.0.0", "<html><body>Dash v2</body></html>")

	signedRegEnv, _ := plugin.SignRegistry(plugin.RegistryDocument{
		Version:        1,
		GeneratedAtUTC: "2026-11-29T00:00:00Z",
		Plugins: []plugin.RegistryEntry{
			{ID: "com.acme.registrypanel", Version: "1.0.0", VerifiedOfficial: true, ZipSHA256: shaV1},
			{ID: "com.acme.registrypanel", Version: "2.0.0", VerifiedOfficial: true, ZipSHA256: shaV2},
		},
	}, privReg)

	var activeZip []byte
	activeZip = zipV1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(activeZip)
	}))
	defer srv.Close()

	// 1. Mismatched SHA-256 is rejected with 422
	badRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/registry/install", token, map[string]any{
		"plugin_id":         "com.acme.registrypanel",
		"download_url":      srv.URL + "/plugin-v1.zip",
		"zip_sha256":        strings.Repeat("0", 64),
		"verified_official": true,
	})
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on sha256 mismatch, got %d %s", badRec.Code, badRec.Body.String())
	}

	// 2. Spoofed verified_official without signed_registry stays unverified; valid signed_registry verifies official status
	spoofRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/registry/install", token, map[string]any{
		"plugin_id":         "com.acme.registrypanel",
		"download_url":      srv.URL + "/plugin-v1.zip",
		"zip_sha256":        shaV1,
		"verified_official": true,
	})
	if spoofRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on unsigned install, got %d %s", spoofRec.Code, spoofRec.Body.String())
	}
	var spoofInst db.InstalledPlugin
	_ = json.Unmarshal(spoofRec.Body.Bytes(), &spoofInst)
	if spoofInst.VerifiedOfficial {
		t.Fatalf("expected client-spoofed verified_official to remain false")
	}

	okRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/registry/install", token, map[string]any{
		"plugin_id":         "com.acme.registrypanel",
		"download_url":      srv.URL + "/plugin-v1.zip",
		"zip_sha256":        shaV1,
		"verified_official": true,
		"signed_registry":   signedRegEnv,
	})
	if okRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on valid registry install, got %d %s", okRec.Code, okRec.Body.String())
	}
	var instV1 db.InstalledPlugin
	_ = json.Unmarshal(okRec.Body.Bytes(), &instV1)
	if !instV1.VerifiedOfficial || instV1.Version != "1.0.0" {
		t.Fatalf("unexpected installed plugin v1: %+v", instV1)
	}

	dashReq := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/com.acme.registrypanel/assets/dashboard/index.html?token="+token, nil)
	dashRec := httptest.NewRecorder()
	h.ServeHTTP(dashRec, dashReq)
	if dashRec.Code != http.StatusOK || !strings.Contains(dashRec.Body.String(), "Dash v1") {
		t.Fatalf("expected unpacked dashboard v1 asset, got %d %s", dashRec.Code, dashRec.Body.String())
	}

	// 3. Save custom plugin config, then upgrade to v2.0.0 -> config_json must be preserved
	cfgRec := doJSON(t, h, http.MethodPut, "/api/v1/plugins/com.acme.registrypanel/config", token, map[string]any{
		"config": map[string]string{"api_key": "secret-123"},
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("save config failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	activeZip = zipV2
	upRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/registry/install", token, map[string]any{
		"download_url":      srv.URL + "/plugin-v2.zip",
		"zip_sha256":        shaV2,
		"verified_official": true,
	})
	if upRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on upgrade, got %d %s", upRec.Code, upRec.Body.String())
	}
	var instV2 db.InstalledPlugin
	_ = json.Unmarshal(upRec.Body.Bytes(), &instV2)
	if instV2.Version != "2.0.0" || !strings.Contains(instV2.ConfigJSON, "secret-123") {
		t.Fatalf("expected v2.0.0 with preserved config_json, got %+v", instV2)
	}
}

func TestV215EnterpriseTenantQuotaAndBillingRBAC(t *testing.T) {
	h, _, _ := newTestServer(t)
	superToken := setupAdminToken(t, h)

	// Create Tenant B and switch token context to seed a tenant admin inside Tenant B
	createB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", superToken, map[string]string{
		"name":   "Tenant Beta RBAC",
		"locale": "it",
	})
	if createB.Code != http.StatusCreated {
		t.Fatalf("create tenant B: %d %s", createB.Code, createB.Body.String())
	}
	var wsB db.Workspace
	_ = json.Unmarshal(createB.Body.Bytes(), &wsB)

	swB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants/"+wsB.ID+"/switch", superToken, nil)
	var swRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(swB.Body.Bytes(), &swRes)
	superTokenInB := swRes.Token

	// Create a non-super_admin 'admin' user inside Tenant B
	uRec := doJSON(t, h, http.MethodPost, "/api/v1/users", superTokenInB, map[string]string{
		"email":    "tenantb-admin@whysignage.com",
		"name":     "Tenant B Admin",
		"password": "password123",
		"role":     "admin",
	})
	if uRec.Code != http.StatusCreated {
		t.Fatalf("create tenant B admin user: %d %s", uRec.Code, uRec.Body.String())
	}
	tenantAdminToken := loginUserToken(t, h, "tenantb-admin@whysignage.com", "password123")

	// 1. Non-super_admin cannot create tenants
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", tenantAdminToken, map[string]string{"name": "Rogue"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-super_admin creating tenant, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Non-super_admin listing tenants only sees own workspace
	listRec := doJSON(t, h, http.MethodGet, "/api/v1/enterprise/tenants", tenantAdminToken, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list tenants failed: %d %s", listRec.Code, listRec.Body.String())
	}
	var tenants []db.TenantSummary
	_ = json.Unmarshal(listRec.Body.Bytes(), &tenants)
	if len(tenants) != 1 || tenants[0].ID != wsB.ID {
		t.Fatalf("expected only tenant B (%s), got %+v", wsB.ID, tenants)
	}

	// 3. Quota read on another workspace forbidden, own workspace allowed; quota mutation forbidden
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/enterprise/tenants/ws-default/quota", tenantAdminToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 reading ws-default quota, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/enterprise/tenants/"+wsB.ID+"/quota", tenantAdminToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 reading own tenant quota, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPut, "/api/v1/enterprise/tenants/"+wsB.ID+"/quota", tenantAdminToken, map[string]any{"max_devices": 999}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 updating own quota as non-super_admin, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Billing summary returns ONLY Tenant B (never leaks ws-default)
	billRec := doJSON(t, h, http.MethodGet, "/api/v1/enterprise/billing/summary", tenantAdminToken, nil)
	if billRec.Code != http.StatusOK {
		t.Fatalf("billing summary failed: %d %s", billRec.Code, billRec.Body.String())
	}
	var bill struct {
		TotalTenants int `json:"total_tenants"`
		Tenants      []struct {
			WorkspaceID string `json:"workspace_id"`
		} `json:"tenants"`
	}
	_ = json.Unmarshal(billRec.Body.Bytes(), &bill)
	if bill.TotalTenants != 1 || len(bill.Tenants) != 1 || bill.Tenants[0].WorkspaceID != wsB.ID {
		t.Fatalf("expected billing summary scoped to %s, got %+v", wsB.ID, bill)
	}
}

func TestV215ApplicationTelemetryAndFleetMapWarnings(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)

	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15})
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	code := "V215-APP1"
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code, devPubB64),
		Hostname:         "dev-v215-tel",
		OSType:           "macos",
	})
	var pairRes protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairRes)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
		ConfirmationCode: code,
		Name:             "Telemetry Display",
	})

	telBody, _ := json.Marshal(map[string]any{
		"cpu_percent":       12.4,
		"memory_free_mb":    4096,
		"disk_free_mb":      20480,
		"ntp_offset_ms":     2,
		"uptime_sec":        3600,
		"app_version":       "2.15.0",
		"template_id":       "tpl-Lobby",
		"cached_assets":     2,
		"total_assets":      5,
		"cache_status":      "syncing",
		"decode_errors":     3,
		"last_decode_error": "ffdec h264 error",
	})
	telRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/telemetry", pairRes.DeviceID, devPriv, telBody)
	if telRec.Code != http.StatusAccepted {
		t.Fatalf("telemetry ingest failed: %d %s", telRec.Code, telRec.Body.String())
	}

	mapRec := doJSON(t, h, http.MethodGet, "/api/v1/fleet/map", token, nil)
	if mapRec.Code != http.StatusOK {
		t.Fatalf("fleet map failed: %d %s", mapRec.Code, mapRec.Body.String())
	}
	var fc struct {
		Features []struct {
			Properties struct {
				HealthColor string   `json:"health_color"`
				Warnings    []string `json:"warnings"`
				Telemetry   struct {
					CachedAssets    int    `json:"cached_assets"`
					TotalAssets     int    `json:"total_assets"`
					CacheStatus     string `json:"cache_status"`
					DecodeErrors    int    `json:"decode_errors"`
					LastDecodeError string `json:"last_decode_error"`
				} `json:"telemetry"`
			} `json:"properties"`
		} `json:"features"`
	}
	_ = json.Unmarshal(mapRec.Body.Bytes(), &fc)
	if len(fc.Features) != 1 {
		t.Fatalf("expected 1 fleet feature, got %d", len(fc.Features))
	}
	props := fc.Features[0].Properties
	joinedWarn := strings.Join(props.Warnings, ",")
	if props.HealthColor != "yellow" || !strings.Contains(joinedWarn, "decode_errors") || !strings.Contains(joinedWarn, "cache_pending") {
		t.Fatalf("expected yellow health_color with decode_errors & cache_pending warnings, got color=%s warnings=%v", props.HealthColor, props.Warnings)
	}
	if props.Telemetry.CachedAssets != 2 || props.Telemetry.TotalAssets != 5 || props.Telemetry.DecodeErrors != 3 || props.Telemetry.LastDecodeError != "ffdec h264 error" {
		t.Fatalf("unexpected telemetry payload in fleet map: %+v", props.Telemetry)
	}
}
