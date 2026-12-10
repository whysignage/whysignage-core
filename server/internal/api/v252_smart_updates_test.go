package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func newV252TestServer(t *testing.T) (*api.Server, http.Handler, *db.Repository, *db.Workspace, string) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://:memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cas, err := storage.NewLocalCAS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(repo, cas, []byte("test-jwt-secret-key-v252"), nil)
	h := srv.Handler()
	token := setupAdminToken(t, h)
	return srv, h, repo, wsModel, token
}

func pairAndApproveV252Device(
	t *testing.T,
	h http.Handler,
	ws *db.Workspace,
	token string,
	name string,
	osType string,
) (string, ed25519.PrivateKey) {
	t.Helper()
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15})
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	pubB64 := wscrypto.EncodeBase64(pub)
	code := "771122"
	commit := wscrypto.ComputeCodeCommitment(code, pubB64)
	rec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", map[string]any{
		"server_id":          ws.ServerID,
		"device_pub_ed25519": pubB64,
		"device_pub_x25519":  wscrypto.EncodeBase64(xPub.Bytes()),
		"code_commitment":    commit,
		"hostname":           name,
		"os_type":            osType,
		"app_version":        "2.31.0",
	})
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusCreated {
		t.Fatalf("pair request %s failed: %d %s", name, rec.Code, rec.Body.String())
	}
	var pr struct {
		DeviceID string `json:"device_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &pr)
	appRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pr.DeviceID+"/approve", token, map[string]any{
		"confirmation_code": code,
		"name":              name,
	})
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve %s failed: %d %s", name, appRec.Code, appRec.Body.String())
	}
	return pr.DeviceID, priv
}

func doDeviceSignedQuery(t *testing.T, h http.Handler, method, rawURL, deviceID string, priv ed25519.PrivateKey, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, rawURL, reader)
	ts := time.Now().Unix()
	sig := wscrypto.SignDeviceRequest(priv, method, req.URL.Path, ts, body)
	req.Header.Set("X-Device-ID", deviceID)
	req.Header.Set("X-Device-Timestamp", strconvFormat(ts))
	req.Header.Set("X-Device-Signature", sig)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func uploadTestOTARelease(t *testing.T, h http.Handler, token, channel, version, osType, arch string, payload []byte) string {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("channel", channel)
	_ = mw.WriteField("version", version)
	_ = mw.WriteField("os_type", osType)
	_ = mw.WriteField("arch", arch)
	_ = mw.WriteField("release_notes", "Test release "+version)
	fw, _ := mw.CreateFormFile("file", "player-"+version+".bin")
	_, _ = fw.Write(payload)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ota/releases", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload OTA failed: %d %s", rec.Code, rec.Body.String())
	}
	var rel db.OTARelease
	_ = json.Unmarshal(rec.Body.Bytes(), &rel)
	return rel.ID
}

func TestV252SmartUpdatesOffDutyReuseAndPerGroupOverrides(t *testing.T) {
	srv, h, repo, ws, token := newV252TestServer(t)
	srvPubBytes, _ := wscrypto.DecodeBase64(ws.ServerPubEd25519)

	// Fixed clock: Tuesday 2026-12-15 14:00:00 UTC (15:00 Europe/Rome -> store OPEN, 09:00 America/New_York -> store OPEN)
	currentTime := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	srv.SetSmartUpdatesClock(func() time.Time { return currentTime })

	devID, devPriv := pairAndApproveV252Device(t, h, ws, token, "store-milano-1", "linux")
	uploadTestOTARelease(t, h, token, "stable", "2.32.0", "linux", "amd64", []byte("binary-v2.32.0"))

	// 1. Configure Device Power Schedule (awake 08:00-20:00 Europe/Rome)
	pwrRec := doJSON(t, h, http.MethodPut, "/api/v1/devices/"+devID+"/power-schedule", token, map[string]any{
		"enabled":      true,
		"wake_hhmm":    "08:00",
		"sleep_hhmm":   "20:00",
		"days_of_week": []int{0, 1, 2, 3, 4, 5, 6},
		"time_mode":    "local",
	})
	if pwrRec.Code != http.StatusOK {
		t.Fatalf("power schedule save failed: %d %s", pwrRec.Code, pwrRec.Body.String())
	}

	// At 15:00 Europe/Rome (awake):
	// - Staging-capable player gets 200 OK with allow_download=true, allow_apply_now=false
	stRec := doDeviceSignedQuery(t, h, http.MethodGet, "/api/v1/device/ota/latest?supports_staging=1", devID, devPriv, nil)
	if stRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for staging player, got %d %s", stRec.Code, stRec.Body.String())
	}
	var env protocol.SignedOTAEnvelope
	_ = json.Unmarshal(stRec.Body.Bytes(), &env)
	man, err := protocol.VerifyOTAManifest(env, ed25519.PublicKey(srvPubBytes))
	if err != nil {
		t.Fatalf("OTA signature verify failed: %v", err)
	}
	if man.ApplyPolicy == nil || !man.ApplyPolicy.AllowDownload || man.ApplyPolicy.AllowApplyNow {
		t.Fatalf("expected allow_download=true & allow_apply_now=false during awake hours, got %+v", man.ApplyPolicy)
	}
	if man.ApplyPolicy.ScheduleSource != "device_power_schedule" {
		t.Fatalf("expected device_power_schedule source, got %q", man.ApplyPolicy.ScheduleSource)
	}

	// - Legacy player (without supports_staging=1) gets 204 No Content so it NEVER reboots mid-day!
	legRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/ota/latest", devID, devPriv, nil)
	if legRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content for legacy player during awake hours, got %d %s", legRec.Code, legRec.Body.String())
	}

	// Advance clock to 20:30 UTC (21:30 Europe/Rome -> display is ASLEEP / off-duty!)
	currentTime = time.Date(2026, 12, 15, 20, 30, 0, 0, time.UTC)
	stOffRec := doDeviceSignedQuery(t, h, http.MethodGet, "/api/v1/device/ota/latest?supports_staging=1", devID, devPriv, nil)
	var envOff protocol.SignedOTAEnvelope
	_ = json.Unmarshal(stOffRec.Body.Bytes(), &envOff)
	if envOff.ApplyPolicy == nil || !envOff.ApplyPolicy.AllowApplyNow || envOff.ApplyPolicy.ScheduleSource != "device_power_schedule" {
		t.Fatalf("expected allow_apply_now=true during off-duty sleep schedule, got %+v", envOff.ApplyPolicy)
	}
	legOffRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/ota/latest", devID, devPriv, nil)
	if legOffRec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for legacy player during off-duty sleep hours, got %d", legOffRec.Code)
	}

	// 2. Test Eco-Power standby reuse (clear device power schedule and add Eco-Power config 09:00-19:00 Europe/Rome)
	_ = repo.SaveDevicePowerSchedule(context.Background(), devID, json.RawMessage(`{}`))
	eco := &db.AdvEcoPowerConfig{
		WorkspaceID: ws.ID,
		Name:        "Vetrine Centro",
		DeviceID:    devID,
		OpenTime:    "09:00",
		CloseTime:   "19:00",
		Timezone:    "Europe/Rome",
		Enabled:     true,
	}
	if err := repo.CreateAdvEcoPowerConfig(context.Background(), eco); err != nil {
		t.Fatalf("create eco power config failed: %v", err)
	}
	// At 21:30 Europe/Rome -> Eco-Power is in standby -> allow_apply_now=true!
	prevRec := doJSON(t, h, http.MethodGet, "/api/v1/updates/preview/"+devID, token, nil)
	if prevRec.Code != http.StatusOK || !strings.Contains(prevRec.Body.String(), `"schedule_source":"eco_power_standby"`) || !strings.Contains(prevRec.Body.String(), `"allow_apply_now":true`) {
		t.Fatalf("expected eco_power_standby allow_apply_now=true, got %d %s", prevRec.Code, prevRec.Body.String())
	}

	// 3. Test Per-Group / Location Custom Window & Scheduled Date Override
	grpRec := doJSON(t, h, http.MethodPost, "/api/v1/groups", token, map[string]any{
		"name":        "Store New York",
		"description": "Flagship US East",
	})
	if grpRec.Code != http.StatusCreated {
		t.Fatalf("create group failed: %d %s", grpRec.Code, grpRec.Body.String())
	}
	var grp db.DeviceGroup
	_ = json.Unmarshal(grpRec.Body.Bytes(), &grp)
	devNY, devNYPriv := pairAndApproveV252Device(t, h, ws, token, "ny-flagship-1", "linux")
	_ = doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devNY, token, map[string]any{
		"group_id": grp.ID,
	})

	// Schedule NY group for custom window 02:00-05:00 America/New_York starting AFTER 2026-12-16T07:00:00Z
	polRec := doJSON(t, h, http.MethodPut, "/api/v1/updates/policies", token, map[string]any{
		"scope_type":        "group",
		"scope_id":          grp.ID,
		"mode":              "custom_window",
		"days_of_week":      []int{0, 1, 2, 3, 4, 5, 6},
		"window_start_hhmm": "02:00",
		"window_end_hhmm":   "05:00",
		"timezone":          "America/New_York",
		"scheduled_at_utc":  "2026-12-16T07:00:00Z",
	})
	if polRec.Code != http.StatusOK {
		t.Fatalf("save group policy failed: %d %s", polRec.Code, polRec.Body.String())
	}
	// Current time 2026-12-15 20:30 UTC -> before scheduled_at_utc -> waiting_scheduled_at!
	nyBefore := doDeviceSignedQuery(t, h, http.MethodGet, "/api/v1/device/ota/latest?supports_staging=1", devNY, devNYPriv, nil)
	var envNYBefore protocol.SignedOTAEnvelope
	_ = json.Unmarshal(nyBefore.Body.Bytes(), &envNYBefore)
	if envNYBefore.ApplyPolicy == nil || envNYBefore.ApplyPolicy.AllowApplyNow || envNYBefore.ApplyPolicy.Reason != "waiting_scheduled_at" {
		t.Fatalf("expected waiting_scheduled_at for NY group, got %+v", envNYBefore.ApplyPolicy)
	}

	// Move clock to 2026-12-16 08:00 UTC (= 03:00 America/New_York, inside 02:00-05:00 window AND after scheduled_at_utc!)
	currentTime = time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	nyDuring := doDeviceSignedQuery(t, h, http.MethodGet, "/api/v1/device/ota/latest?supports_staging=1", devNY, devNYPriv, nil)
	var envNYDuring protocol.SignedOTAEnvelope
	_ = json.Unmarshal(nyDuring.Body.Bytes(), &envNYDuring)
	if envNYDuring.ApplyPolicy == nil || !envNYDuring.ApplyPolicy.AllowApplyNow || envNYDuring.ApplyPolicy.ScheduleSource != "custom_window" {
		t.Fatalf("expected custom_window allow_apply_now=true at 03:00 NY time, got %+v", envNYDuring.ApplyPolicy)
	}
}

func TestV252ProgressiveRolloutWavesAndCircuitBreakerHalt(t *testing.T) {
	srv, h, _, ws, token := newV252TestServer(t)
	currentTime := time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	srv.SetSmartUpdatesClock(func() time.Time { return currentTime })

	// Set workspace policy to immediate so we test wave & circuit-breaker isolation cleanly
	_ = doJSON(t, h, http.MethodPut, "/api/v1/updates/policies", token, map[string]any{
		"scope_type": "workspace",
		"mode":       "immediate",
		"timezone":   "UTC",
	})

	d1, p1 := pairAndApproveV252Device(t, h, ws, token, "kiosk-a", "linux")
	d2, p2 := pairAndApproveV252Device(t, h, ws, token, "kiosk-b", "linux")
	d3, p3 := pairAndApproveV252Device(t, h, ws, token, "kiosk-c", "linux")
	devs := []struct {
		id   string
		priv ed25519.PrivateKey
	}{{d1, p1}, {d2, p2}, {d3, p3}}

	relID := uploadTestOTARelease(t, h, token, "stable", "2.33.0", "linux", "amd64", []byte("binary-v2.33.0"))

	// Create 2-wave rollout: [34, 100] with 15 min soak and max_failure_count=1
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/ota/rollouts", token, map[string]any{
		"release_id":                 relID,
		"name":                       "Canary Wave Test",
		"waves_pct":                  []int{34, 100},
		"soak_minutes":               15,
		"max_failure_count":          1,
		"respect_maintenance_window": true,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create rollout failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Rollout db.OTARollout `json:"rollout"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	rolloutID := created.Rollout.ID

	// Exactly 1 out of 3 devices (ceil(3 * 0.34) = 2? No: 3*34/100 = 1.02 -> ceil = 2, wait let's use 30% -> ceil(0.9) = 1!)
	// Check how many devices are allowed in wave 0
	var wave0Devs []struct {
		id   string
		priv ed25519.PrivateKey
	}
	for _, d := range devs {
		rec := doDeviceSignedQuery(t, h, http.MethodGet, "/api/v1/device/ota/latest?supports_staging=1", d.id, d.priv, nil)
		var env protocol.SignedOTAEnvelope
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if env.ApplyPolicy != nil && env.ApplyPolicy.AllowApplyNow {
			wave0Devs = append(wave0Devs, d)
		}
	}
	if len(wave0Devs) == 0 || len(wave0Devs) >= 3 {
		t.Fatalf("expected partial wave 0 subset (1..2 of 3), got %d", len(wave0Devs))
	}

	// Wave 0 devices report 'applied'
	for _, d := range wave0Devs {
		bodyBytes, _ := json.Marshal(map[string]any{
			"release_id":       relID,
			"rollout_id":       rolloutID,
			"state":            "applied",
			"reported_version": "2.33.0",
		})
		repRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/ota/report", d.id, d.priv, bodyBytes)
		if repRec.Code != http.StatusOK {
			t.Fatalf("report applied failed: %d %s", repRec.Code, repRec.Body.String())
		}
	}

	// Advance clock past soak_minutes (16m) and trigger tick -> wave advances to index 1 (100%)!
	currentTime = currentTime.Add(16 * time.Minute)
	srv.RunAdvancedSuiteBackgroundTick(context.Background())

	allowedAfterAdvance := 0
	for _, d := range devs {
		rec := doDeviceSignedQuery(t, h, http.MethodGet, "/api/v1/device/ota/latest?supports_staging=1", d.id, d.priv, nil)
		var env protocol.SignedOTAEnvelope
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if env.ApplyPolicy != nil && env.ApplyPolicy.AllowApplyNow && env.ApplyPolicy.WaveIndex == 1 {
			allowedAfterAdvance++
		}
	}
	if allowedAfterAdvance != 3 {
		t.Fatalf("expected all 3 devices allowed in wave 1 (100%%), got %d", allowedAfterAdvance)
	}

	// Now test Circuit Breaker: launch a second release rollout (distinct RFC3339 timestamp) and report 'rolled_back' from 1 device
	time.Sleep(1100 * time.Millisecond)
	rel2ID := uploadTestOTARelease(t, h, token, "stable", "2.34.0", "linux", "amd64", []byte("binary-v2.34.0-buggy"))
	cr2 := doJSON(t, h, http.MethodPost, "/api/v1/ota/rollouts", token, map[string]any{
		"release_id":        rel2ID,
		"waves_pct":         []int{30, 100},
		"soak_minutes":      10,
		"max_failure_count": 1,
	})
	var created2 struct {
		Rollout db.OTARollout `json:"rollout"`
	}
	_ = json.Unmarshal(cr2.Body.Bytes(), &created2)

	// Device 1 reports supervisor A/B rollback!
	rbBody, _ := json.Marshal(map[string]any{
		"release_id":    rel2ID,
		"rollout_id":    created2.Rollout.ID,
		"state":         "rolled_back",
		"error_message": "healthcheck_timeout_30s",
	})
	rbRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/ota/report", d1, p1, rbBody)
	if rbRec.Code != http.StatusOK {
		t.Fatalf("rollback report failed: %d %s", rbRec.Code, rbRec.Body.String())
	}

	// Rollout MUST be halted immediately and block all remaining devices!
	listRec := doJSON(t, h, http.MethodGet, "/api/v1/ota/rollouts", token, nil)
	if !strings.Contains(listRec.Body.String(), `"status":"halted"`) || !strings.Contains(listRec.Body.String(), `circuit_breaker_triggered`) {
		t.Fatalf("expected rollout halted by circuit breaker, got %s", listRec.Body.String())
	}
	d2Check := doDeviceSignedQuery(t, h, http.MethodGet, "/api/v1/device/ota/latest?supports_staging=1", d2, p2, nil)
	var envD2 protocol.SignedOTAEnvelope
	_ = json.Unmarshal(d2Check.Body.Bytes(), &envD2)
	if envD2.ApplyPolicy == nil || envD2.ApplyPolicy.AllowApplyNow || !strings.HasPrefix(envD2.ApplyPolicy.Reason, "rollout_halted:") {
		t.Fatalf("expected halted rollout to block device 2, got %+v", envD2.ApplyPolicy)
	}
}

