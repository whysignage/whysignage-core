package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestV220SAMLMetadataAndWayfinderRouteAnalytics(t *testing.T) {
	h, _, ws := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Create SAML provider -> GET /api/v1/auth/sso/saml/{id}/metadata returns valid SP Metadata XML
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", token, map[string]any{
		"name": "Corporate IdP",
		"kind": "saml",
		"config": map[string]any{
			"entity_id": "https://signage.example.local/sp",
		},
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create saml provider: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	metaReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/saml/"+created.ID+"/metadata", nil)
	metaReq.Host = "signage.example.local"
	metaRec := httptest.NewRecorder()
	h.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for SAML metadata, got %d %s", metaRec.Code, metaRec.Body.String())
	}
	if ct := metaRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/samlmetadata+xml") {
		t.Fatalf("expected samlmetadata+xml Content-Type, got %q", ct)
	}
	xmlBody := metaRec.Body.String()
	if !strings.Contains(xmlBody, `entityID="https://signage.example.local/sp"`) ||
		!strings.Contains(xmlBody, "/api/v1/auth/sso/saml/"+created.ID+"/acs") ||
		!strings.Contains(xmlBody, "md:SPSSODescriptor") {
		t.Fatalf("unexpected SAML SP metadata XML:\n%s", xmlBody)
	}

	// Non-SAML provider rejects metadata endpoint with 400
	oidcRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", token, map[string]any{
		"name":   "OIDC IdP",
		"kind":   "oidc",
		"config": map[string]any{"issuer": "https://idp.local"},
	})
	var oidcCreated struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(oidcRec.Body.Bytes(), &oidcCreated)
	badMeta := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/saml/"+oidcCreated.ID+"/metadata", nil)
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badMeta)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-SAML metadata request, got %d", badRec.Code)
	}

	// 2. Wayfinder route interaction analytics aggregation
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
