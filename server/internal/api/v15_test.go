package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func newV15TestServer(t *testing.T) (*api.Server, http.Handler, *db.Repository, *db.Workspace) {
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
	srv := api.NewServer(repo, cas, []byte("test-jwt-secret-key"), nil)
	return srv, srv.Handler(), repo, wsModel
}

func TestV15BandwidthPowerManifestGeocodeDeviceEventsAndWayfinderRTL(t *testing.T) {
	srv, h, repo, wsModel := newV15TestServer(t)
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Kiosk v1.5")

	// 1. Bandwidth policy & device power schedule embedded inside signed manifest
	bwRec := doJSON(t, h, http.MethodPut, "/api/v1/bandwidth/policy", token, map[string]any{
		"window_start_hhmm":    "02:00",
		"window_end_hhmm":      "06:00",
		"max_bytes_per_sec":    625000,
		"bypass_for_emergency": true,
		"pause_outside_window": true,
	})
	if bwRec.Code != http.StatusOK {
		t.Fatalf("update bandwidth policy failed: %d %s", bwRec.Code, bwRec.Body.String())
	}

	pwrRec := doJSON(t, h, http.MethodPut, "/api/v1/devices/"+devID+"/power-schedule", token, map[string]any{
		"on_hhmm":  "07:30",
		"off_hhmm": "21:30",
		"days":     []int{1, 2, 3, 4, 5},
		"enabled":  true,
	})
	if pwrRec.Code != http.StatusOK {
		t.Fatalf("update power schedule failed: %d %s", pwrRec.Code, pwrRec.Body.String())
	}

	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("device manifest failed: %d", manRec.Code)
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)

	if man.BandwidthPolicy == nil || man.BandwidthPolicy.MaxBytesPerSec != 625000 || !man.BandwidthPolicy.PauseOutsideWindow {
		t.Fatalf("expected bandwidth_policy in signed manifest, got %+v", man.BandwidthPolicy)
	}
	if man.PowerSchedule == nil || !man.PowerSchedule.Enabled || man.PowerSchedule.WakeHHMM != "07:30" || man.PowerSchedule.SleepHHMM != "21:30" {
		t.Fatalf("expected normalized power_schedule in signed manifest, got %+v", man.PowerSchedule)
	}

	// 2. Fleet address geocoding proxy against local Nominatim stub
	geoStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "Duomo") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`[{"lat":"45.464211","lon":"9.191383","display_name":"Duomo di Milano, Milano, Italia"}]`))
	}))
	defer geoStub.Close()
	srv.SetGeocodeBaseURL(geoStub.URL)

	geoRec := doJSON(t, h, http.MethodGet, "/api/v1/fleet/geocode?q=Duomo+Milano", token, nil)
	if geoRec.Code != http.StatusOK {
		t.Fatalf("geocode failed: %d %s", geoRec.Code, geoRec.Body.String())
	}
	var geoResp struct {
		Lat         float64 `json:"lat"`
		Lng         float64 `json:"lng"`
		DisplayName string  `json:"display_name"`
	}
	_ = json.Unmarshal(geoRec.Body.Bytes(), &geoResp)
	if geoResp.Lat < 45.46 || geoResp.Lng < 9.19 || !strings.Contains(geoResp.DisplayName, "Milano") {
		t.Fatalf("unexpected geocode result: %+v", geoResp)
	}

	// 3. Per-device audit events endpoint includes TAMPER_DETECTED after tamper-alert
	_ = repo
	tamperBody, _ := json.Marshal(map[string]any{
		"asset_id": "med-123", "expected_sha256": "aaa", "actual_sha256": "bbb",
	})
	tRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/tamper-alert", devID, devPriv, tamperBody)
	if tRec.Code != http.StatusAccepted {
		t.Fatalf("tamper alert failed: %d %s", tRec.Code, tRec.Body.String())
	}

	evRec := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+devID+"/events", token, nil)
	if evRec.Code != http.StatusOK || !strings.Contains(evRec.Body.String(), `"TAMPER_DETECTED"`) {
		t.Fatalf("expected TAMPER_DETECTED in device events, got %d %s", evRec.Code, evRec.Body.String())
	}

	// 4. Wayfinder PWA multilingual i18n + Arabic RTL
	wfRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", token, map[string]any{
		"id": "wf-i18n", "name": "Grand Mall", "default_locale": "it",
		"floors": []map[string]any{{"id": "f0", "level": 0, "label": "PT", "width_m": 40, "height_m": 20}},
		"nodes": []map[string]any{
			{"id": "k1", "floor_id": "f0", "x": 1, "y": 1, "kind": "kiosk", "accessible": true, "label": "Totem"},
			{"id": "p1", "floor_id": "f0", "x": 10, "y": 1, "kind": "poi", "accessible": true, "label": "Info"},
		},
		"edges": []map[string]any{{"id": "e1", "from_node_id": "k1", "to_node_id": "p1", "distance_m": 9, "accessible": true, "bidirectional": true, "kind": "walk"}},
		"pois": []map[string]any{
			{"id": "poi-1", "node_id": "p1", "floor_id": "f0", "name": "Informazioni", "category": "info", "i18n_names": map[string]string{"en": "Information Desk", "ar": "مكتب المعلومات"}},
		},
	})
	if wfRec.Code != http.StatusCreated {
		t.Fatalf("save wayfinder failed: %d %s", wfRec.Code, wfRec.Body.String())
	}

	arReq := httptest.NewRequest(http.MethodGet, "/wayfinder/pwa/wf-i18n?locale=ar", nil)
	arRec := httptest.NewRecorder()
	h.ServeHTTP(arRec, arReq)
	if arRec.Code != http.StatusOK || !strings.Contains(arRec.Body.String(), `dir="rtl"`) || !strings.Contains(arRec.Body.String(), "مكتب المعلومات") {
		t.Fatalf("expected RTL Arabic Wayfinder PWA, got %d", arRec.Code)
	}

	enReq := httptest.NewRequest(http.MethodGet, "/wayfinder/pwa/wf-i18n?locale=en", nil)
	enRec := httptest.NewRecorder()
	h.ServeHTTP(enRec, enReq)
	if enRec.Code != http.StatusOK || !strings.Contains(enRec.Body.String(), `lang="en"`) || !strings.Contains(enRec.Body.String(), "Find Route") {
		t.Fatalf("expected English Wayfinder PWA, got %d", enRec.Code)
	}
}
