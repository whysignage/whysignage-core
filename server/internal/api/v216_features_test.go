package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
)

func TestV216ScopedAPIKeyTriggerEnforcementAndReplay(t *testing.T) {
	h, repo, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	createRec := doJSON(t, h, http.MethodPost, "/api/v1/api-keys", token, map[string]any{
		"name":               "POS Cassa 1",
		"allowed_device_ids": []string{"dev-pos-1"},
		"allowed_zone_ids":   []string{"zone-promo"},
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create api key failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var createRes struct {
		APIKey       db.ScopedAPIKey `json:"api_key"`
		PlaintextKey string          `json:"plaintext_key"`
		HMACSecret   string          `json:"hmac_secret"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createRes); err != nil {
		t.Fatalf("unmarshal create api key: %v", err)
	}
	if !strings.HasPrefix(createRes.PlaintextKey, "ws_trig_") || createRes.HMACSecret == "" {
		t.Fatalf("expected plaintext key with ws_trig_ prefix and hmac secret, got %+v", createRes)
	}

	// List keys must not leak secret fields
	listRec := doJSON(t, h, http.MethodGet, "/api/v1/api-keys", token, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list api keys failed: %d %s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), createRes.HMACSecret) || strings.Contains(listRec.Body.String(), createRes.PlaintextKey) {
		t.Fatalf("list api keys leaked plaintext credential or hmac_secret")
	}

	// Missing API key -> 401
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/v1/triggers/webhook", strings.NewReader(`{}`))
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without X-WhySignage-API-Key, got %d", unauthRec.Code)
	}

	signAndPost := func(nonce string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
		sig := triggers.SignPayload(createRes.HMACSecret, ts, nonce, raw)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/triggers/webhook", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-WhySignage-API-Key", createRes.PlaintextKey)
		req.Header.Set("X-WhySignage-Timestamp", ts)
		req.Header.Set("X-WhySignage-Nonce", nonce)
		req.Header.Set("X-WhySignage-Signature", "sha256="+sig)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Wrong zone_id -> 403
	badZoneRec := signAndPost("nonce-zone-err", map[string]any{
		"zone_id":           "zone-unauthorized",
		"target_device_ids": []string{"dev-pos-1"},
		"media_type":        "web",
		"url":               "https://promo.local/offer",
	})
	if badZoneRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for out-of-scope zone_id, got %d %s", badZoneRec.Code, badZoneRec.Body.String())
	}

	// Wrong target_device_ids -> 403
	badDevRec := signAndPost("nonce-dev-err", map[string]any{
		"zone_id":           "zone-promo",
		"target_device_ids": []string{"dev-pos-1", "dev-other"},
		"media_type":        "web",
		"url":               "https://promo.local/offer",
	})
	if badDevRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for out-of-scope target_device_ids, got %d %s", badDevRec.Code, badDevRec.Body.String())
	}

	// Valid scoped webhook (attempting priority=1 must be clamped to Priority 2) -> 202 + Priority 2 ZoneOverride
	okRec := signAndPost("nonce-valid-1", map[string]any{
		"name":              "Sconto Lampo",
		"zone_id":           "zone-promo",
		"target_device_ids": []string{"dev-pos-1"},
		"media_type":        "web",
		"url":               "https://promo.local/offer",
		"duration_seconds":  180,
		"priority":          1,
	})
	if okRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for scoped trigger, got %d %s", okRec.Code, okRec.Body.String())
	}

	ovs, _ := repo.ListZoneOverrides(t.Context(), createRes.APIKey.WorkspaceID)
	found := false
	for _, ov := range ovs {
		if ov.Name == "Sconto Lampo" && ov.Priority == 2 && ov.ZoneID == "zone-promo" && len(ov.TargetDeviceIDs) == 1 && ov.TargetDeviceIDs[0] == "dev-pos-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected Priority 2 ZoneOverride scoped to zone-promo & dev-pos-1, got %+v", ovs)
	}

	// Replay same nonce -> 409 Conflict
	replayRec := signAndPost("nonce-valid-1", map[string]any{
		"zone_id":           "zone-promo",
		"target_device_ids": []string{"dev-pos-1"},
		"media_type":        "web",
		"url":               "https://promo.local/offer",
	})
	if replayRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on replayed nonce, got %d %s", replayRec.Code, replayRec.Body.String())
	}

	// Revoke/Delete API key -> 204, subsequent call rejected with 401
	delRec := doJSON(t, h, http.MethodDelete, "/api/v1/api-keys/"+createRes.APIKey.ID, token, nil)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete api key failed: %d %s", delRec.Code, delRec.Body.String())
	}
	afterDelRec := signAndPost("nonce-after-del", map[string]any{
		"zone_id":           "zone-promo",
		"target_device_ids": []string{"dev-pos-1"},
		"media_type":        "web",
		"url":               "https://promo.local/offer",
	})
	if afterDelRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after deleting api key, got %d %s", afterDelRec.Code, afterDelRec.Body.String())
	}
}

func TestV216WayfinderPWAOfflineManifestAndSW(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	bldg := wayfinder.Building{
		ID:            "bldg-pwa-test",
		Name:          "Padiglione Nord",
		DefaultLocale: "it",
		Floors: []wayfinder.Floor{
			{ID: "f0", Level: 0, Label: "Piano 0", WidthM: 50, HeightM: 30},
		},
		Nodes: []wayfinder.NavNode{
			{ID: "n1", FloorID: "f0", X: 5, Y: 5, Kind: "kiosk", Accessible: true, Label: "Ingresso"},
			{ID: "n2", FloorID: "f0", X: 25, Y: 5, Kind: "poi", Accessible: true, Label: "Bar"},
		},
		Edges: []wayfinder.NavEdge{
			{ID: "e1", FromNodeID: "n1", ToNodeID: "n2", DistanceM: 20, Accessible: true, Bidirectional: true, Kind: "walk"},
		},
		POIs: []wayfinder.POI{
			{ID: "poi-bar", NodeID: "n2", FloorID: "f0", Name: "Bar", Category: "food"},
		},
	}
	saveRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", token, bldg)
	if saveRec.Code != http.StatusCreated {
		t.Fatalf("save building failed: %d %s", saveRec.Code, saveRec.Body.String())
	}

	pwaReq := httptest.NewRequest(http.MethodGet, "/wayfinder/pwa/bldg-pwa-test", nil)
	pwaRec := httptest.NewRecorder()
	h.ServeHTTP(pwaRec, pwaReq)
	if pwaRec.Code != http.StatusOK {
		t.Fatalf("PWA HTML failed: %d", pwaRec.Code)
	}
	pwaHTML := pwaRec.Body.String()
	for _, needle := range []string{
		`/wayfinder/pwa/bldg-pwa-test/manifest.webmanifest`,
		`/wayfinder/pwa/sw.js`,
		`computeRouteOffline`,
	} {
		if !strings.Contains(pwaHTML, needle) {
			t.Fatalf("expected PWA HTML to contain %q", needle)
		}
	}

	manReq := httptest.NewRequest(http.MethodGet, "/wayfinder/pwa/bldg-pwa-test/manifest.webmanifest", nil)
	manRec := httptest.NewRecorder()
	h.ServeHTTP(manRec, manReq)
	if manRec.Code != http.StatusOK {
		t.Fatalf("manifest failed: %d", manRec.Code)
	}
	if ct := manRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/manifest+json") {
		t.Fatalf("unexpected manifest Content-Type: %q", ct)
	}
	var man map[string]any
	if err := json.Unmarshal(manRec.Body.Bytes(), &man); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if man["start_url"] != "/wayfinder/pwa/bldg-pwa-test" || man["display"] != "standalone" {
		t.Fatalf("unexpected manifest content: %+v", man)
	}

	swReq := httptest.NewRequest(http.MethodGet, "/wayfinder/pwa/sw.js", nil)
	swRec := httptest.NewRecorder()
	h.ServeHTTP(swRec, swReq)
	if swRec.Code != http.StatusOK {
		t.Fatalf("sw.js failed: %d", swRec.Code)
	}
	if swRec.Header().Get("Service-Worker-Allowed") != "/wayfinder/pwa/" {
		t.Fatalf("expected Service-Worker-Allowed=/wayfinder/pwa/, got %q", swRec.Header().Get("Service-Worker-Allowed"))
	}
	if !strings.Contains(swRec.Body.String(), "whysignage-wayfinder-v1") {
		t.Fatalf("expected whysignage-wayfinder-v1 cache name in sw.js")
	}
}

func TestV216NextcloudFolderToMediaSyncAndDeduplication(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	minimalPNG := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
		0x89, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4E,
		0x44, 0xAE, 0x42, 0x60, 0x82,
	}

	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("kiosk:secret"))
	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != expectedAuth {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == "PROPFIND" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response>
    <d:href>/remote.php/dav/files/kiosk/</d:href>
    <d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat>
  </d:response>
  <d:response>
    <d:href>/remote.php/dav/files/kiosk/promo.png</d:href>
    <d:propstat><d:prop><d:getcontentlength>` + strconv.Itoa(len(minimalPNG)) + `</d:getcontentlength><d:getcontenttype>image/png</d:getcontenttype><d:getetag>"abc123"</d:getetag></d:prop></d:propstat>
  </d:response>
  <d:response>
    <d:href>/remote.php/dav/files/kiosk/notes.txt</d:href>
    <d:propstat><d:prop><d:getcontentlength>12</d:getcontentlength><d:getcontenttype>text/plain</d:getcontenttype></d:prop></d:propstat>
  </d:response>
</d:multistatus>`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/remote.php/dav/files/kiosk/promo.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(minimalPNG)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer davSrv.Close()

	intRec := doJSON(t, h, http.MethodPost, "/api/v1/integrations", token, map[string]any{
		"kind":     "nextcloud",
		"name":     "Digital Signage Folder",
		"base_url": davSrv.URL + "/remote.php/dav/files/kiosk/",
		"config": map[string]any{
			"username": "kiosk",
			"password": "secret",
		},
	})
	if intRec.Code != http.StatusCreated {
		t.Fatalf("create nextcloud integration failed: %d %s", intRec.Code, intRec.Body.String())
	}
	var nc db.IntegrationRecord
	_ = json.Unmarshal(intRec.Body.Bytes(), &nc)

	// First sync -> 1 imported, 0 skipped
	sync1 := doJSON(t, h, http.MethodPost, "/api/v1/integrations/"+nc.ID+"/sync-media", token, nil)
	if sync1.Code != http.StatusOK {
		t.Fatalf("sync-media 1 failed: %d %s", sync1.Code, sync1.Body.String())
	}
	var res1 struct {
		ImportedCount int `json:"imported_count"`
		SkippedCount  int `json:"skipped_count"`
	}
	_ = json.Unmarshal(sync1.Body.Bytes(), &res1)
	if res1.ImportedCount != 1 || res1.SkippedCount != 0 {
		t.Fatalf("expected 1 imported & 0 skipped on first sync, got %+v", res1)
	}

	mediaRec := doJSON(t, h, http.MethodGet, "/api/v1/media", token, nil)
	if mediaRec.Code != http.StatusOK || !strings.Contains(mediaRec.Body.String(), "promo.png") {
		t.Fatalf("expected synced promo.png in /api/v1/media, got %d %s", mediaRec.Code, mediaRec.Body.String())
	}

	// Second sync -> 0 imported, 1 skipped (SHA-256 deduplication)
	sync2 := doJSON(t, h, http.MethodPost, "/api/v1/integrations/"+nc.ID+"/sync-media", token, nil)
	if sync2.Code != http.StatusOK {
		t.Fatalf("sync-media 2 failed: %d %s", sync2.Code, sync2.Body.String())
	}
	var res2 struct {
		ImportedCount int `json:"imported_count"`
		SkippedCount  int `json:"skipped_count"`
	}
	_ = json.Unmarshal(sync2.Body.Bytes(), &res2)
	if res2.ImportedCount != 0 || res2.SkippedCount != 1 {
		t.Fatalf("expected 0 imported & 1 skipped on duplicate sync, got %+v", res2)
	}
}

func TestV216CAPEmergencyAndClearedWSBroadcasts(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	ts := httptest.NewServer(h)
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/dashboard?token=" + token
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial dashboard ws: %v", err)
	}
	defer conn.Close()

	capXML := `<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
		<identifier>CAP-WS-1</identifier><status>Actual</status><msgType>Alert</msgType>
		<info><urgency>Immediate</urgency><severity>Extreme</severity><headline>Allerta Incendio</headline></info>
	</alert>`
	capReq := httptest.NewRequest(http.MethodPost, "/api/v1/cap/ingest", strings.NewReader(capXML))
	capReq.Header.Set("Authorization", "Bearer "+token)
	capRec := httptest.NewRecorder()
	h.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusCreated {
		t.Fatalf("CAP ingest failed: %d %s", capRec.Code, capRec.Body.String())
	}

	readUntilType := func(wantType string) {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		for range 8 {
			_, msg, readErr := conn.ReadMessage()
			if readErr != nil {
				t.Fatalf("expected WS event %q, read error: %v", wantType, readErr)
			}
			if strings.Contains(string(msg), `"`+wantType+`"`) {
				return
			}
		}
		t.Fatalf("did not receive WS event %q within limit", wantType)
	}

	readUntilType("emergency_alert")

	resetRec := doJSON(t, h, http.MethodPost, "/api/v1/triggers/reset", token, map[string]any{})
	if resetRec.Code != http.StatusOK {
		t.Fatalf("triggers reset failed: %d %s", resetRec.Code, resetRec.Body.String())
	}
	readUntilType("emergency_cleared")
}
