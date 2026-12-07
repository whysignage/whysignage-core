package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestEvaluateTemplateCompatibilityAllSevenWarnings(t *testing.T) {
	tizenEnv := protocol.DeviceCapabilitiesEnvelope{
		Platform:      "tizen",
		RuntimeEngine: "chromium_69",
		Capabilities: protocol.DeviceCapabilitiesSpec{
			MaxConcurrentVideos:         1,
			VideoCodecs:                 []string{"h264", "hevc"},
			HLSSupported:                true,
			RTSPNative:                  false,
			HDMICEC:                     false,
			AutoBootSupported:           false,
			WatchdogOSLevel:             false,
			OfflineCachePersistent:      true,
			StorageQuotaMB:              512,
			PQCHybridV2:                 true,
			AudioLayerSupported:         true,
			AudioICYTimeshift:           false,
			AudioAutoplayRequiresGesture: true,
			TouchInteractive:            false,
			RemoteDPad:                  true,
		},
	}

	warnings := protocol.EvaluateTemplateCompatibility("dev-tizen", "Samsung Lobby", tizenEnv, protocol.TemplateCompatibilityInput{
		VideoZoneCount:   2,
		HasRTSP:          true,
		HasHDMIAutoPower: true,
		HasICYTimeshift:  true,
		HasAudioLayer:    true,
		TotalMediaBytes:  450 * 1024 * 1024, // > 80% of 512MB
		RequiresTouch:    true,
	})

	gotCodes := make(map[string]bool)
	for _, w := range warnings {
		gotCodes[w.Code] = true
	}

	expected := []string{
		"DECODER_LIMIT",
		"UNSUPPORTED_RTSP",
		"HDMI_CEC_UNAVAILABLE",
		"ICY_TIMESHIFT_DOWNGRADE",
		"AUDIO_AUTOPLAY_GESTURE",
		"STORAGE_QUOTA_EXCEEDED",
		"TOUCH_UNAVAILABLE",
	}
	for _, code := range expected {
		if !gotCodes[code] {
			t.Fatalf("expected warning code %s, got %+v", code, warnings)
		}
	}
}

func TestCompatibilityCheckEndpointAndCECGate(t *testing.T) {
	ctx := context.Background()
	h, repo, ws := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Insert a web_browser device with hdmi_cec=false and max_concurrent_videos=1
	caps := protocol.DefaultCapabilitiesForPlatform("tizen")
	capBytes, err := json.Marshal(caps.Capabilities)
	if err != nil {
		t.Fatalf("marshal caps: %v", err)
	}
	dev := &db.Device{
		ID:               "dev-smarttv-1",
		WorkspaceID:      ws.ID,
		Name:             "Lounge Tizen",
		Hostname:         "tizen-01",
		OSType:           "tizen",
		Resolution:       "1920x1080",
		AppVersion:       "2.30.0",
		PairingStatus:    "approved",
		PubEd25519:       "dGl6ZW4ta2V5LTAwMDAwMDAwMDAwMDAwMDAwMDAwMDA=",
		PubX25519:        "dGl6ZW4ta2V5LTAwMDAwMDAwMDAwMDAwMDAwMDAwMDA=",
		CodeCommitment:   "abc",
		SAS:              "1234-5678",
		Status:           "online",
		Platform:         "tizen",
		RuntimeEngine:    "chromium_69",
		CapabilitiesJSON: string(capBytes),
	}
	if err := repo.UpsertPendingDevice(ctx, dev); err != nil {
		t.Fatalf("upsert device: %v", err)
	}

	// 2. Create playlist with RTSP + two video items across two zones
	plVideo := &db.Playlist{
		WorkspaceID: ws.ID,
		Name:        "Videos + RTSP",
		Items: []protocol.PlaylistItemSpec{
			{ID: "i1", Type: "video", URL: "https://cdn/spot.mp4", DurationMs: 5000, Order: 1},
			{ID: "i2", Type: "rtsp", URL: "rtsp://10.0.0.10/cam1", DurationMs: 5000, Order: 2},
		},
	}
	if err := repo.SavePlaylist(ctx, plVideo); err != nil {
		t.Fatalf("create playlist: %v", err)
	}
	tpl := &db.Template{
		WorkspaceID: ws.ID,
		Name:        "Dual Video + Cam",
		Width:       1920,
		Height:      1080,
		Zones: []protocol.ZoneSpec{
			{ID: "z1", Name: "Left", X: 0, Y: 0, W: 0.5, H: 1, ZIndex: 1, PlaylistID: plVideo.ID},
			{ID: "z2", Name: "Right", X: 0.5, Y: 0, W: 0.5, H: 1, ZIndex: 2, PlaylistID: plVideo.ID, Interactive: true},
		},
	}
	if err := repo.SaveTemplate(ctx, tpl); err != nil {
		t.Fatalf("create template: %v", err)
	}

	// 3. Call POST /api/v1/devices/compatibility-check
	body, _ := json.Marshal(map[string]any{
		"template_id": tpl.ID,
		"device_ids":  []string{dev.ID},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/devices/compatibility-check", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("compatibility-check returned %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Compatible     bool                            `json:"compatible"`
		CheckedDevices int                             `json:"checked_devices"`
		Warnings       []protocol.CompatibilityWarning `json:"warnings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal compatibility response: %v", err)
	}
	if resp.Compatible || resp.CheckedDevices != 1 {
		t.Fatalf("expected compatible=false & checked_devices=1, got %+v", resp)
	}
	codes := map[string]bool{}
	for _, w := range resp.Warnings {
		codes[w.Code] = true
	}
	for _, want := range []string{"DECODER_LIMIT", "UNSUPPORTED_RTSP", "TOUCH_UNAVAILABLE"} {
		if !codes[want] {
			t.Fatalf("expected warning %s in response %+v", want, resp.Warnings)
		}
	}

	// 4. Verify display_off gracefully returns NOT_SUPPORTED when hdmi_cec=false
	cmdBody, _ := json.Marshal(map[string]string{"action": "display_off"})
	cmdReq := httptest.NewRequest(http.MethodPost, "/api/v1/devices/"+dev.ID+"/command", bytes.NewReader(cmdBody))
	cmdReq.Header.Set("Authorization", "Bearer "+token)
	cmdReq.Header.Set("Content-Type", "application/json")
	cmdRec := httptest.NewRecorder()
	h.ServeHTTP(cmdRec, cmdReq)
	if cmdRec.Code != http.StatusOK {
		t.Fatalf("display_off command returned %d: %s", cmdRec.Code, cmdRec.Body.String())
	}
	var cmdResp map[string]any
	if err := json.Unmarshal(cmdRec.Body.Bytes(), &cmdResp); err != nil {
		t.Fatalf("decode cmdResp: %v", err)
	}
	if cmdResp["status"] != "NOT_SUPPORTED" || cmdResp["dispatched_ws"] != false {
		t.Fatalf("expected NOT_SUPPORTED for hdmi_cec=false, got %+v", cmdResp)
	}
}
