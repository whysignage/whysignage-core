package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV212MultiTenantIsolationPairingManifestOTA(t *testing.T) {
	h, _, defaultWS := newTestServer(t)
	defaultToken := setupAdminToken(t, h)

	// 1. Provision Tenant B and verify isolated workspace context & server_id after switch
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", defaultToken, map[string]any{
		"name":   "Retail Tenant B",
		"locale": "en",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create tenant B failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var tenantB db.Workspace
	_ = json.Unmarshal(createRec.Body.Bytes(), &tenantB)
	if tenantB.ID == "" || tenantB.ID == defaultWS.ID || tenantB.ServerID == defaultWS.ServerID {
		t.Fatalf("expected distinct tenant B workspace & server_id, got %+v", tenantB)
	}

	swRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants/"+tenantB.ID+"/switch", defaultToken, nil)
	if swRec.Code != http.StatusOK {
		t.Fatalf("switch to tenant B failed: %d %s", swRec.Code, swRec.Body.String())
	}
	var swRes struct {
		Token     string       `json:"token"`
		Workspace db.Workspace `json:"workspace"`
	}
	_ = json.Unmarshal(swRec.Body.Bytes(), &swRes)
	tenantBToken := swRes.Token

	// GET /api/v1/workspace with Tenant B JWT must return Tenant B
	getWSRec := doJSON(t, h, http.MethodGet, "/api/v1/workspace", tenantBToken, nil)
	if getWSRec.Code != http.StatusOK {
		t.Fatalf("get workspace for tenant B failed: %d %s", getWSRec.Code, getWSRec.Body.String())
	}
	var activeWS db.Workspace
	_ = json.Unmarshal(getWSRec.Body.Bytes(), &activeWS)
	if activeWS.ID != tenantB.ID || activeWS.ServerID != tenantB.ServerID {
		t.Fatalf("expected workspace %s (%s), got %s (%s)", tenantB.ID, tenantB.ServerID, activeWS.ID, activeWS.ServerID)
	}

	// Open Tenant B pairing window -> must not open default workspace's pairing window
	winRec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", tenantBToken, map[string]int{"open_minutes": 15})
	if winRec.Code != http.StatusOK {
		t.Fatalf("open tenant B pairing window failed: %d %s", winRec.Code, winRec.Body.String())
	}
	defAfter := doJSON(t, h, http.MethodGet, "/api/v1/workspace", defaultToken, nil)
	var defWSCheck db.Workspace
	_ = json.Unmarshal(defAfter.Body.Bytes(), &defWSCheck)
	if defWSCheck.PairingWindowUntil != "" {
		t.Fatalf("expected default workspace pairing window to remain closed, got %q", defWSCheck.PairingWindowUntil)
	}

	// Create enrollment token in Tenant B -> qr_payload must use Tenant B's server_id
	etkRec := doJSON(t, h, http.MethodPost, "/api/v1/enrollment-tokens", tenantBToken, map[string]any{
		"max_uses":                3,
		"ttl_minutes":             30,
		"require_manual_approval": false,
	})
	if etkRec.Code != http.StatusCreated {
		t.Fatalf("create tenant B enrollment token failed: %d %s", etkRec.Code, etkRec.Body.String())
	}
	var etkRes struct {
		Token     string `json:"token"`
		QRPayload string `json:"qr_payload"`
	}
	_ = json.Unmarshal(etkRec.Body.Bytes(), &etkRes)
	if !strings.Contains(etkRes.QRPayload, tenantB.ServerID) {
		t.Fatalf("expected enrollment QR to contain tenant B server_id %s, got %q", tenantB.ServerID, etkRes.QRPayload)
	}

	// Cross-tenant enrollment token rejection: Tenant B token against default server_id stays queued (decoy), NOT approved
	crossPub, crossPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, crossXPub, _ := wscrypto.GenerateX25519KeyPair()
	crossPubB64 := wscrypto.EncodeBase64(crossPub)
	crossPair := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         defaultWS.ServerID,
		DevicePubEd25519: crossPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(crossXPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment("CROS-1234", crossPubB64),
		Hostname:         "cross-tenant-dev",
		OSType:           "linux",
		EnrollmentToken:  etkRes.Token,
	})
	var crossResp protocol.PairResponse
	_ = json.Unmarshal(crossPair.Body.Bytes(), &crossResp)
	crossSt := doDeviceSigned(t, h, http.MethodGet, "/api/v1/pair/status/"+crossResp.DeviceID, crossResp.DeviceID, crossPriv, nil)
	if strings.Contains(crossSt.Body.String(), `"approved"`) {
		t.Fatalf("cross-tenant enrollment token must NOT approve device on wrong server_id")
	}

	// Pair & approve device on Tenant B
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	code := "TENB-9012"
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         tenantB.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code, devPubB64),
		Hostname:         "tenant-b-display",
		OSType:           "linux",
	})
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairResp)
	appRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", tenantBToken, protocol.ApproveDeviceRequest{
		ConfirmationCode: code,
		Name:             "Tenant B Display 1",
	})
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve tenant B device failed: %d %s", appRec.Code, appRec.Body.String())
	}

	// Pair status must return Tenant B's server_public_key and workspace_id
	stRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/pair/status/"+pairResp.DeviceID, pairResp.DeviceID, devPriv, nil)
	if stRec.Code != http.StatusOK {
		t.Fatalf("pair status failed: %d %s", stRec.Code, stRec.Body.String())
	}
	var stResp protocol.PairStatusResponse
	_ = json.Unmarshal(stRec.Body.Bytes(), &stResp)
	if stResp.WorkspaceID != tenantB.ID || stResp.ServerPublicKey != tenantB.ServerPubEd25519 {
		t.Fatalf("expected pair status for tenant B key/workspace, got %+v", stResp)
	}

	// Manifest must verify against Tenant B's Ed25519 key and fail against default workspace's key
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pairResp.DeviceID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("tenant B device manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var manEnv protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &manEnv)
	tenantBPubBytes, _ := wscrypto.DecodeBase64(tenantB.ServerPubEd25519)
	defaultPubBytes, _ := wscrypto.DecodeBase64(defaultWS.ServerPubEd25519)
	verifiedMan, err := protocol.VerifyManifest(manEnv, ed25519.PublicKey(tenantBPubBytes))
	if err != nil {
		t.Fatalf("expected manifest signed with Tenant B key: %v", err)
	}
	if verifiedMan.WorkspaceID != tenantB.ID {
		t.Fatalf("expected manifest workspace_id=%s, got %s", tenantB.ID, verifiedMan.WorkspaceID)
	}
	if _, err := protocol.VerifyManifest(manEnv, ed25519.PublicKey(defaultPubBytes)); err == nil {
		t.Fatalf("expected Tenant B manifest signature to fail with default workspace key")
	}

	// Upload OTA release on Tenant B and verify /api/v1/device/ota/latest is signed with Tenant B's key
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	_ = mw.WriteField("channel", "stable")
	_ = mw.WriteField("version", "2.12.0")
	_ = mw.WriteField("os_type", "linux")
	_ = mw.WriteField("arch", "amd64")
	fw, _ := mw.CreateFormFile("file", "player-2.12.bin")
	_, _ = fw.Write([]byte("ota-binary-payload-v212"))
	_ = mw.Close()
	otaUpReq := httptest.NewRequest(http.MethodPost, "/api/v1/ota/releases", &mp)
	otaUpReq.Header.Set("Authorization", "Bearer "+tenantBToken)
	otaUpReq.Header.Set("Content-Type", mw.FormDataContentType())
	otaUpRec := httptest.NewRecorder()
	h.ServeHTTP(otaUpRec, otaUpReq)
	if otaUpRec.Code != http.StatusCreated {
		t.Fatalf("upload tenant B OTA release failed: %d %s", otaUpRec.Code, otaUpRec.Body.String())
	}

	otaLatestRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/ota/latest", pairResp.DeviceID, devPriv, nil)
	if otaLatestRec.Code != http.StatusOK {
		t.Fatalf("device ota latest failed: %d %s", otaLatestRec.Code, otaLatestRec.Body.String())
	}
	var otaEnv protocol.SignedOTAEnvelope
	_ = json.Unmarshal(otaLatestRec.Body.Bytes(), &otaEnv)
	otaMan, err := protocol.VerifyOTAManifest(otaEnv, ed25519.PublicKey(tenantBPubBytes))
	if err != nil || otaMan.Version != "2.12.0" {
		t.Fatalf("expected OTA manifest signed with Tenant B key v2.12.0, err=%v man=%+v", err, otaMan)
	}
}

