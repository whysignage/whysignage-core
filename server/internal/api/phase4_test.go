package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/videowall"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

func TestPhase4EdgeAIDataBoundAndVideowall(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// 1. Plugin Store contains the 2 official Phase 4 AI Edge plugins (total >= 14)
	storeRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", adminToken, nil)
	var catalog []pluginstore.CatalogEntry
	_ = json.Unmarshal(storeRec.Body.Bytes(), &catalog)
	if len(catalog) < 14 {
		t.Fatalf("expected >= 14 catalog plugins, got %d", len(catalog))
	}
	var hasVision, hasVoice bool
	for _, p := range catalog {
		if p.ID == "com.whysignage.ai-audience-counter" {
			hasVision = true
		}
		if p.ID == "com.whysignage.ai-voice-kiosk" {
			hasVoice = true
		}
	}
	if !hasVision || !hasVoice {
		t.Fatalf("missing Phase 4 official AI plugins: vision=%v voice=%v", hasVision, hasVoice)
	}

	// 2. Community public branding & empty SSO providers defaults
	pubBrand := doJSON(t, h, http.MethodGet, "/api/v1/branding", "", nil)
	if pubBrand.Code != http.StatusOK || !strings.Contains(pubBrand.Body.String(), "WhySignage") {
		t.Fatalf("public branding lookup failed: %d %s", pubBrand.Code, pubBrand.Body.String())
	}
	pubSSO := doJSON(t, h, http.MethodGet, "/api/v1/sso/providers/public", "", nil)
	if pubSSO.Code != http.StatusOK || strings.TrimSpace(pubSSO.Body.String()) != "[]" {
		t.Fatalf("expected empty community SSO list, got %d %s", pubSSO.Code, pubSSO.Body.String())
	}

	// 3. Pair device -> test GDPR Edge AI filter (reject PII with 400, accept anonymous telemetry)
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]int{"open_minutes": 15})
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	code := "P4AI-EDGE"
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID: wsModel.ServerID, DevicePubEd25519: devPubB64, DevicePubX25519: wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment: wscrypto.ComputeCodeCommitment(code, devPubB64), Hostname: "ai-totem-01", OSType: "linux",
	})
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairResp)
	doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", adminToken, protocol.ApproveDeviceRequest{
		ConfirmationCode: code, Name: "Totem AI Ingress",
	})

	piiPayload := []byte(`[{"sensor_kind":"vision_anonymous","occupancy_count":2,"face_image":"forbidden_b64"}]`)
	piiResp := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/edge-ai/events", pairResp.DeviceID, devPriv, piiPayload)
	if piiResp.Code != http.StatusBadRequest || !strings.Contains(piiResp.Body.String(), "GDPR_PII_REJECTED") {
		t.Fatalf("expected 400 GDPR_PII_REJECTED, got %d %s", piiResp.Code, piiResp.Body.String())
	}

	anonPayload := []byte(`[{"zone_id":"main","sensor_kind":"vision_anonymous","occupancy_count":6,"dwell_ms_avg":5400,"intent":"wayfinder:bldg-hq"}]`)
	anonResp := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/edge-ai/events", pairResp.DeviceID, devPriv, anonPayload)
	if anonResp.Code != http.StatusCreated {
		t.Fatalf("anonymous edge AI ingest failed: %d %s", anonResp.Code, anonResp.Body.String())
	}
	aiSummary := doJSON(t, h, http.MethodGet, "/api/v1/analytics/edge-ai", adminToken, nil)
	if aiSummary.Code != http.StatusOK || !strings.Contains(aiSummary.Body.String(), `"total_events":1`) {
		t.Fatalf("edge AI analytics unexpected: %d %s", aiSummary.Code, aiSummary.Body.String())
	}

	// 6. Data-Bound Dynamic Widget CSV Sync & Offline Read
	csvFeed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("product,price\nCappuccino,1.80\nBrioche,1.50\n"))
	}))
	defer csvFeed.Close()

	dbRec := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources", adminToken, map[string]string{
		"name": "Bar Menu CSV",
		"kind": "csv",
		"url":  csvFeed.URL,
	})
	if dbRec.Code != http.StatusCreated {
		t.Fatalf("create databound source failed: %d", dbRec.Code)
	}
	var dbSrc db.DataBoundSourceRecord
	_ = json.Unmarshal(dbRec.Body.Bytes(), &dbSrc)

	syncRec := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources/"+dbSrc.ID+"/sync", adminToken, nil)
	if syncRec.Code != http.StatusOK || !strings.Contains(syncRec.Body.String(), "Cappuccino") {
		t.Fatalf("databound sync failed: %d %s", syncRec.Code, syncRec.Body.String())
	}
	cachedRec := doJSON(t, h, http.MethodGet, "/api/v1/databound/sources/"+dbSrc.ID+"/data", adminToken, nil)
	if cachedRec.Code != http.StatusOK || !strings.Contains(cachedRec.Body.String(), "Brioche") {
		t.Fatalf("databound cached read failed: %d %s", cachedRec.Code, cachedRec.Body.String())
	}

	// 7. Videowall & Bezel Compensation CRUD + Tiles
	vwRec := doJSON(t, h, http.MethodPost, "/api/v1/videowalls", adminToken, videowall.WallLayout{
		Name:           "Showroom 2x2 Wall",
		Rows:           2,
		Cols:           2,
		ScreenWidthMM:  1200,
		ScreenHeightMM: 680,
		BezelLeftMM:    5,
		BezelRightMM:   5,
		BezelTopMM:     5,
		BezelBottomMM:  5,
		Assignments:    map[string]string{"0:0": pairResp.DeviceID},
	})
	if vwRec.Code != http.StatusCreated {
		t.Fatalf("create videowall failed: %d %s", vwRec.Code, vwRec.Body.String())
	}
	var createdVW videowall.WallLayout
	_ = json.Unmarshal(vwRec.Body.Bytes(), &createdVW)

	tilesRec := doJSON(t, h, http.MethodGet, "/api/v1/videowalls/"+createdVW.ID+"/tiles", adminToken, nil)
	if tilesRec.Code != http.StatusOK || !strings.Contains(tilesRec.Body.String(), `"total_canvas_width_mm":2410`) {
		t.Fatalf("videowall tiles failed: %d %s", tilesRec.Code, tilesRec.Body.String())
	}
}
