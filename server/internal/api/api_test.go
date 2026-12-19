package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func newTestServer(t *testing.T) (http.Handler, *db.Repository, *db.Workspace) {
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
	return srv.Handler(), repo, wsModel
}

func seedSecondaryWorkspaceAndToken(t *testing.T, h http.Handler, repo *db.Repository, name, locale, email string) (*db.Workspace, string) {
	t.Helper()
	ctx := context.Background()
	ws, err := repo.CreateWorkspace(ctx, name, locale)
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	roleObj, _ := repo.GetRoleBySlug(ctx, ws.ID, "super_admin")
	roleID := "role-super-admin"
	if roleObj != nil {
		roleID = roleObj.ID
	}
	pwHash, err := wscrypto.HashPassword("TestPass123!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	u := &db.User{
		WorkspaceID:  ws.ID,
		Email:        email,
		Name:         "Secondary Admin",
		PasswordHash: pwHash,
		Role:         "super_admin",
		RoleID:       roleID,
		Locale:       locale,
	}
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    email,
		"password": "TestPass123!",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("secondary admin login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var out struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &out)
	return ws, out.Token
}

func doJSON(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func doDeviceSigned(t *testing.T, h http.Handler, method, path, deviceID string, priv ed25519.PrivateKey, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	ts := time.Now().Unix()
	sig := wscrypto.SignDeviceRequest(priv, method, path, ts, body)
	req.Header.Set("X-Device-ID", deviceID)
	req.Header.Set("X-Device-Timestamp", strconvFormat(ts))
	req.Header.Set("X-Device-Signature", sig)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func strconvFormat(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestEndToEndZeroTrustPairingPublishAndTamperAudit(t *testing.T) {
	h, repo, wsModel := newTestServer(t)

	// 1. Setup Super Admin
	setupRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/setup", "", map[string]string{
		"email":          "admin@whysignage.com",
		"name":           "Simone",
		"password":       "supersecret123",
		"workspace_name": "Retail Lab",
	})
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on setup, got %d: %s", setupRec.Code, setupRec.Body.String())
	}
	var authResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(setupRec.Body.Bytes(), &authResp)
	if authResp.Token == "" {
		t.Fatal("missing JWT token")
	}

	// 2. Pairing Lock Mode CLOSED -> zero-information disclosure (returns 202 queued, creates NO device)
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	code := "K7X9-M2P4"
	commitment := wscrypto.ComputeCodeCommitment(code, devPubB64)

	closedPair := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   commitment,
		Hostname:         "kiosk-lobby-1",
		OSType:           "linux",
		Resolution:       "1920x1080",
	})
	if closedPair.Code != http.StatusAccepted {
		t.Fatalf("expected 202 uniform response, got %d", closedPair.Code)
	}
	devs, _ := repo.ListDevices(context.Background(), wsModel.ID)
	if len(devs) != 0 {
		t.Fatalf("expected 0 devices when pairing lock is closed, got %d", len(devs))
	}

	// 3. Open pairing window for 15 minutes
	winRec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", authResp.Token, map[string]int{
		"open_minutes": 15,
	})
	if winRec.Code != http.StatusOK {
		t.Fatalf("expected 200 opening pairing window, got %d", winRec.Code)
	}

	openPair := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   commitment,
		Hostname:         "kiosk-lobby-1",
		OSType:           "linux",
		Resolution:       "1920x1080",
	})
	if openPair.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on open pair, got %d", openPair.Code)
	}
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(openPair.Body.Bytes(), &pairResp)

	// Wrong confirmation code must be rejected with 403
	badApprove := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", authResp.Token, protocol.ApproveDeviceRequest{
		ConfirmationCode: "WRONG-CODE",
		Name:             "Lobby Screen",
	})
	if badApprove.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong confirmation code, got %d", badApprove.Code)
	}

	// Upload media asset & deduplicate
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "promo.mp4")
	_, _ = fw.Write([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp42"))
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/media", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("Authorization", "Bearer "+authResp.Token)
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on media upload, got %d: %s", upRec.Code, upRec.Body.String())
	}
	var media db.MediaAsset
	_ = json.Unmarshal(upRec.Body.Bytes(), &media)

	// Create playlist & multizone template
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", authResp.Token, map[string]any{
		"name":         "Synced Main",
		"sync_enabled": true,
		"items": []protocol.PlaylistItemSpec{{
			ID: "it-1", MediaID: media.ID, Type: "video", DurationMs: 10000, Order: 0,
		}},
	})
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", authResp.Token, map[string]any{
		"name": "Dual Zone", "width": 1920, "height": 1080,
		"zones": []protocol.ZoneSpec{{
			ID: "z1", Name: "Video", X: 0, Y: 0, W: 0.7, H: 1, ZIndex: 1,
			AudioEnabled: true, Volume: 75, PlaylistID: pl.ID,
		}},
	})
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	// Approve with real code and assign template
	goodApprove := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", authResp.Token, protocol.ApproveDeviceRequest{
		ConfirmationCode: code,
		Name:             "Lobby Screen",
		TemplateID:       tpl.ID,
	})
	if goodApprove.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid approve, got %d: %s", goodApprove.Code, goodApprove.Body.String())
	}

	// Device polls status and receives pinned server public key
	stRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/pair/status/"+pairResp.DeviceID, pairResp.DeviceID, devPriv, nil)
	if stRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on pair status, got %d: %s", stRec.Code, stRec.Body.String())
	}
	var stResp protocol.PairStatusResponse
	_ = json.Unmarshal(stRec.Body.Bytes(), &stResp)
	if stResp.Status != "approved" || stResp.ServerPublicKey != wsModel.ServerPubEd25519 {
		t.Fatalf("unexpected pair status: %+v", stResp)
	}

	// Device fetches signed manifest & verifies Ed25519 signature against pinned server key
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pairResp.DeviceID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on manifest fetch, got %d: %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	pinnedPubBytes, _ := wscrypto.DecodeBase64(stResp.ServerPublicKey)
	verifiedMan, err := protocol.VerifyManifest(env, ed25519.PublicKey(pinnedPubBytes))
	if err != nil {
		t.Fatalf("manifest verification failed: %v", err)
	}
	if len(verifiedMan.Assets) != 1 || verifiedMan.Assets[0].SHA256Hash != media.SHA256Hash {
		t.Fatalf("unexpected manifest assets: %+v", verifiedMan.Assets)
	}

	// Device downloads verified blob
	blobRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/blobs/"+media.SHA256Hash, pairResp.DeviceID, devPriv, nil)
	if blobRec.Code != http.StatusOK || blobRec.Header().Get("X-Content-SHA256") != media.SHA256Hash {
		t.Fatalf("expected 200 blob download, got %d", blobRec.Code)
	}

	// Device reports TAMPER_DETECTED -> audit log records critical alert
	tamperBody, _ := json.Marshal(protocol.TamperAlertPayload{
		DeviceID: pairResp.DeviceID, AssetID: media.ID,
		ExpectedSHA256: media.SHA256Hash, ActualSHA256: "deadbeef", QuarantinedAt: "/tmp/q",
	})
	tamperRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/tamper-alert", pairResp.DeviceID, devPriv, tamperBody)
	if tamperRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on tamper alert, got %d", tamperRec.Code)
	}

	// Revoke device -> manifest fetch immediately forbidden
	revRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/revoke", authResp.Token, nil)
	if revRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on revoke, got %d", revRec.Code)
	}
	manAfterRev := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pairResp.DeviceID, devPriv, nil)
	if manAfterRev.Code != http.StatusForbidden {
		t.Fatalf("expected 403 after device revocation, got %d", manAfterRev.Code)
	}
}

