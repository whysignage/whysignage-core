package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func uploadTestOTA(t *testing.T, h http.Handler, token, channel, version, notes string, binary []byte) string {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "player-"+version+".bin")
	_, _ = fw.Write(binary)
	_ = mw.WriteField("channel", channel)
	_ = mw.WriteField("version", version)
	_ = mw.WriteField("os_type", "linux")
	_ = mw.WriteField("arch", "amd64")
	_ = mw.WriteField("release_notes", notes)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ota/releases", &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload OTA failed: %d %s", rec.Code, rec.Body.String())
	}
	var rel struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rel)
	return rel.ID
}

func TestV27WayfinderSVGSanitizationIntegrationSyncOTALifecycleAndEdgeCacheURL(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Lobby Kiosk")

	// 1. Wayfinder floor svg_data sanitization (strips <script> + onload=) & PWA floor map rendering
	dirtySVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 60 40" onload="alert(1)"><script>evil()</script><rect width="60" height="40" fill="#111"/></svg>`
	wfCreate := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", token, map[string]any{
		"name":           "HQ Campus",
		"default_locale": "it",
		"floors": []map[string]any{
			{"id": "f0", "level": 0, "label": "Piano Terra", "width_m": 60, "height_m": 40, "svg_data": dirtySVG},
		},
		"nodes": []map[string]any{
			{"id": "kiosk", "floor_id": "f0", "x": 5, "y": 20, "kind": "kiosk", "accessible": true, "label": "Reception"},
			{"id": "room-1", "floor_id": "f0", "x": 50, "y": 20, "kind": "poi", "accessible": true, "label": "Auditorium"},
		},
		"edges": []map[string]any{
			{"id": "e1", "from_node_id": "kiosk", "to_node_id": "room-1", "distance_m": 45, "accessible": true, "bidirectional": true, "kind": "walk"},
		},
		"pois": []map[string]any{
			{"id": "poi-1", "node_id": "room-1", "floor_id": "f0", "name": "Auditorium", "category": "meeting"},
		},
	})
	if wfCreate.Code != http.StatusCreated {
		t.Fatalf("create wayfinder building failed: %d %s", wfCreate.Code, wfCreate.Body.String())
	}
	var wfRec struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(wfCreate.Body.Bytes(), &wfRec)
	wfBody := wfCreate.Body.String()
	if strings.Contains(wfBody, "evil()") || strings.Contains(wfBody, "onload=") {
		t.Fatalf("expected SVG sanitization to strip script/onload, got %s", wfBody)
	}
	if !strings.Contains(wfBody, "rect width=") {
		t.Fatalf("expected sanitized SVG rect preserved, got %s", wfBody)
	}

	pwaRec := doJSON(t, h, http.MethodGet, "/wayfinder/pwa/"+wfRec.ID, "", nil)
	if pwaRec.Code != http.StatusOK || !strings.Contains(pwaRec.Body.String(), "id=\"routeOverlay\"") {
		t.Fatalf("expected visual map overlay in PWA HTML, got %d", pwaRec.Code)
	}

	// 2. Open-source integration sync to DataBound source
	wpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"title":{"rendered":"Nuova Collezione Inverno"},"date":"2026-11-28T10:00:00Z","link":"https://blog.local/inverno"},
			{"title":{"rendered":"Orari Festivi"},"date":"2026-11-28T11:00:00Z","link":"https://blog.local/orari"}
		]`))
	}))
	defer wpSrv.Close()

	intRec := doJSON(t, h, http.MethodPost, "/api/v1/integrations", token, map[string]any{
		"kind":     "wordpress",
		"name":     "News Blog",
		"base_url": wpSrv.URL,
	})
	if intRec.Code != http.StatusCreated {
		t.Fatalf("create integration failed: %d %s", intRec.Code, intRec.Body.String())
	}
	var intObj struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(intRec.Body.Bytes(), &intObj)

	syncRec := doJSON(t, h, http.MethodPost, "/api/v1/integrations/"+intObj.ID+"/sync-databound", token, nil)
	if syncRec.Code != http.StatusOK || !strings.Contains(syncRec.Body.String(), `"count":2`) || !strings.Contains(syncRec.Body.String(), "Nuova Collezione Inverno") {
		t.Fatalf("sync integration to databound failed: %d %s", syncRec.Code, syncRec.Body.String())
	}

	// 3. OTA Lifecycle: upload release notes, rollout push, promote canary -> stable & rollback ordering
	canaryID := uploadTestOTA(t, h, token, "canary", "2.7.0-rc1", "Canary test", []byte("binary-v27-rc1"))
	time.Sleep(1100 * time.Millisecond)
	_ = uploadTestOTA(t, h, token, "stable", "2.6.0", "Stable 2.6", []byte("binary-v26"))

	rollRec := doJSON(t, h, http.MethodPost, "/api/v1/ota/releases/"+canaryID+"/rollout", token, map[string]any{
		"device_ids": []string{devID},
	})
	if rollRec.Code != http.StatusAccepted || !strings.Contains(rollRec.Body.String(), `"targeted_count":1`) {
		t.Fatalf("OTA rollout failed: %d %s", rollRec.Code, rollRec.Body.String())
	}

	time.Sleep(1100 * time.Millisecond)
	promRec := doJSON(t, h, http.MethodPost, "/api/v1/ota/releases/"+canaryID+"/promote", token, map[string]string{
		"channel": "stable",
	})
	if promRec.Code != http.StatusOK || !strings.Contains(promRec.Body.String(), `"channel":"stable"`) {
		t.Fatalf("OTA promote failed: %d %s", promRec.Code, promRec.Body.String())
	}

	latestRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/ota/latest", devID, devPriv, nil)
	if latestRec.Code != http.StatusOK {
		t.Fatalf("device latest OTA failed: %d %s", latestRec.Code, latestRec.Body.String())
	}
	var otaEnv struct {
		ManifestBytesB64 string `json:"manifest_bytes_b64"`
	}
	_ = json.Unmarshal(latestRec.Body.Bytes(), &otaEnv)
	rawOTA, _ := base64.StdEncoding.DecodeString(otaEnv.ManifestBytesB64)
	if !strings.Contains(string(rawOTA), "2.7.0-rc1") {
		t.Fatalf("expected promoted canary 2.7.0-rc1 served on stable channel, got %s", string(rawOTA))
	}

	// 4. edge_cache_url remote config persisted and signed into DeviceConfigSpec in manifest
	badCfg := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", token, map[string]any{
		"rotation_degrees": 0,
		"master_volume":    80,
		"bandwidth_kbps":   0,
		"edge_cache_url":   "ftp://invalid.local",
	})
	if badCfg.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-http edge_cache_url, got %d", badCfg.Code)
	}

	goodCfg := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", token, map[string]any{
		"rotation_degrees": 0,
		"master_volume":    80,
		"bandwidth_kbps":   0,
		"edge_cache_url":   "http://192.168.1.50:8095/",
	})
	if goodCfg.Code != http.StatusOK || !strings.Contains(goodCfg.Body.String(), `"edge_cache_url":"http://192.168.1.50:8095"`) {
		t.Fatalf("update edge_cache_url failed: %d %s", goodCfg.Code, goodCfg.Body.String())
	}

	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)
	if man.DeviceConfig == nil || man.DeviceConfig.EdgeCacheURL != "http://192.168.1.50:8095" {
		t.Fatalf("expected edge_cache_url in signed manifest, got %+v", man.DeviceConfig)
	}
}
