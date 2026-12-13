package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV29RebootCommandWayfinderHebrewRTLAndDataBoundHeaders(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, repo, _ := newTestServer(t)
	token := setupAdminToken(t, h)
	ctx := context.Background()
	ws, err := repo.GetDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("get default workspace: %v", err)
	}

	// 1. Create & approve device, dispatch remote reboot -> 202 + audit log
	if err := repo.UpsertPendingDevice(ctx, &db.Device{
		ID: "dev-reb-1", WorkspaceID: ws.ID, Name: "Totem Nord", Hostname: "totem-nord",
		OSType: "linux", Resolution: "1920x1080", PubEd25519: "pk-reb",
		PairingStatus: "pending", Status: "online", TelemetryJSON: "{}",
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ApproveDevice(ctx, "dev-reb-1", "Totem Nord", "", ""); err != nil {
		t.Fatal(err)
	}

	rebRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/dev-reb-1/command", token, map[string]string{
		"action": "reboot",
	})
	if rebRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for reboot command, got %d %s", rebRec.Code, rebRec.Body.String())
	}
	if !strings.Contains(rebRec.Body.String(), `"action":"reboot"`) || !strings.Contains(rebRec.Body.String(), "riavvio") {
		t.Fatalf("unexpected reboot command response: %s", rebRec.Body.String())
	}

	eventsRec := doJSON(t, h, http.MethodGet, "/api/v1/devices/dev-reb-1/events", token, nil)
	if !strings.Contains(eventsRec.Body.String(), "DEVICE_REBOOT_REQUESTED") {
		t.Fatalf("expected DEVICE_REBOOT_REQUESTED in device events, got %s", eventsRec.Body.String())
	}

	// 2. Wayfinder Hebrew RTL route & PWA
	bldg := wayfinder.Building{
		ID: "b-he", Name: "Tower", DefaultLocale: "he",
		Floors: []wayfinder.Floor{
			{ID: "f0", Level: 0, Label: "קומה 0", WidthM: 50, HeightM: 30},
			{ID: "f1", Level: 1, Label: "קומה 1", WidthM: 50, HeightM: 30},
		},
		Nodes: []wayfinder.NavNode{
			{ID: "n0", FloorID: "f0", X: 5, Y: 5, Kind: "kiosk", Accessible: true, Label: "כניסה"},
			{ID: "n1", FloorID: "f1", X: 25, Y: 10, Kind: "poi", Accessible: true, Label: "קבלה"},
		},
		Edges: []wayfinder.NavEdge{
			{ID: "e1", FromNodeID: "n0", ToNodeID: "n1", DistanceM: 12, Accessible: true, Bidirectional: true, Kind: "elevator"},
		},
		POIs: []wayfinder.POI{
			{ID: "poi-1", NodeID: "n1", FloorID: "f1", Name: "Reception", Category: "info", I18nNames: map[string]string{"he": "קבלה"}},
		},
	}
	wfSave := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", token, bldg)
	if wfSave.Code != http.StatusCreated && wfSave.Code != http.StatusOK {
		t.Fatalf("save wayfinder building failed: %d %s", wfSave.Code, wfSave.Body.String())
	}

	routeRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings/b-he/route", token, map[string]any{
		"from_node_id":    "n0",
		"to_node_id":      "n1",
		"accessible_only": true,
		"locale":          "he",
	})
	if routeRec.Code != http.StatusOK {
		t.Fatalf("hebrew route failed: %d %s", routeRec.Code, routeRec.Body.String())
	}
	if !strings.Contains(routeRec.Body.String(), "עלה במעלית") {
		t.Fatalf("expected Hebrew elevator instruction, got %s", routeRec.Body.String())
	}

	pwaRec := doJSON(t, h, http.MethodGet, "/wayfinder/pwa/b-he?locale=he", "", nil)
	if pwaRec.Code != http.StatusOK {
		t.Fatalf("wayfinder pwa he failed: %d", pwaRec.Code)
	}
	pwaBody := pwaRec.Body.String()
	if !strings.Contains(pwaBody, `<html lang="he" dir="rtl"`) || !strings.Contains(pwaBody, `<option value="he">`) {
		t.Fatalf("expected lang=\"he\" dir=\"rtl\" and hebrew selector in PWA, got %s", pwaBody[:300])
	}

	// 3. DataBound source with google_sheets kind, root_path & custom HTTP header sync
	var seenAuth string
	sheetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("item,price\nCaffe,1.50\n"))
	}))
	defer sheetSrv.Close()

	dbCreate := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources", token, map[string]any{
		"name":      "Listino Cloud",
		"kind":      "google_sheets",
		"url":       sheetSrv.URL,
		"root_path": "data.items",
		"headers":   map[string]string{"Authorization": "Bearer v29-secret"},
	})
	if dbCreate.Code != http.StatusCreated {
		t.Fatalf("create databound google_sheets failed: %d %s", dbCreate.Code, dbCreate.Body.String())
	}
	var src db.DataBoundSourceRecord
	_ = json.Unmarshal(dbCreate.Body.Bytes(), &src)
	if src.Kind != "google_sheets" || src.RootPath != "data.items" || strings.Contains(dbCreate.Body.String(), "v29-secret") {
		t.Fatalf("expected kind/root_path, but not credentials in response, got %+v", src)
	}

	syncRec := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources/"+src.ID+"/sync", token, nil)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync databound google_sheets failed: %d %s", syncRec.Code, syncRec.Body.String())
	}
	if seenAuth != "Bearer v29-secret" || !strings.Contains(syncRec.Body.String(), `"Caffe"`) {
		t.Fatalf("expected custom header forwarded & CSV parsed, auth=%q body=%s", seenAuth, syncRec.Body.String())
	}
}
