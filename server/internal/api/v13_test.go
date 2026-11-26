package api_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func pairTestDevice(t *testing.T, h http.Handler, adminToken, serverID, name string) (string, ed25519.PrivateKey) {
	t.Helper()
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]int{"open_minutes": 15})
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	pubB64 := wscrypto.EncodeBase64(devPub)
	code := "V13A-BC99"
	pr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         serverID,
		DevicePubEd25519: pubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code, pubB64),
		Hostname:         name,
		OSType:           "linux",
	})
	var pResp protocol.PairResponse
	_ = json.Unmarshal(pr.Body.Bytes(), &pResp)
	ap := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pResp.DeviceID+"/approve", adminToken, protocol.ApproveDeviceRequest{
		ConfirmationCode: code,
		Name:             name,
	})
	if ap.Code != http.StatusOK {
		t.Fatalf("approve failed: %d %s", ap.Code, ap.Body.String())
	}
	return pResp.DeviceID, devPriv
}

func TestV13RBACPreviewPeriodicIntervalAndLiveStreamingWS(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "Reception Screen")

	// 1. Default screenshot_interval_sec == 300 in signed manifest + validation + update
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)
	if man.DeviceConfig == nil || man.DeviceConfig.ScreenshotIntervalSec != 300 {
		t.Fatalf("expected default screenshot_interval_sec=300, got %+v", man.DeviceConfig)
	}

	badCfg := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees":        0,
		"master_volume":           100,
		"bandwidth_kbps":          0,
		"screenshot_interval_sec": 5,
	})
	if badCfg.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on screenshot_interval_sec=5, got %d", badCfg.Code)
	}

	okCfg := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees":        0,
		"master_volume":           80,
		"bandwidth_kbps":          0,
		"screenshot_interval_sec": 60,
	})
	if okCfg.Code != http.StatusOK {
		t.Fatalf("expected 200 on screenshot_interval_sec=60, got %d %s", okCfg.Code, okCfg.Body.String())
	}

	manRec2 := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	_ = json.Unmarshal(manRec2.Body.Bytes(), &env)
	rawMan, _ = base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	_ = json.Unmarshal(rawMan, &man)
	if man.DeviceConfig == nil || man.DeviceConfig.ScreenshotIntervalSec != 60 {
		t.Fatalf("expected updated screenshot_interval_sec=60, got %+v", man.DeviceConfig)
	}

	// 2. Role creation & RBAC access checks for preview and live streaming
	for _, u := range []map[string]string{
		{"email": "editor@v13.com", "name": "Ed", "password": "password123", "role": "editor"},
		{"email": "viewer@v13.com", "name": "Vw", "password": "password123", "role": "viewer"},
		{"email": "approver@v13.com", "name": "Ap", "password": "password123", "role": "approver"},
		{"email": "tech@v13.com", "name": "Tc", "password": "password123", "role": "tech_operator"},
	} {
		r := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, u)
		if r.Code != http.StatusCreated {
			t.Fatalf("create user %s failed: %d", u["email"], r.Code)
		}
	}
	editorToken := loginUserToken(t, h, "editor@v13.com", "password123")
	viewerToken := loginUserToken(t, h, "viewer@v13.com", "password123")
	approverToken := loginUserToken(t, h, "approver@v13.com", "password123")
	techToken := loginUserToken(t, h, "tech@v13.com", "password123")

	for name, tok := range map[string]string{"editor": editorToken, "viewer": viewerToken} {
		if r := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+devID+"/screenshot", tok, nil); r.Code != http.StatusForbidden {
			t.Fatalf("%s expected 403 on screenshot GET, got %d", name, r.Code)
		}
		if r := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/screenshot-request", tok, nil); r.Code != http.StatusForbidden {
			t.Fatalf("%s expected 403 on screenshot-request POST, got %d", name, r.Code)
		}
		if r := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/live-stream/start", tok, nil); r.Code != http.StatusForbidden {
			t.Fatalf("%s expected 403 on live-stream start, got %d", name, r.Code)
		}
	}

	if r := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+devID+"/screenshot", approverToken, nil); r.Code != http.StatusOK {
		t.Fatalf("approver expected 200 on screenshot GET, got %d", r.Code)
	}
	if r := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/live-stream/start", approverToken, nil); r.Code != http.StatusForbidden {
		t.Fatalf("approver expected 403 on live-stream start, got %d", r.Code)
	}
	if r := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/live-stream/start", techToken, nil); r.Code != http.StatusAccepted {
		t.Fatalf("tech_operator expected 202 on live-stream start, got %d", r.Code)
	}
	_ = doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/live-stream/stop", techToken, nil)

	// Grant devices.preview + devices.stream to editor dynamically via PUT /api/v1/roles/{id}
	rolesRec := doJSON(t, h, http.MethodGet, "/api/v1/roles", adminToken, nil)
	var roles []db.Role
	_ = json.Unmarshal(rolesRec.Body.Bytes(), &roles)
	var editorRole db.Role
	for _, role := range roles {
		if role.Slug == "editor" {
			editorRole = role
			break
		}
	}
	updRole := doJSON(t, h, http.MethodPut, "/api/v1/roles/"+editorRole.ID, adminToken, map[string]any{
		"name":        editorRole.Name,
		"permissions": append(editorRole.Permissions, "devices.preview", "devices.stream"),
	})
	if updRole.Code != http.StatusOK {
		t.Fatalf("role update failed: %d", updRole.Code)
	}
	if r := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+devID+"/screenshot", editorToken, nil); r.Code != http.StatusOK {
		t.Fatalf("editor after role grant expected 200 on screenshot, got %d", r.Code)
	}

	// 3. End-to-end WebSocket Live Screen Streaming with RBAC broadcast filtering
	srv := httptest.NewServer(h)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	ts := time.Now().Unix()
	devSig := wscrypto.SignDeviceRequest(devPriv, http.MethodGet, "/api/v1/ws/device", ts, nil)
	devHdr := http.Header{
		"X-Device-ID":        {devID},
		"X-Device-Timestamp": {fmt.Sprintf("%d", ts)},
		"X-Device-Signature": {devSig},
	}
	devConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/v1/ws/device", devHdr)
	if err != nil {
		t.Fatalf("device ws dial failed: %v", err)
	}
	defer devConn.Close()

	adminConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/v1/ws/dashboard?token="+adminToken, nil)
	if err != nil {
		t.Fatalf("admin dashboard ws dial failed: %v", err)
	}
	defer adminConn.Close()

	viewerConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/v1/ws/dashboard?token="+viewerToken, nil)
	if err != nil {
		t.Fatalf("viewer dashboard ws dial failed: %v", err)
	}
	defer viewerConn.Close()

	startResp, err := http.Post(srv.URL+"/api/v1/devices/"+devID+"/live-stream/start", "application/json", strings.NewReader(`{"fps":3,"max_duration_sec":60,"quality":"medium"}`))
	_ = startResp
	startReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/devices/"+devID+"/live-stream/start", strings.NewReader(`{"fps":3,"max_duration_sec":60,"quality":"medium"}`))
	startReq.Header.Set("Authorization", "Bearer "+adminToken)
	startReq.Header.Set("Content-Type", "application/json")
	sr, err := http.DefaultClient.Do(startReq)
	if err != nil || sr.StatusCode != http.StatusAccepted {
		t.Fatalf("live start http failed: err=%v resp=%v", err, sr)
	}
	sr.Body.Close()

	var cmdMsg protocol.WSMessage
	_ = devConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := devConn.ReadJSON(&cmdMsg); err != nil || cmdMsg.Type != "live_stream_start" {
		t.Fatalf("expected live_stream_start on device ws, got type=%q err=%v", cmdMsg.Type, err)
	}

	// Device pushes a live frame via WS
	_ = devConn.WriteJSON(map[string]any{
		"type":          "live_frame",
		"timestamp_utc": time.Now().UTC().Format(time.RFC3339),
		"payload": map[string]any{
			"seq":       1,
			"mime_type": "image/png",
			"frame_b64": "iVBORw0KGgoAAAANSUhEUg==",
		},
	})

	// Admin WS must receive live_frame (drain any earlier device_online events)
	gotAdminFrame := false
	_ = adminConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for i := 0; i < 6; i++ {
		var ev protocol.WSMessage
		if err := adminConn.ReadJSON(&ev); err != nil {
			break
		}
		if ev.Type == "live_frame" {
			gotAdminFrame = true
			break
		}
	}
	if !gotAdminFrame {
		t.Fatal("expected authorized admin WS to receive live_frame")
	}

	// Viewer WS must NOT receive live_frame (only check brief read deadline)
	_ = viewerConn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	for i := 0; i < 6; i++ {
		var ev protocol.WSMessage
		if err := viewerConn.ReadJSON(&ev); err != nil {
			break
		}
		if ev.Type == "live_frame" {
			t.Fatal("viewer without devices.stream received live_frame!")
		}
	}

	stopReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/devices/"+devID+"/live-stream/stop", nil)
	stopReq.Header.Set("Authorization", "Bearer "+adminToken)
	stopResp, err := http.DefaultClient.Do(stopReq)
	if err != nil || stopResp.StatusCode != http.StatusOK {
		t.Fatalf("live stop failed: %v", err)
	}
	stopResp.Body.Close()

	_ = devConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := devConn.ReadJSON(&cmdMsg); err != nil || cmdMsg.Type != "live_stream_stop" {
		t.Fatalf("expected live_stream_stop on device ws, got type=%q err=%v", cmdMsg.Type, err)
	}
}
