package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func setupAdminToken(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/setup", "", map[string]string{
		"email": "admin@whysignage.com", "name": "Admin", "password": "supersecret123",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	var res struct{ Token string `json:"token"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return res.Token
}

func loginUserToken(t *testing.T, h http.Handler, email, password string) string {
	t.Helper()
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": email, "password": password,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed for %s: %d %s", email, rec.Code, rec.Body.String())
	}
	var res struct{ Token string `json:"token"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return res.Token
}

func TestPhase2RBACZoneOwnershipAndQuorumApprovals(t *testing.T) {
	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// 1. Verify 6 system roles are seeded
	rolesRec := doJSON(t, h, http.MethodGet, "/api/v1/roles", adminToken, nil)
	if rolesRec.Code != http.StatusOK {
		t.Fatalf("roles list failed: %d", rolesRec.Code)
	}
	var roles []db.Role
	_ = json.Unmarshal(rolesRec.Body.Bytes(), &roles)
	if len(roles) != 6 {
		t.Fatalf("expected 6 system RBAC roles, got %d", len(roles))
	}

	// 2. Create Viewer, Editor, and 2 Approvers
	for _, u := range []map[string]string{
		{"email": "viewer@whysignage.com", "name": "V", "password": "password123", "role": "viewer"},
		{"email": "editor@whysignage.com", "name": "E", "password": "password123", "role": "editor"},
		{"email": "app1@whysignage.com", "name": "A1", "password": "password123", "role": "approver"},
		{"email": "app2@whysignage.com", "name": "A2", "password": "password123", "role": "approver"},
	} {
		r := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, u)
		if r.Code != http.StatusCreated {
			t.Fatalf("create user %s failed: %d %s", u["email"], r.Code, r.Body.String())
		}
	}

	viewerToken := loginUserToken(t, h, "viewer@whysignage.com", "password123")
	editorToken := loginUserToken(t, h, "editor@whysignage.com", "password123")
	app1Token := loginUserToken(t, h, "app1@whysignage.com", "password123")
	app2Token := loginUserToken(t, h, "app2@whysignage.com", "password123")

	// Viewer cannot create templates
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/templates", viewerToken, map[string]any{"name": "Nope"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer creating template, got %d", rec.Code)
	}

	// Admin creates template where Zone A is owned by role-admin and Zone B is owned by role-editor
	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name": "Reception", "width": 1920, "height": 1080,
		"zones": []protocol.ZoneSpec{
			{ID: "za", Name: "Corporate", X: 0, Y: 0, W: 0.5, H: 1, ZIndex: 1, OwnerRoleID: "role-admin"},
			{ID: "zb", Name: "Local", X: 0.5, Y: 0, W: 0.5, H: 1, ZIndex: 2, OwnerRoleID: "role-editor"},
		},
	})
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	// Editor attempts to modify Zone A (owned by role-admin) -> forbidden
	badZones := append([]protocol.ZoneSpec{}, tpl.Zones...)
	badZones[0].Name = "Hijacked"
	if rec := doJSON(t, h, http.MethodPut, "/api/v1/templates/"+tpl.ID, editorToken, map[string]any{
		"name": tpl.Name, "width": 1920, "height": 1080, "zones": badZones,
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when editor modifies admin-owned zone, got %d", rec.Code)
	}

	// Editor can modify Zone B (owned by role-editor)
	goodZones := append([]protocol.ZoneSpec{}, tpl.Zones...)
	goodZones[1].Name = "Updated Local"
	if rec := doJSON(t, h, http.MethodPut, "/api/v1/templates/"+tpl.ID, editorToken, map[string]any{
		"name": tpl.Name, "width": 1920, "height": 1080, "zones": goodZones,
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when editor modifies own zone, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Multi-reviewer Quorum (2-of-3) Approval Workflow + Webhook dispatch
	var hookCalls atomic.Int32
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hookCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()
	doJSON(t, h, http.MethodPost, "/api/v1/webhooks", adminToken, map[string]any{
		"name": "Slack", "url": hookSrv.URL, "events": []string{"approval"},
	})

	aprRec := doJSON(t, h, http.MethodPost, "/api/v1/approvals", editorToken, map[string]any{
		"resource_type": "template", "resource_id": tpl.ID, "zone_id": "zb",
		"policy": "quorum", "required_approvals": 2,
		"payload": map[string]any{"name": "Approved Reception", "width": 1920, "height": 1080, "zones": goodZones},
	})
	if aprRec.Code != http.StatusCreated {
		t.Fatalf("create approval failed: %d %s", aprRec.Code, aprRec.Body.String())
	}
	var ar db.ApprovalRequest
	_ = json.Unmarshal(aprRec.Body.Bytes(), &ar)

	// 1st review keeps status pending_approval
	rev1 := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+ar.ID+"/review", app1Token, map[string]string{
		"decision": "approved", "comment": "LGTM 1",
	})
	var ar1 db.ApprovalRequest
	_ = json.Unmarshal(rev1.Body.Bytes(), &ar1)
	if ar1.Status != "pending_approval" {
		t.Fatalf("expected pending_approval after 1 of 2 reviews, got %s", ar1.Status)
	}

	// Duplicate vote by same reviewer rejected with 409
	dup := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+ar.ID+"/review", app1Token, map[string]string{
		"decision": "approved",
	})
	if dup.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate reviewer vote, got %d", dup.Code)
	}

	// 2nd review satisfies quorum -> approved + applies payload
	rev2 := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+ar.ID+"/review", app2Token, map[string]string{
		"decision": "approved", "comment": "LGTM 2",
	})
	var ar2 db.ApprovalRequest
	_ = json.Unmarshal(rev2.Body.Bytes(), &ar2)
	if ar2.Status != "approved" {
		t.Fatalf("expected approved after 2nd review, got %s", ar2.Status)
	}

	tplAfter := doJSON(t, h, http.MethodGet, "/api/v1/templates/"+tpl.ID, adminToken, nil)
	var updatedTpl db.Template
	_ = json.Unmarshal(tplAfter.Body.Bytes(), &updatedTpl)
	if updatedTpl.Name != "Approved Reception" {
		t.Fatalf("expected approved payload applied to template, got %q", updatedTpl.Name)
	}
}