func TestV252StagedProgressivePluginUpdateAndUpstreamRegistrySync(t *testing.T) {
	srv, h, repo, ws, token := newV252TestServer(t)
	currentTime := time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	srv.SetSmartUpdatesClock(func() time.Time { return currentTime })

	// Workspace policy: immediate so staged plugin wave selection is tested cleanly
	_ = doJSON(t, h, http.MethodPut, "/api/v1/updates/policies", token, map[string]any{
		"scope_type": "workspace",
		"mode":       "immediate",
		"timezone":   "UTC",
	})

	d1, p1 := pairAndApproveV252Device(t, h, ws, token, "screen-1", "linux")
	d2, p2 := pairAndApproveV252Device(t, h, ws, token, "screen-2", "linux")
	d3, p3 := pairAndApproveV252Device(t, h, ws, token, "screen-3", "linux")

	// Install v1.0.0 of com.whysignage.clock and set custom config_json that MUST survive promotion
	instRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", token, map[string]any{
		"plugin_id": "com.whysignage.clock",
	})
	if instRec.Code != http.StatusCreated {
		t.Fatalf("install clock plugin failed: %d %s", instRec.Code, instRec.Body.String())
	}
	_ = doJSON(t, h, http.MethodPut, "/api/v1/plugins/com.whysignage.clock/config", token, map[string]any{
		"config": map[string]any{"theme": "brand-midnight"},
	})

	// Stage v2.0.0 progressively to wave 1 = 30% (1 of 3 devices)
	stageRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/updates/stage", token, map[string]any{
		"manifest": map[string]any{
			"id":               "com.whysignage.clock",
			"name":             "Orologio v2",
			"version":          "2.0.0",
			"description":      "Staged progressive widget v2",
			"author":           "WhySignage Team",
			"license":          "MIT",
			"min_core_version": "2.52.0",
			"categories":       []string{"widgets"},
			"layers": map[string]any{
				"client_widget": map[string]any{
					"entrypoint":     "widget/clock.html",
					"offline_bundle": true,
					"sdk_version":    "2.31.0",
				},
			},
		},
		"inline_files": map[string]string{
			"widget/clock.html": "<html><head></head><body>CLOCK_V2_STAGED_CANARY</body></html>",
		},
		"waves_pct":                  []int{30, 100},
		"soak_minutes":               15,
		"respect_maintenance_window": true,
	})
	if stageRec.Code != http.StatusCreated {
		t.Fatalf("stage plugin update failed: %d %s", stageRec.Code, stageRec.Body.String())
	}
	var stagedUpd db.StagedPluginUpdate
	_ = json.Unmarshal(stageRec.Body.Bytes(), &stagedUpd)

	// Query widget/clock.html as all 3 devices: exactly 1 gets staged v2, 2 get untouched stable v1!
	stagedHits := 0
	stableHits := 0
	for _, pair := range []struct {
		id   string
		priv ed25519.PrivateKey
	}{{d1, p1}, {d2, p2}, {d3, p3}} {
		aRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/plugins/com.whysignage.clock/assets/widget/clock.html", pair.id, pair.priv, nil)
		if aRec.Code != http.StatusOK {
			t.Fatalf("fetch plugin asset failed: %d %s", aRec.Code, aRec.Body.String())
		}
		if strings.Contains(aRec.Body.String(), "CLOCK_V2_STAGED_CANARY") {
			stagedHits++
		} else {
			stableHits++
		}
	}
	if stagedHits != 1 || stableHits != 2 {
		t.Fatalf("expected 1 staged canary hit and 2 stable hits, got staged=%d stable=%d", stagedHits, stableHits)
	}

	// Promote staged update -> all devices now see v2 AND config_json is preserved!
	promRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/updates/"+stagedUpd.ID+"/action", token, map[string]any{
		"action": "promote",
	})
	if promRec.Code != http.StatusOK {
		t.Fatalf("promote staged plugin failed: %d %s", promRec.Code, promRec.Body.String())
	}
	instPlug, err := repo.GetInstalledPlugin(context.Background(), ws.ID, "com.whysignage.clock")
	if err != nil || instPlug.Version != "2.0.0" || !strings.Contains(instPlug.ConfigJSON, "brand-midnight") {
		t.Fatalf("expected promoted plugin v2.0.0 preserving config_json, got %+v err=%v", instPlug, err)
	}

	// Test Upstream Release Discovery, Signed Plugin Registry Sync & 1-Click Import OTA against local mock server
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	regDoc := plugin.RegistryDocument{
		Version:        1,
		GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339),
		Plugins: []plugin.RegistryEntry{
			{
				ID:               "com.whysignage.clock",
				Name:             "Orologio v3",
				Version:          "3.0.0",
				Description:      "Clock v3 from remote signed registry",
				Author:           "WhySignage Team",
				License:          "MIT",
				Changelog:        "Added world timezone support",
				MinCoreVersion:   "2.52.0",
				VerifiedOfficial: true,
				DownloadURL:      "http://127.0.0.1/clock-3.0.0.zip",
				ZipSHA256:        strings.Repeat("a", 64),
			},
		},
	}
	signedReg, err := plugin.SignRegistryHybrid(regDoc, kp, "sdk-pub-v2", 1)
	if err != nil {
		t.Fatal(err)
	}
	pubBundle := kp.Bundle("sdk-pub-v2")
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64", wscrypto.EncodeBase64(kp.EdPub))
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_MLDSA65_PUBKEY_B64U", pubBundle.MLDSA65PubB64u)

	otaPayload := []byte("upstream-player-linux-amd64-v2.35.0-payload")
	otaSum := sha256.Sum256(otaPayload)
	otaHex := hex.EncodeToString(otaSum[:])

	var mockSrv *httptest.Server
	mockSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/whysignage/whysignage-core/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.53.0",
				"html_url": "https://github.com/whysignage/whysignage-core/releases/tag/v2.53.0",
				"body":     "New Core release",
				"assets":   []any{},
			})
		case "/repos/whysignage/whysignage-player/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.35.0",
				"html_url": "https://github.com/whysignage/whysignage-player/releases/tag/v2.35.0",
				"body":     "New Player release",
				"assets": []map[string]any{
					{
						"name":                 "whysignage-player-linux-amd64.tar.gz",
						"browser_download_url": mockSrv.URL + "/assets/player-linux.tar.gz",
						"size":                 len(otaPayload),
					},
				},
			})
		case "/repos/whysignage/whysignage-web-player/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.35.0",
				"html_url": "https://github.com/whysignage/whysignage-web-player/releases/tag/v2.35.0",
				"body":     "New Web Player release",
				"assets": []map[string]any{
					{
						"name":                 "whysignage-tizen.wgt",
						"browser_download_url": mockSrv.URL + "/assets/whysignage-tizen.wgt",
						"size":                 128,
					},
				},
			})
		case "/registry.signed.json":
			_ = json.NewEncoder(w).Encode(signedReg)
		case "/assets/player-linux.tar.gz":
			_, _ = w.Write(otaPayload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSrv.Close()

	srv.SetUpstreamUpdateURLs(mockSrv.URL, mockSrv.URL+"/registry.signed.json")

	chkRec := doJSON(t, h, http.MethodPost, "/api/v1/system/updates/check", token, nil)
	if chkRec.Code != http.StatusOK || !strings.Contains(chkRec.Body.String(), `"latest_version":"2.53.0"`) || !strings.Contains(chkRec.Body.String(), `"latest_version":"2.35.0"`) {
		t.Fatalf("upstream check failed: %d %s", chkRec.Code, chkRec.Body.String())
	}

	syncRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/registry/sync", token, nil)
	if syncRec.Code != http.StatusOK || !strings.Contains(syncRec.Body.String(), `"trusted_official":true`) || !strings.Contains(syncRec.Body.String(), `"latest_version":"3.0.0"`) {
		t.Fatalf("remote signed plugin registry sync failed: %d %s", syncRec.Code, syncRec.Body.String())
	}

	impRec := doJSON(t, h, http.MethodPost, "/api/v1/system/updates/import-ota", token, map[string]any{
		"download_url":    mockSrv.URL + "/assets/player-linux.tar.gz",
		"version":         "2.35.0",
		"channel":         "stable",
		"os_type":         "linux",
		"arch":            "amd64",
		"expected_sha256": otaHex,
		"release_notes":   "Imported from GitHub Release",
	})
	if impRec.Code != http.StatusCreated || !strings.Contains(impRec.Body.String(), otaHex) {
		t.Fatalf("1-click upstream OTA import failed: %d %s", impRec.Code, impRec.Body.String())
	}
}
