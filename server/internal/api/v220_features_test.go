package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestV220WayfinderRouteAnalytics(t *testing.T) {
	h, _, ws := newTestServer(t)
	token := setupAdminToken(t, h)

	// Wayfinder route interaction analytics aggregation
	devID, devPriv := pairTestDevice(t, h, token, ws.ServerID, "Kiosk Wayfinder")

	nowISO := time.Now().UTC().Format(time.RFC3339)
	payload, _ := json.Marshal([]protocol.TouchInteractionRecord{
		{
			DeviceID:          devID,
			ZoneID:            "z-wf",
			ContentID:         "HQ → Sala Convegni",
			EventType:         "wayfinder_route",
			DeeplinkURI:       "whysignage://wayfinder/route?building=bldg-hq&dest=Sala%20Convegni",
			SessionDurationMs: 4500,
			OccurredAtUTC:     nowISO,
		},
		{
			DeviceID:          devID,
			ZoneID:            "z-wf",
			ContentID:         "HQ → Sala Convegni",
			EventType:         "wayfinder_route",
			DeeplinkURI:       "whysignage://wayfinder/route?building=bldg-hq&dest=Sala%20Convegni",
			SessionDurationMs: 3200,
			OccurredAtUTC:     nowISO,
		},
	})
	ingRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/interactions", devID, devPriv, payload)
	if ingRec.Code != http.StatusAccepted {
		t.Fatalf("post interactions: %d %s", ingRec.Code, ingRec.Body.String())
	}

	analyticsRec := doJSON(t, h, http.MethodGet, "/api/v1/analytics/interactions", token, nil)
	if analyticsRec.Code != http.StatusOK {
		t.Fatalf("get interactions analytics: %d %s", analyticsRec.Code, analyticsRec.Body.String())
	}
	var parsed struct {
		ByEventType        map[string]int `json:"by_event_type"`
		TopWayfinderRoutes map[string]int `json:"top_wayfinder_routes"`
	}
	if err := json.Unmarshal(analyticsRec.Body.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.ByEventType["wayfinder_route"] != 2 {
		t.Fatalf("expected by_event_type[wayfinder_route]=2, got %+v", parsed.ByEventType)
	}
	if parsed.TopWayfinderRoutes["HQ → Sala Convegni"] != 2 {
		t.Fatalf("expected top_wayfinder_routes['HQ → Sala Convegni']=2, got %+v", parsed.TopWayfinderRoutes)
	}
}
