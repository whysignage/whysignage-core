package api_test

import (
	"encoding/json"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
)

func TestMobileSceneQR(t *testing.T) {
	if os.Getenv("WHY_MOBILE_QA") != "1" {
		t.Skip("requires Playwright, Python OpenCV and built web UI")
	}
	s, _, _ := newTestServerInstance(t)
	h := s.Handler()
	token := setupAdminToken(t, h)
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

	createRec := doJSON(t, h, http.MethodPost, "/api/v1/menu/venues", token, map[string]any{
		"name":             "Osteria Moderno",
		"slug":             "osteria-moderno",
		"currency":         "EUR",
		"default_locale":   "it",
		"ordering_enabled": true,
		"seed_defaults":    true,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create menu venue failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var menu db.MenuVenueDetail
	if err := json.Unmarshal(createRec.Body.Bytes(), &menu); err != nil {
		t.Fatal(err)
	}
	checkout := doJSON(t, h, "PUT", "/api/v1/menu/venues/"+menu.Venue.ID+"/checkout", token, map[string]any{"Mode": "demo", "Split": true, "Tips": true})
	if checkout.Code != 200 {
		t.Fatal(checkout.Body.String())
	}
	var counter string
	{
		createRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations", token, map[string]any{
			"name":             "Farmacia Centrale",
			"slug":             "farmacia-centrale",
			"timezone":         "Europe/Rome",
			"default_locale":   "it",
			"require_qr_token": true,
			"qr_rotation_sec":  120,
			"enable_sound":     true,
			"enable_tts":       true,
			"seed_defaults":    true,
		})
		if createRec.Code != http.StatusCreated {
			t.Fatalf("create queue location failed: %d %s", createRec.Code, createRec.Body.String())
		}
		var detail db.QueueLocationDetail
		if err := json.Unmarshal(createRec.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		counter = detail.Counters[0].ID
	}
	for _, typ := range []string{"wifi", "form"} {
		rec := doJSON(t, h, "POST", "/api/v1/qr/campaigns", token, map[string]any{"name": "Test " + typ, "short_code": "test-" + typ, "target_type": typ, "wifi_ssid": "Rete Demo", "wifi_password": "test-only", "wifi_encryption": "WPA", "default_locale": "it", "form_schema": map[string]any{"heading": "Vinci un weekend", "ask_name": true, "ask_email": true}})
		if rec.Code != 201 {
			t.Fatal(typ, rec.Code, rec.Body.String())
		}
	}
	ts := httptest.NewServer(h)
	defer ts.Close()
	cmd := exec.Command("node", "../../../web/showroom/mobile-check.mjs", ts.URL, counter)
	cmd.Env = append(os.Environ(), "WHY_TEST_TOKEN="+token)
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}
