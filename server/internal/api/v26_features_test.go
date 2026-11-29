package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestV26WebhookTestTriggerToggleTestFireAndCAPEmergencyDispatch(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	var testHits atomic.Int32
	var emergencyHits atomic.Int32
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		if m["event"] == "test" {
			testHits.Add(1)
		}
		if m["event"] == "emergency" {
			emergencyHits.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	// 1. Create webhook & exercise POST /api/v1/webhooks/{id}/test
	whkCreate := doJSON(t, h, http.MethodPost, "/api/v1/webhooks", token, map[string]any{
		"name":   "Emergency Hook",
		"url":    hookSrv.URL + "/events",
		"events": []string{"emergency", "approval"},
	})
	if whkCreate.Code != http.StatusCreated {
		t.Fatalf("create webhook failed: %d %s", whkCreate.Code, whkCreate.Body.String())
	}
	var hook struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(whkCreate.Body.Bytes(), &hook)

	whkTest := doJSON(t, h, http.MethodPost, "/api/v1/webhooks/"+hook.ID+"/test", token, nil)
	if whkTest.Code != http.StatusOK || !strings.Contains(whkTest.Body.String(), `"status":"sent"`) {
		t.Fatalf("webhook test endpoint failed: %d %s", whkTest.Code, whkTest.Body.String())
	}
	if testHits.Load() != 1 {
		t.Fatalf("expected 1 webhook test delivery, got %d", testHits.Load())
	}

	// 2. Create MQTT trigger, test fire -> Priority 2 ZoneOverride, then disable -> 403 on test fire
	trgCreate := doJSON(t, h, http.MethodPost, "/api/v1/triggers", token, map[string]any{
		"name":         "whysignage/triggers/promo",
		"source_type":  "mqtt",
		"zone_id":      "main",
		"media_type":   "web",
		"url":          "https://promo.local/offer",
		"duration_sec": 90,
	})
	if trgCreate.Code != http.StatusCreated {
		t.Fatalf("create trigger failed: %d %s", trgCreate.Code, trgCreate.Body.String())
	}
	var trg struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(trgCreate.Body.Bytes(), &trg)

	fireRec := doJSON(t, h, http.MethodPost, "/api/v1/triggers/"+trg.ID+"/test", token, nil)
	if fireRec.Code != http.StatusAccepted || !strings.Contains(fireRec.Body.String(), `"status":"triggered"`) {
		t.Fatalf("trigger test fire failed: %d %s", fireRec.Code, fireRec.Body.String())
	}

	ovsRec := doJSON(t, h, http.MethodGet, "/api/v1/overrides", token, nil)
	if !strings.Contains(ovsRec.Body.String(), "TEST TRIGGER: whysignage/triggers/promo") {
		t.Fatalf("expected test fire override persisted, got %s", ovsRec.Body.String())
	}

	togRec := doJSON(t, h, http.MethodPatch, "/api/v1/triggers/"+trg.ID, token, map[string]bool{
		"enabled": false,
	})
	if togRec.Code != http.StatusOK || !strings.Contains(togRec.Body.String(), `"enabled":false`) {
		t.Fatalf("trigger toggle failed: %d %s", togRec.Code, togRec.Body.String())
	}

	disabledFire := doJSON(t, h, http.MethodPost, "/api/v1/triggers/"+trg.ID+"/test", token, nil)
	if disabledFire.Code != http.StatusForbidden {
		t.Fatalf("expected 403 firing disabled trigger, got %d %s", disabledFire.Code, disabledFire.Body.String())
	}

	// 3. CAP Emergency ingest dispatches "emergency" notification asynchronously
	capXML := `<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
		<identifier>CAP-V26-01</identifier><status>Actual</status><msgType>Alert</msgType>
		<info><urgency>Immediate</urgency><severity>Extreme</severity><headline>Allerta Incendio</headline></info>
	</alert>`
	capReq := httptest.NewRequest(http.MethodPost, "/api/v1/cap/ingest", strings.NewReader(capXML))
	capReq.Header.Set("Authorization", "Bearer "+token)
	capRec := httptest.NewRecorder()
	h.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusCreated {
		t.Fatalf("CAP ingest failed: %d %s", capRec.Code, capRec.Body.String())
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if emergencyHits.Load() >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if emergencyHits.Load() != 1 {
		t.Fatalf("expected 1 emergency notification dispatched, got %d", emergencyHits.Load())
	}
}
