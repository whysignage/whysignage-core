package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
)

func TestPhase3WayfinderTriggersCAPIntegrationsAndMetrics(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Verify official Plugin Store contains the 7 Phase 3 plugins
	storeRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if storeRec.Code != http.StatusOK {
		t.Fatalf("plugin store failed: %d %s", storeRec.Code, storeRec.Body.String())
	}
	var catalog []pluginstore.CatalogEntry
	_ = json.Unmarshal(storeRec.Body.Bytes(), &catalog)
	expectedIDs := map[string]bool{
		"com.whysignage.wayfinder":      false,
		"com.whysignage.home-assistant": false,
		"com.whysignage.wordpress":      false,
		"com.whysignage.nextcloud":      false,
		"com.whysignage.n8n":            false,
		"com.whysignage.grafana":        false,
		"com.whysignage.caldav":         false,
	}
	for _, entry := range catalog {
		if _, ok := expectedIDs[entry.ID]; ok {
			expectedIDs[entry.ID] = true
		}
	}
	for id, found := range expectedIDs {
		if !found {
			t.Fatalf("missing Phase 3 plugin %s in store catalog", id)
		}
	}

	// 2. Wayfinder building CRUD + A* route + Mobile PWA
	bldgPayload := wayfinder.Building{
		ID:            "bldg-hq",
		Name:          "Sede Centrale",
		DefaultLocale: "it",
		Floors: []wayfinder.Floor{
			{ID: "f0", Level: 0, Label: "Piano Terra", WidthM: 60, HeightM: 40},
			{ID: "f1", Level: 1, Label: "Primo Piano", WidthM: 60, HeightM: 40},
		},
		Nodes: []wayfinder.NavNode{
			{ID: "kiosk", FloorID: "f0", X: 0, Y: 0, Kind: "kiosk", Accessible: true, Label: "Reception"},
			{ID: "stairs0", FloorID: "f0", X: 10, Y: 0, Kind: "stairs", Accessible: false},
			{ID: "stairs1", FloorID: "f1", X: 10, Y: 0, Kind: "stairs", Accessible: false},
			{ID: "elev0", FloorID: "f0", X: 10, Y: 15, Kind: "elevator", Accessible: true},
			{ID: "elev1", FloorID: "f1", X: 10, Y: 15, Kind: "elevator", Accessible: true},
			{ID: "room", FloorID: "f1", X: 30, Y: 10, Kind: "poi", Accessible: true, Label: "Auditorium"},
		},
		Edges: []wayfinder.NavEdge{
			{ID: "e1", FromNodeID: "kiosk", ToNodeID: "stairs0", DistanceM: 10, Accessible: true, Bidirectional: true, Kind: "walk"},
			{ID: "e2", FromNodeID: "stairs0", ToNodeID: "stairs1", DistanceM: 4, Accessible: false, Bidirectional: true, Kind: "stairs"},
			{ID: "e3", FromNodeID: "stairs1", ToNodeID: "room", DistanceM: 15, Accessible: true, Bidirectional: true, Kind: "walk"},
			{ID: "e4", FromNodeID: "kiosk", ToNodeID: "elev0", DistanceM: 18, Accessible: true, Bidirectional: true, Kind: "walk"},
			{ID: "e5", FromNodeID: "elev0", ToNodeID: "elev1", DistanceM: 4, Accessible: true, Bidirectional: true, Kind: "elevator"},
			{ID: "e6", FromNodeID: "elev1", ToNodeID: "room", DistanceM: 22, Accessible: true, Bidirectional: true, Kind: "walk"},
		},
		POIs: []wayfinder.POI{
			{ID: "poi-auditorium", NodeID: "room", FloorID: "f1", Name: "Auditorium", Category: "event"},
		},
	}
	saveBldgRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", token, bldgPayload)
	if saveBldgRec.Code != http.StatusCreated {
		t.Fatalf("save wayfinder building failed: %d %s", saveBldgRec.Code, saveBldgRec.Body.String())
	}

	routeRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings/bldg-hq/route", token, wayfinder.RouteRequest{
		FromNodeID:     "kiosk",
		ToPOIID:        "poi-auditorium",
		AccessibleOnly: true,
		Locale:         "it",
	})
	if routeRec.Code != http.StatusOK {
		t.Fatalf("wayfinder route failed: %d %s", routeRec.Code, routeRec.Body.String())
	}
	var routeRes wayfinder.RouteResult
	_ = json.Unmarshal(routeRec.Body.Bytes(), &routeRes)
	if routeRes.TotalDistanceM != 44 {
		t.Fatalf("expected accessible distance 44m, got %.1fm", routeRes.TotalDistanceM)
	}

	// Mobile PWA endpoint
	pwaReq := httptest.NewRequest(http.MethodGet, "/wayfinder/pwa/bldg-hq?from=kiosk&to=room&accessible=true", nil)
	pwaRec := httptest.NewRecorder()
	h.ServeHTTP(pwaRec, pwaReq)
	if pwaRec.Code != http.StatusOK || !strings.Contains(pwaRec.Body.String(), "WhySignage Mobile Wayfinder PWA") {
		t.Fatalf("PWA page failed: %d", pwaRec.Code)
	}

	// 3. HMAC Trigger Rule + Replay Defense (409 Conflict)
	trgRec := doJSON(t, h, http.MethodPost, "/api/v1/triggers", token, map[string]any{
		"name":         "n8n Promo Alert",
		"source_type":  "webhook",
		"hmac_secret":  "super-hmac-secret",
		"zone_id":      "main",
		"media_type":   "web",
		"url":          "https://promo.local/flash",
		"duration_sec": 60,
	})
	if trgRec.Code != http.StatusCreated {
		t.Fatalf("create trigger failed: %d %s", trgRec.Code, trgRec.Body.String())
	}
	var createdTrg db.TriggerRule
	_ = json.Unmarshal(trgRec.Body.Bytes(), &createdTrg)

	body := []byte(`{"event":"flash_sale"}`)
	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	nonce := "unique-nonce-001"
	sig := triggers.SignPayload("super-hmac-secret", ts, nonce, body)

	fireReq := httptest.NewRequest(http.MethodPost, "/api/v1/triggers/"+createdTrg.ID+"/fire", bytes.NewReader(body))
	fireReq.Header.Set("X-WhySignage-Timestamp", ts)
	fireReq.Header.Set("X-WhySignage-Nonce", nonce)
	fireReq.Header.Set("X-WhySignage-Signature", "sha256="+sig)
	fireRec := httptest.NewRecorder()
	h.ServeHTTP(fireRec, fireReq)
	if fireRec.Code != http.StatusAccepted {
		t.Fatalf("first webhook fire failed: %d %s", fireRec.Code, fireRec.Body.String())
	}

	// Replay same nonce -> must return 409 REPLAY_DETECTED
	replayReq := httptest.NewRequest(http.MethodPost, "/api/v1/triggers/"+createdTrg.ID+"/fire", bytes.NewReader(body))
	replayReq.Header.Set("X-WhySignage-Timestamp", ts)
	replayReq.Header.Set("X-WhySignage-Nonce", nonce)
	replayReq.Header.Set("X-WhySignage-Signature", "sha256="+sig)
	replayRec := httptest.NewRecorder()
	h.ServeHTTP(replayRec, replayReq)
	if replayRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on replayed nonce, got %d %s", replayRec.Code, replayRec.Body.String())
	}

	// 4. OASIS CAP 1.2 XML Ingest -> Priority 1 Emergency Override, then Reset
	capXML := `<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
		<identifier>CAP-IT-99</identifier><status>Actual</status><msgType>Alert</msgType>
		<info><urgency>Immediate</urgency><severity>Extreme</severity><headline>Evacuazione Immediata</headline></info>
	</alert>`
	capReq := httptest.NewRequest(http.MethodPost, "/api/v1/cap/ingest", strings.NewReader(capXML))
	capReq.Header.Set("Authorization", "Bearer "+token)
	capRec := httptest.NewRecorder()
	h.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusCreated {
		t.Fatalf("CAP ingest failed: %d %s", capRec.Code, capRec.Body.String())
	}

	ovRec := doJSON(t, h, http.MethodGet, "/api/v1/overrides", token, nil)
	var overrides []db.ZoneOverride
	_ = json.Unmarshal(ovRec.Body.Bytes(), &overrides)
	hasEmergency := false
	for _, ov := range overrides {
		if ov.Priority == 1 && ov.Enabled && strings.Contains(ov.Name, "CAP EMERGENCY") {
			hasEmergency = true
		}
	}
	if !hasEmergency {
		t.Fatalf("expected Priority 1 CAP emergency override in overrides list, got %+v", overrides)
	}

	resetRec := doJSON(t, h, http.MethodPost, "/api/v1/triggers/reset", token, map[string]any{})
	if resetRec.Code != http.StatusOK {
		t.Fatalf("triggers reset failed: %d", resetRec.Code)
	}

	// 5. Open-source integration CRUD + live test against mock WordPress server
	wpMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":1,"date":"2026-11-26T12:00:00","link":"https://wp.local/1","title":{"rendered":"Avviso Live"},"excerpt":{"rendered":"Contenuto"}}]`))
	}))
	defer wpMock.Close()

	intRec := doJSON(t, h, http.MethodPost, "/api/v1/integrations", token, map[string]any{
		"kind":     "wordpress",
		"name":     "Blog Aziendale",
		"base_url": wpMock.URL,
	})
	if intRec.Code != http.StatusCreated {
		t.Fatalf("create integration failed: %d %s", intRec.Code, intRec.Body.String())
	}
	var createdInt db.IntegrationRecord
	_ = json.Unmarshal(intRec.Body.Bytes(), &createdInt)

	testIntRec := doJSON(t, h, http.MethodPost, "/api/v1/integrations/"+createdInt.ID+"/test", token, nil)
	if testIntRec.Code != http.StatusOK || !strings.Contains(testIntRec.Body.String(), "Avviso Live") {
		t.Fatalf("integration test failed: %d %s", testIntRec.Code, testIntRec.Body.String())
	}

	// 6. Bandwidth Policy + Prometheus /metrics
	polRec := doJSON(t, h, http.MethodPut, "/api/v1/bandwidth/policy", token, map[string]any{
		"window_start_hhmm":    "22:00",
		"window_end_hhmm":      "06:00",
		"max_bytes_per_sec":    524288,
		"bypass_for_emergency": true,
		"pause_outside_window": true,
	})
	if polRec.Code != http.StatusOK {
		t.Fatalf("update bandwidth policy failed: %d %s", polRec.Code, polRec.Body.String())
	}

	metricsReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	metricsReq.Header.Set("Authorization", "Bearer "+token)
	metricsRec := httptest.NewRecorder()
	h.ServeHTTP(metricsRec, metricsReq)
	if metricsRec.Code != http.StatusOK || !strings.Contains(metricsRec.Body.String(), "whysignage_wayfinder_buildings_total 1") {
		t.Fatalf("prometheus metrics unexpected: %d %s", metricsRec.Code, metricsRec.Body.String())
	}
}