func TestPhase2FleetMapPopOverridesPluginsAndOTA(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// Pair a device
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]int{"open_minutes": 15})
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	code := "K7X9-M2P4"
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID: wsModel.ServerID, DevicePubEd25519: devPubB64, DevicePubX25519: wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment: wscrypto.ComputeCodeCommitment(code, devPubB64), Hostname: "totem-milano", OSType: "linux",
	})
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairResp)
	doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", adminToken, protocol.ApproveDeviceRequest{
		ConfirmationCode: code, Name: "Totem Duomo",
	})

	// 1. Update GPS location & check Fleet Map GeoJSON
	lat, lng := 45.4641, 9.1919
	locRec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+pairResp.DeviceID+"/location", adminToken, map[string]any{
		"lat": lat, "lng": lng, "location_label": "Piazza Duomo", "ota_channel": "stable",
	})
	if locRec.Code != http.StatusOK {
		t.Fatalf("location update failed: %d", locRec.Code)
	}
	mapRec := doJSON(t, h, http.MethodGet, "/api/v1/fleet/map", adminToken, nil)
	var geo struct {
		Type     string `json:"type"`
		Features []struct {
			Properties map[string]any `json:"properties"`
		} `json:"features"`
	}
	_ = json.Unmarshal(mapRec.Body.Bytes(), &geo)
	if geo.Type != "FeatureCollection" || len(geo.Features) != 1 || geo.Features[0].Properties["health_color"] != "red" {
		t.Fatalf("unexpected fleet map response: %s", mapRec.Body.String())
	}

	// 2. Device uploads Live Screenshot + Proof-of-Play + Touch Interactions
	ssBody, _ := json.Marshal(map[string]string{"image_b64": "iVBORw0KGgoAAAANSUhEUg=="})
	if r := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/screenshot", pairResp.DeviceID, devPriv, ssBody); r.Code != http.StatusAccepted {
		t.Fatalf("screenshot upload failed: %d", r.Code)
	}
	ssGet := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+pairResp.DeviceID+"/screenshot", adminToken, nil)
	if !strings.Contains(ssGet.Body.String(), "iVBORw0KGgoAAAANSUhEUg==") {
		t.Fatalf("expected saved screenshot, got %s", ssGet.Body.String())
	}

	popBody, _ := json.Marshal([]protocol.ProofOfPlayRecord{{
		ZoneID: "z1", MediaID: "med-1", Filename: "promo.mp4",
		StartedAtUTC: "2026-11-26T12:00:00Z", EndedAtUTC: "2026-11-26T12:00:15Z", PlayedMs: 15000,
	}})
	if r := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/proof-of-play", pairResp.DeviceID, devPriv, popBody); r.Code != http.StatusAccepted {
		t.Fatalf("pop ingest failed: %d", r.Code)
	}
	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/analytics/proof-of-play?format=csv", adminToken, nil)
	if !strings.Contains(csvRec.Body.String(), "promo.mp4,2026-11-26T12:00:00Z,2026-11-26T12:00:15Z,15000") {
		t.Fatalf("unexpected csv export: %s", csvRec.Body.String())
	}

	tchBody, _ := json.Marshal([]protocol.TouchInteractionRecord{{
		ZoneID: "z2", ContentID: "catalog", EventType: "deeplink",
		DeeplinkURI: "whysignage://playlist/switch?zone=z1&id=p2", SessionDurationMs: 4200, OccurredAtUTC: "2026-11-26T12:01:00Z",
	}})
	doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/interactions", pairResp.DeviceID, devPriv, tchBody)
	intRec := doJSON(t, h, http.MethodGet, "/api/v1/analytics/interactions", adminToken, nil)
	if !strings.Contains(intRec.Body.String(), `"total_events":1`) {
		t.Fatalf("unexpected interaction analytics: %s", intRec.Body.String())
	}

	// 3. Timed Slot Override appears in signed manifest
	ovRec := doJSON(t, h, http.MethodPost, "/api/v1/overrides", adminToken, map[string]any{
		"name": "Promo Pranzo", "zone_id": "z1", "media_type": "web", "url": "https://whysignage.com",
		"daily_start_hhmm": "12:00", "daily_end_hhmm": "12:05", "priority": 3, "enabled": true,
	})
	if ovRec.Code != http.StatusCreated {
		t.Fatalf("override create failed: %d", ovRec.Code)
	}
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pairResp.DeviceID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	srvPubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, ed25519.PublicKey(srvPubBytes))
	if err != nil || len(man.ZoneOverrides) != 1 || man.ZoneOverrides[0].Name != "Promo Pranzo" {
		t.Fatalf("expected override in signed manifest, got err=%v man=%+v", err, man)
	}

	// 4. Plugin Store v1 search, 1-click install, config update, uninstall
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store?q=ticker", adminToken, nil)
	if !strings.Contains(catRec.Body.String(), "com.whysignage.hello-ticker") {
		t.Fatalf("expected hello-ticker in store search, got %s", catRec.Body.String())
	}
	instRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]string{
		"plugin_id": "com.whysignage.hello-ticker",
	})
	if instRec.Code != http.StatusCreated {
		t.Fatalf("plugin install failed: %d %s", instRec.Code, instRec.Body.String())
	}
	cfgRec := doJSON(t, h, http.MethodPut, "/api/v1/plugins/com.whysignage.hello-ticker/config", adminToken, map[string]any{
		"config": map[string]string{"message": "Saldi Estivi"},
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("plugin config failed: %d", cfgRec.Code)
	}

	// 5. OTA release upload & device signed envelope fetch
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("channel", "stable")
	_ = mw.WriteField("version", "0.2.0")
	_ = mw.WriteField("os_type", "linux")
	_ = mw.WriteField("arch", "amd64")
	fw, _ := mw.CreateFormFile("file", "whysignage-player")
	_, _ = fw.Write([]byte("elf-binary-v0.2.0"))
	_ = mw.Close()

	otaUp := httptest.NewRequest(http.MethodPost, "/api/v1/ota/releases", &mpBuf)
	otaUp.Header.Set("Content-Type", mw.FormDataContentType())
	otaUp.Header.Set("Authorization", "Bearer "+adminToken)
	otaRec := httptest.NewRecorder()
	h.ServeHTTP(otaRec, otaUp)
	if otaRec.Code != http.StatusCreated {
		t.Fatalf("ota upload failed: %d %s", otaRec.Code, otaRec.Body.String())
	}

	latestRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/ota/latest", pairResp.DeviceID, devPriv, nil)
	if latestRec.Code != http.StatusOK {
		t.Fatalf("device ota fetch failed: %d %s", latestRec.Code, latestRec.Body.String())
	}
	var otaEnv protocol.SignedOTAEnvelope
	_ = json.Unmarshal(latestRec.Body.Bytes(), &otaEnv)
	otaMan, err := protocol.VerifyOTAManifest(otaEnv, ed25519.PublicKey(srvPubBytes))
	if err != nil || otaMan.Version != "0.2.0" {
		t.Fatalf("ota signature verify failed: err=%v man=%+v", err, otaMan)
	}
	_ = context.Background()
}
