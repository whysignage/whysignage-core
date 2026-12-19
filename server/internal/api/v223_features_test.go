package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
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

func TestV223AddendumTranscodeShellApplianceAuthWebAndDOOH(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	// Create editor user to confirm devices.shell RBAC separation
	createEd := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email":    "editor@whysignage.com",
		"name":     "Editor",
		"password": "editorpassword123",
		"role_id":  "role-editor",
	})
	if createEd.Code != http.StatusCreated {
		t.Fatalf("create editor failed: %d %s", createEd.Code, createEd.Body.String())
	}
	editorToken := loginUserToken(t, h, "editor@whysignage.com", "editorpassword123")

	// Seed two approved devices: HEVC 4K device and standard 1080p device
	pub1, priv1, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub1, _ := wscrypto.GenerateX25519KeyPair()
	devHEVC := &db.Device{
		WorkspaceID:   wsModel.ID,
		Name:          "Lobby 4K",
		Hostname:      "lobby-4k",
		OSType:        "macos",
		Resolution:    "3840x2160",
		AppVersion:    "2.23.0",
		PairingStatus: "approved",
		PubEd25519:    wscrypto.EncodeBase64(pub1),
		PubX25519:     wscrypto.EncodeBase64(xPub1.Bytes()),
		Status:        "online",
	}
	if err := repo.UpsertPendingDevice(ctx, devHEVC); err != nil {
		t.Fatalf("seed devHEVC: %v", err)
	}
	_ = repo.UpdateDeviceStatus(ctx, devHEVC.ID, "online", `{"supports_hevc":true,"app_version":"2.23.0"}`)

	pub2, priv2, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub2, _ := wscrypto.GenerateX25519KeyPair()
	dev1080 := &db.Device{
		WorkspaceID:   wsModel.ID,
		Name:          "Wall 1080p",
		Hostname:      "wall-hd",
		OSType:        "linux",
		Resolution:    "1920x1080",
		AppVersion:    "2.23.0",
		PairingStatus: "approved",
		PubEd25519:    wscrypto.EncodeBase64(pub2),
		PubX25519:     wscrypto.EncodeBase64(xPub2.Bytes()),
		Status:        "online",
	}
	if err := repo.UpsertPendingDevice(ctx, dev1080); err != nil {
		t.Fatalf("seed dev1080: %v", err)
	}

	// 1. Extended DisplayOutput with bezel_config
	outRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+dev1080.ID+"/outputs", adminToken, map[string]any{
		"output_port": "HDMI-1",
		"mode":        "extended_videowall",
		"bezel_config": map[string]any{
			"right_mm":               12.5,
			"total_canvas_width_px":  3840,
			"total_canvas_height_px": 1080,
		},
	})
	if outRec.Code != http.StatusOK {
		t.Fatalf("save extended display output failed: %d %s", outRec.Code, outRec.Body.String())
	}

	// 2. Transcoding enqueue + capability-aware manifest variant delivery
	up := uploadMultipartMedia(t, h, adminToken, "hero-spot.mp4", []byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp42"), nil)
	if up.Code != http.StatusCreated {
		t.Fatalf("upload video failed: %d %s", up.Code, up.Body.String())
	}
	var vid db.MediaAsset
	_ = json.Unmarshal(up.Body.Bytes(), &vid)

	tcTrig := doJSON(t, h, http.MethodPost, "/api/v1/media/"+vid.ID+"/transcode", adminToken, map[string]any{
		"target_profile": "4k_h265",
	})
	if tcTrig.Code != http.StatusAccepted && tcTrig.Code != http.StatusOK {
		t.Fatalf("trigger transcode failed: %d %s", tcTrig.Code, tcTrig.Body.String())
	}

	if err := repo.UpdateMediaVariants(ctx, vid.ID, []db.MediaVariant{
		{Profile: "1080p_h264", Codec: "h264", Resolution: "1920x1080", MimeType: "video/mp4", SHA256Hash: "sha_h264_1080", SizeBytes: 111},
		{Profile: "4k_h265", Codec: "hevc", Resolution: "3840x2160", MimeType: "video/mp4", SHA256Hash: "sha_h265_4k", SizeBytes: 222},
	}); err != nil {
		t.Fatalf("UpdateMediaVariants: %v", err)
	}

	pl := &db.Playlist{
		WorkspaceID: wsModel.ID,
		Name:        "Video PL",
		Items:       []protocol.PlaylistItemSpec{{ID: "i1", MediaID: vid.ID, Type: "video", DurationMs: 5000, Order: 0}},
	}
	_ = repo.SavePlaylist(ctx, pl)
	tpl := &db.Template{
		WorkspaceID: wsModel.ID,
		Name:        "Video TPL",
		Width:       1920,
		Height:      1080,
		Zones:       []protocol.ZoneSpec{{ID: "z1", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1, PlaylistID: pl.ID}},
	}
	_ = repo.SaveTemplate(ctx, tpl)
	_ = repo.UpdateDeviceAssignment(ctx, devHEVC.ID, devHEVC.Name, "", tpl.ID)
	_ = repo.UpdateDeviceAssignment(ctx, dev1080.ID, dev1080.Name, "", tpl.ID)

	readMan := func(devID string, priv ed25519.PrivateKey) protocol.Manifest {
		rec := doDeviceSignedURL(t, h, http.MethodGet, "/api/v1/device/manifest", devID, priv)
		if rec.Code != http.StatusOK {
			t.Fatalf("manifest %s failed: %d %s", devID, rec.Code, rec.Body.String())
		}
		var env protocol.SignedManifestEnvelope
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		raw, _ := wscrypto.DecodeBase64(env.ManifestBytesB64)
		var m protocol.Manifest
		_ = json.Unmarshal(raw, &m)
		return m
	}
	if m4k := readMan(devHEVC.ID, priv1); len(m4k.Assets) != 1 || m4k.Assets[0].SHA256Hash != "sha_h265_4k" {
		t.Fatalf("expected 4k HEVC variant for devHEVC, got %+v", m4k.Assets)
	}
	mHD := readMan(dev1080.ID, priv2)
	if len(mHD.Assets) != 1 || mHD.Assets[0].SHA256Hash != "sha_h264_1080" {
		t.Fatalf("expected 1080p H264 variant for dev1080, got %+v", mHD.Assets)
	}
	if len(mHD.DisplayOutputs) != 1 || mHD.DisplayOutputs[0].Mode != "extended_videowall" || mHD.DisplayOutputs[0].BezelConfig == nil || mHD.DisplayOutputs[0].BezelConfig.RightMM != 12.5 {
		t.Fatalf("expected extended_videowall BezelConfig on manifest DisplayOutputs, got %+v", mHD.DisplayOutputs)
	}

	// 3. Remote Shell RBAC + WS round-trip + Support Bundle ZIP
	edShell := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devHEVC.ID+"/shell", editorToken, map[string]string{"command": "whoami"})
	if edShell.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for editor calling remote shell, got %d", edShell.Code)
	}

	httpSrv := httptest.NewServer(h)
	defer httpSrv.Close()
	wsBase := "ws" + strings.TrimPrefix(httpSrv.URL, "http")
	ts := time.Now().Unix()
	devSig := wscrypto.SignDeviceRequest(priv1, http.MethodGet, "/api/v1/ws/device", ts, nil)
	devConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/v1/ws/device", http.Header{
		"X-Device-ID":        []string{devHEVC.ID},
		"X-Device-Timestamp": []string{strconvFormat(ts)},
		"X-Device-Signature": []string{devSig},
	})
	if err != nil {
		t.Fatalf("dial device ws: %v", err)
	}
	defer devConn.Close()

	go func() {
		for {
			var msg protocol.WSMessage
			if err := devConn.ReadJSON(&msg); err != nil {
				return
			}
			if msg.Type == "shell_exec" {
				var p struct {
					RequestID string `json:"request_id"`
					Command   string `json:"command"`
				}
				_ = json.Unmarshal(msg.Payload, &p)
				outPayload, _ := json.Marshal(map[string]any{
					"request_id":  p.RequestID,
					"exit_code":   0,
					"stdout":      "diag:" + p.Command,
					"stderr":      "",
					"duration_ms": 12,
				})
				_ = devConn.WriteJSON(protocol.WSMessage{
					Type:         "shell_output",
					TimestampUTC: time.Now().UTC().Format(time.RFC3339),
					Payload:      outPayload,
				})
			}
		}
	}()

	time.Sleep(50 * time.Millisecond)
	shRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devHEVC.ID+"/shell", adminToken, map[string]any{
		"command":     "uptime",
		"timeout_sec": 5,
	})
	if shRec.Code != http.StatusOK || !strings.Contains(shRec.Body.String(), "diag:uptime") {
		t.Fatalf("expected shell output diag:uptime, got %d %s", shRec.Code, shRec.Body.String())
	}

	bndRec := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+devHEVC.ID+"/support-bundle", adminToken, nil)
	if bndRec.Code != http.StatusOK {
		t.Fatalf("support bundle failed: %d", bndRec.Code)
	}
	if _, zErr := zip.NewReader(bytes.NewReader(bndRec.Body.Bytes()), int64(bndRec.Body.Len())); zErr != nil {
		t.Fatalf("invalid support bundle zip: %v", zErr)
	}

	// 4. Signed Appliance Init Bundle
	appRec := doJSON(t, h, http.MethodPost, "/api/v1/appliance/init-bundle", adminToken, map[string]any{
		"wifi_ssid":       "StoreNet",
		"timezone":        "Europe/Rome",
		"hostname_prefix": "kiosk-mi",
	})
	if appRec.Code != http.StatusOK {
		t.Fatalf("appliance init-bundle failed: %d %s", appRec.Code, appRec.Body.String())
	}
	var appOut struct {
		Filename string                              `json:"filename"`
		Envelope protocol.SignedApplianceInitEnvelope `json:"envelope"`
	}
	_ = json.Unmarshal(appRec.Body.Bytes(), &appOut)
	srvPub, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	verifiedApp, err := protocol.VerifyApplianceInit(appOut.Envelope, ed25519.PublicKey(srvPub))
	if err != nil || verifiedApp.WifiSSID != "StoreNet" || !verifiedApp.ReadOnlyRootFS {
		t.Fatalf("verify appliance init failed: %+v err=%v", verifiedApp, err)
	}
}