func TestV212QuotaMaxUsersAndBillingSuspended(t *testing.T) {
	h, _, _ := newTestServer(t)
	defaultToken := setupAdminToken(t, h)

	createRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", defaultToken, map[string]any{
		"name":   "Quota Tenant",
		"locale": "it",
	})
	var tenant db.Workspace
	_ = json.Unmarshal(createRec.Body.Bytes(), &tenant)
	swRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants/"+tenant.ID+"/switch", defaultToken, nil)
	var swRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(swRec.Body.Bytes(), &swRes)
	tenantToken := swRes.Token

	// Set max_users = 1, billing_status = active
	qRec := doJSON(t, h, http.MethodPut, "/api/v1/enterprise/tenants/"+tenant.ID+"/quota", defaultToken, map[string]any{
		"plan_tier":      "starter",
		"max_devices":    5,
		"max_storage_mb": 100,
		"max_users":      1,
		"billing_email":  "billing@quota.it",
		"billing_status": "active",
	})
	if qRec.Code != http.StatusOK {
		t.Fatalf("update quota failed: %d %s", qRec.Code, qRec.Body.String())
	}

	u1 := doJSON(t, h, http.MethodPost, "/api/v1/users", tenantToken, map[string]any{
		"email":    "op1@quota.it",
		"name":     "Op 1",
		"password": "password123",
		"role":     "editor",
	})
	if u1.Code != http.StatusCreated {
		t.Fatalf("expected first user created, got %d %s", u1.Code, u1.Body.String())
	}

	u2 := doJSON(t, h, http.MethodPost, "/api/v1/users", tenantToken, map[string]any{
		"email":    "op2@quota.it",
		"name":     "Op 2",
		"password": "password123",
		"role":     "editor",
	})
	if u2.Code != http.StatusPaymentRequired || !strings.Contains(u2.Body.String(), "QUOTA_EXCEEDED") {
		t.Fatalf("expected 402 QUOTA_EXCEEDED for 2nd user, got %d %s", u2.Code, u2.Body.String())
	}

	// Suspend billing_status -> blocks user creation AND media uploads with 402 BILLING_SUSPENDED
	suspRec := doJSON(t, h, http.MethodPut, "/api/v1/enterprise/tenants/"+tenant.ID+"/quota", defaultToken, map[string]any{
		"plan_tier":      "starter",
		"max_devices":    5,
		"max_storage_mb": 100,
		"max_users":      10,
		"billing_email":  "billing@quota.it",
		"billing_status": "suspended",
	})
	if suspRec.Code != http.StatusOK {
		t.Fatalf("suspend quota failed: %d %s", suspRec.Code, suspRec.Body.String())
	}

	uSusp := doJSON(t, h, http.MethodPost, "/api/v1/users", tenantToken, map[string]any{
		"email":    "op3@quota.it",
		"name":     "Op 3",
		"password": "password123",
		"role":     "editor",
	})
	if uSusp.Code != http.StatusPaymentRequired || !strings.Contains(uSusp.Body.String(), "BILLING_SUSPENDED") {
		t.Fatalf("expected 402 BILLING_SUSPENDED for suspended user create, got %d %s", uSusp.Code, uSusp.Body.String())
	}

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "promo.png")
	_, _ = fw.Write([]byte("png-bytes"))
	_ = mw.Close()
	mReq := httptest.NewRequest(http.MethodPost, "/api/v1/media", &mp)
	mReq.Header.Set("Authorization", "Bearer "+tenantToken)
	mReq.Header.Set("Content-Type", mw.FormDataContentType())
	mRec := httptest.NewRecorder()
	h.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusPaymentRequired || !strings.Contains(mRec.Body.String(), "BILLING_SUSPENDED") {
		t.Fatalf("expected 402 BILLING_SUSPENDED for suspended media upload, got %d %s", mRec.Code, mRec.Body.String())
	}
}