func TestEnrollmentTokenAutoApprove(t *testing.T) {
	h, _, wsModel := newTestServer(t)

	setupRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/setup", "", map[string]string{
		"email": "admin@whysignage.com", "password": "supersecret123",
	})
	var authResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(setupRec.Body.Bytes(), &authResp)

	etkRec := doJSON(t, h, http.MethodPost, "/api/v1/enrollment-tokens", authResp.Token, map[string]any{
		"max_uses": 5, "ttl_minutes": 30, "require_manual_approval": false,
	})
	if etkRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on enrollment token, got %d", etkRec.Code)
	}
	var etkResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(etkRec.Body.Bytes(), &etkResp)

	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID: wsModel.ServerID, DevicePubEd25519: wscrypto.EncodeBase64(devPub),
		DevicePubX25519: wscrypto.EncodeBase64(xPub.Bytes()), CodeCommitment: "abc",
		Hostname: "mall-screen-01", OSType: "android", EnrollmentToken: etkResp.Token,
	})
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairResp)

	stRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/pair/status/"+pairResp.DeviceID, pairResp.DeviceID, devPriv, nil)
	var stResp protocol.PairStatusResponse
	_ = json.Unmarshal(stRec.Body.Bytes(), &stResp)
	if stResp.Status != "approved" {
		t.Fatalf("expected auto-approved via enrollment token, got %q", stResp.Status)
	}
}