func TestV212TamperWebhookDispatchAndPluginWidgetManifest(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Tamper webhook dispatch
	hookCh := make(chan string, 2)
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if ev, ok := payload["event"].(string); ok {
			hookCh <- ev
		} else {
			hookCh <- "received"
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	whRec := doJSON(t, h, http.MethodPost, "/api/v1/webhooks", token, map[string]any{
		"name":    "SecuritySOC",
		"url":     hookSrv.URL,
		"events":  []string{"tamper"},
		"enabled": true,
	})
	if whRec.Code != http.StatusCreated {
		t.Fatalf("create webhook failed: %d %s", whRec.Code, whRec.Body.String())
	}

	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15})
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	code := "TAMP-2120"
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code, devPubB64),
		Hostname:         "sec-display",
		OSType:           "linux",
	})
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairResp)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
		ConfirmationCode: code,
		Name:             "Sec Display",
	})

	tamperBody, _ := json.Marshal(protocol.TamperAlertPayload{
		AssetID:        "asset-1",
		ExpectedSHA256: "aaaa",
		ActualSHA256:   "bbbb",
		QuarantinedAt:  "/tmp/quarantine/asset-1",
	})
	tamperRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/tamper-alert", pairResp.DeviceID, devPriv, tamperBody)
	if tamperRec.Code != http.StatusAccepted {
		t.Fatalf("tamper alert failed: %d %s", tamperRec.Code, tamperRec.Body.String())
	}
	select {
	case got := <-hookCh:
		if got != "tamper" {
			t.Fatalf("expected tamper webhook event, got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for tamper webhook notification")
	}

	// 2. Client plugin widget asset bundling in signed manifest
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("plugin.json")
	_, _ = f1.Write([]byte(`{
		"id":"com.acme.ticker",
		"name":"Acme Ticker",
		"version":"1.0.0",
		"description":"Offline Widget",
		"author":"Acme",
		"license":"MIT",
		"min_core_version":"1.0.0",
		"categories":["widgets"],
		"permissions":["events.emit"],
		"layers":{
			"client_widget":{"entrypoint":"widget/index.html","offline_bundle":true,"sdk_version":"2.6.0"}
		}
	}`))
	f2, _ := zw.Create("widget/index.html")
	_, _ = f2.Write([]byte(`<html><head></head><body><h1>Ticker Widget</h1><script src="app.js"></script></body></html>`))
	f3, _ := zw.Create("widget/app.js")
	_, _ = f3.Write([]byte(`console.log('ticker');`))
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "acme-ticker.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &mp)
	upReq.Header.Set("Authorization", "Bearer "+token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload plugin zip failed: %d %s", upRec.Code, upRec.Body.String())
	}

	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name": "Plugin Playlist",
		"items": []map[string]any{
			{
				"id":          "it-plugin-1",
				"type":        "web",
				"url":         "/api/v1/device/plugins/com.acme.ticker/assets/widget/index.html",
				"duration_ms": 15000,
				"order":       0,
			},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name":   "Plugin Template",
		"width":  1920,
		"height": 1080,
		"zones": []map[string]any{
			{"id": "z1", "name": "Main", "x": 0, "y": 0, "w": 1, "h": 1, "z_index": 1, "playlist_id": pl.ID},
		},
	})
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	_ = doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+pairResp.DeviceID, token, map[string]any{
		"template_id": tpl.ID,
	})

	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pairResp.DeviceID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("manifest fetch failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	wsPubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, ed25519.PublicKey(wsPubBytes))
	if err != nil {
		t.Fatalf("verify manifest failed: %v", err)
	}

	foundIndex, foundJS := false, false
	for _, a := range man.Assets {
		if a.Filename == "widget/index.html" && strings.HasPrefix(a.DownloadPath, "/api/v1/device/blobs/") && a.SHA256Hash != "" {
			foundIndex = true
		}
		if a.Filename == "widget/app.js" && strings.HasPrefix(a.DownloadPath, "/api/v1/device/blobs/") && a.SHA256Hash != "" {
			foundJS = true
		}
	}
	if !foundIndex || !foundJS {
		t.Fatalf("expected verified plugin widget assets in manifest, got %+v", man.Assets)
	}
}
