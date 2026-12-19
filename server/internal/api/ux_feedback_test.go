package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"mime/multipart"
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

func TestCheckOtaMessageAndPlaylistUpdateManifestPush(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "Studio Display")

	// 1. POST /api/v1/devices/{id}/command with check_ota returns ota_available=false and explanatory message
	otaRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/command", adminToken, map[string]string{
		"action": "check_ota",
	})
	if otaRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for check_ota, got %d %s", otaRec.Code, otaRec.Body.String())
	}
	var otaResp map[string]any
	if err := json.Unmarshal(otaRec.Body.Bytes(), &otaResp); err != nil {
		t.Fatalf("unmarshal check_ota response: %v", err)
	}
	if avail, ok := otaResp["ota_available"].(bool); !ok || avail {
		t.Fatalf("expected ota_available=false, got %v", otaResp["ota_available"])
	}
	msg, _ := otaResp["message"].(string)
	if !strings.Contains(msg, "Nessun aggiornamento OTA") {
		t.Fatalf("expected explanatory message for empty OTA, got %q", msg)
	}

	// 2. Create playlist + template referencing it + publish to device
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", adminToken, map[string]any{
		"name":         "Initial Playlist",
		"sync_enabled": false,
		"items": []protocol.PlaylistItemSpec{
			{ID: "it-1", MediaID: "med-a", Type: "image", DurationMs: 5000, Order: 0},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name":   "Loop Template",
		"width":  1920,
		"height": 1080,
		"zones": []protocol.ZoneSpec{
			{ID: "main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1, PlaylistID: pl.ID},
		},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create template failed: %d %s", tplRec.Code, tplRec.Body.String())
	}
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	pubRec := doJSON(t, h, http.MethodPost, "/api/v1/publish", adminToken, map[string]any{
		"template_id": tpl.ID,
		"device_ids":  []string{devID},
	})
	if pubRec.Code != http.StatusOK {
		t.Fatalf("publish failed: %d %s", pubRec.Code, pubRec.Body.String())
	}

	// 3. Connect device WS and verify PUT /api/v1/playlists/{id} pushes manifest_update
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

	updRec := doJSON(t, h, http.MethodPut, "/api/v1/playlists/"+pl.ID, adminToken, map[string]any{
		"name":         "Updated Playlist",
		"sync_enabled": false,
		"items": []protocol.PlaylistItemSpec{
			{ID: "it-1", MediaID: "med-a", Type: "image", DurationMs: 8000, Order: 0},
			{ID: "it-2", MediaID: "med-b", Type: "image", DurationMs: 8000, Order: 1},
		},
	})
	if updRec.Code != http.StatusOK {
		t.Fatalf("update playlist failed: %d %s", updRec.Code, updRec.Body.String())
	}

	_ = devConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var wsEv struct {
		Type string `json:"type"`
	}
	if err := devConn.ReadJSON(&wsEv); err != nil {
		t.Fatalf("expected manifest_update over device WS after playlist PUT, got err: %v", err)
	}
	if wsEv.Type != "manifest_update" {
		t.Fatalf("expected manifest_update event, got %q", wsEv.Type)
	}

	// 4. Enabling sync_enabled + transition="slide" pushes manifest_update and updates signed manifest
	updSyncRec := doJSON(t, h, http.MethodPut, "/api/v1/playlists/"+pl.ID, adminToken, map[string]any{
		"name":         "Synced Slide Playlist",
		"sync_enabled": true,
		"items": []protocol.PlaylistItemSpec{
			{ID: "it-1", MediaID: "med-a", Type: "image", DurationMs: 5000, Order: 0, Transition: "slide"},
			{ID: "it-2", MediaID: "med-b", Type: "image", DurationMs: 5000, Order: 1, Transition: "none"},
		},
	})
	if updSyncRec.Code != http.StatusOK {
		t.Fatalf("update synced playlist failed: %d %s", updSyncRec.Code, updSyncRec.Body.String())
	}

	_ = devConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var wsEv2 struct {
		Type string `json:"type"`
	}
	if err := devConn.ReadJSON(&wsEv2); err != nil {
		t.Fatalf("expected second manifest_update over device WS, got err: %v", err)
	}
	if wsEv2.Type != "manifest_update" {
		t.Fatalf("expected manifest_update event, got %q", wsEv2.Type)
	}

	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("manifest fetch failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, err := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	if err != nil {
		t.Fatalf("decode manifest envelope: %v", err)
	}
	var man protocol.Manifest
	if err := json.Unmarshal(rawMan, &man); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if len(man.Playlists) != 1 {
		t.Fatalf("expected 1 playlist in manifest, got %d", len(man.Playlists))
	}
	gotPl := man.Playlists[0]
	if !gotPl.SyncEnabled || gotPl.EpochAnchorMs != 1767225600000 {
		t.Fatalf("expected sync_enabled=true and default epoch_anchor_ms, got sync=%v epoch=%d", gotPl.SyncEnabled, gotPl.EpochAnchorMs)
	}
	if len(gotPl.Items) != 2 || gotPl.Items[0].Transition != "slide" || gotPl.Items[1].Transition != "none" {
		t.Fatalf("expected item transitions slide/none in signed manifest, got %+v", gotPl.Items)
	}
}

func buildSyntheticMP4(durationUnits uint32, timescale uint32) []byte {
	// mvhd box (version 0: 108 bytes total = 8 header + 100 payload)
	mvhd := make([]byte, 108)
	binary.BigEndian.PutUint32(mvhd[0:4], uint32(len(mvhd)))
	copy(mvhd[4:8], "mvhd")
	binary.BigEndian.PutUint32(mvhd[8+12:8+16], timescale)
	binary.BigEndian.PutUint32(mvhd[8+16:8+20], durationUnits)

	// moov box wrapping mvhd
	moov := make([]byte, 8+len(mvhd))
	binary.BigEndian.PutUint32(moov[0:4], uint32(len(moov)))
	copy(moov[4:8], "moov")
	copy(moov[8:], mvhd)
	return moov
}

func TestMediaTagsChromaKeyProbeAndLayerManifest(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "Overlay Screen")

	// 1. Upload synthetic MP4 (24500ms) with initial tags
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "promo_greenscreen.mp4")
	_, _ = fw.Write(buildSyntheticMP4(24500, 1000))
	_ = mw.WriteField("tags", "promo,greenscreen")
	_ = mw.WriteField("has_audio", "true")
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/media", &mp)
	upReq.Header.Set("Authorization", "Bearer "+adminToken)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload mp4 failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var asset db.MediaAsset
	if err := json.Unmarshal(upRec.Body.Bytes(), &asset); err != nil {
		t.Fatalf("unmarshal uploaded asset: %v", err)
	}
	if asset.DurationMs != 24500 {
		t.Fatalf("expected auto-probed duration 24500ms, got %d", asset.DurationMs)
	}
	if len(asset.Tags) != 2 || !asset.HasAudio {
		t.Fatalf("expected 2 tags and has_audio=true, got tags=%v hasAudio=%v", asset.Tags, asset.HasAudio)
	}

	// 2. Wire playlist + layered PiP template and subscribe device WS
	audioOff := false
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", adminToken, map[string]any{
		"name":                         "Layered Sync Playlist",
		"sync_enabled":                 true,
		"default_transition":           "wipe",
		"default_transition_direction": "right",
		"items": []protocol.PlaylistItemSpec{
			{
				ID:                  "slot-1",
				MediaID:             asset.ID,
				Type:                "video",
				DurationMs:          asset.DurationMs,
				Order:               0,
				Transition:          "flip",
				TransitionDirection: "up",
				TransitionOverride:  true,
				AudioEnabled:        &audioOff,
			},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	opacity := 0.85
	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name":   "Overlay PiP Template",
		"width":  1920,
		"height": 1080,
		"zones": []protocol.ZoneSpec{
			{
				ID:         "overlay",
				Name:       "PiP Greenscreen",
				X:          0.6,
				Y:          0.6,
				W:          0.35,
				H:          0.35,
				ZIndex:     2,
				PlaylistID: pl.ID,
				Background: "transparent",
				Fit:        "contain",
				Opacity:    &opacity,
			},
		},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create template failed: %d %s", tplRec.Code, tplRec.Body.String())
	}
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	pubRec := doJSON(t, h, http.MethodPost, "/api/v1/publish", adminToken, map[string]any{
		"template_id": tpl.ID,
		"device_ids":  []string{devID},
	})
	if pubRec.Code != http.StatusOK {
		t.Fatalf("publish failed: %d %s", pubRec.Code, pubRec.Body.String())
	}

	srv := httptest.NewServer(h)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	ts := time.Now().Unix()
	devSig := wscrypto.SignDeviceRequest(devPriv, http.MethodGet, "/api/v1/ws/device", ts, nil)
	devConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/v1/ws/device", http.Header{
		"X-Device-ID":        {devID},
		"X-Device-Timestamp": {fmt.Sprintf("%d", ts)},
		"X-Device-Signature": {devSig},
	})
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer devConn.Close()

	// 3. PATCH /api/v1/media/{id} to enable chroma key & update tags -> pushes manifest_update
	patchRec := doJSON(t, h, http.MethodPatch, "/api/v1/media/"+asset.ID, adminToken, map[string]any{
		"tags": []string{"promo", "overlay", "estate"},
		"chroma_key": map[string]any{
			"enabled":   true,
			"color":     "#00B140",
			"tolerance": 0.32,
			"softness":  0.10,
		},
	})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch media failed: %d %s", patchRec.Code, patchRec.Body.String())
	}

	_ = devConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var wsEv struct {
		Type string `json:"type"`
	}
	if err := devConn.ReadJSON(&wsEv); err != nil || wsEv.Type != "manifest_update" {
		t.Fatalf("expected manifest_update after PATCH media, got type=%q err=%v", wsEv.Type, err)
	}

	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)

	if len(man.Assets) != 1 || man.Assets[0].ChromaKey == nil || !man.Assets[0].ChromaKey.Enabled || man.Assets[0].ChromaKey.Color != "#00B140" {
		t.Fatalf("expected chroma_key in signed manifest, got %+v", man.Assets)
	}
	if len(man.Assets[0].Tags) != 3 {
		t.Fatalf("expected 3 tags in manifest asset, got %+v", man.Assets[0].Tags)
	}
	gotPl := man.Playlists[0]
	if gotPl.DefaultTransition != "wipe" || gotPl.DefaultTransitionDirection != "right" {
		t.Fatalf("expected wipe/right playlist default, got %s/%s", gotPl.DefaultTransition, gotPl.DefaultTransitionDirection)
	}
	if !gotPl.Items[0].TransitionOverride || gotPl.Items[0].Transition != "flip" || gotPl.Items[0].AudioEnabled == nil || *gotPl.Items[0].AudioEnabled {
		t.Fatalf("expected flip override and audio_enabled=false, got %+v", gotPl.Items[0])
	}
	gotZ := man.Template.Zones[0]
	if gotZ.Fit != "contain" || gotZ.Opacity == nil || *gotZ.Opacity != 0.85 || gotZ.Background != "transparent" {
		t.Fatalf("expected zone overlay metadata in manifest, got %+v", gotZ)
	}
}

func TestMediaDeletePurgesCASPushesWSAndRecordsTombstoneUntilReupload(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "Cache Purge Screen")

	// Upload a media asset
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "ephemeral_logo.png")
	_, _ = fw.Write([]byte("\x89PNG\r\n\x1a\nEPHEMERAL-BYTES"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/media", &mp)
	upReq.Header.Set("Authorization", "Bearer "+adminToken)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var asset db.MediaAsset
	_ = json.Unmarshal(upRec.Body.Bytes(), &asset)

	// Subscribe device WS
	srv := httptest.NewServer(h)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	ts := time.Now().Unix()
	devSig := wscrypto.SignDeviceRequest(devPriv, http.MethodGet, "/api/v1/ws/device", ts, nil)
	devConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/v1/ws/device", http.Header{
		"X-Device-ID":        {devID},
		"X-Device-Timestamp": {fmt.Sprintf("%d", ts)},
		"X-Device-Signature": {devSig},
	})
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer devConn.Close()

	// Delete media -> deletes CAS blob, pushes cache_purge WS, records tombstone for offline players
	delRec := doJSON(t, h, http.MethodDelete, "/api/v1/media/"+asset.ID, adminToken, nil)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete media failed: %d %s", delRec.Code, delRec.Body.String())
	}

	blobRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/blobs/"+asset.SHA256Hash, devID, devPriv, nil)
	if blobRec.Code != http.StatusNotFound {
		t.Fatalf("expected server CAS blob %s to be deleted (404), got %d", asset.SHA256Hash, blobRec.Code)
	}

	_ = devConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var wsEv struct {
		Type    string `json:"type"`
		Payload struct {
			SHA256Hashes []string `json:"sha256_hashes"`
			MediaID      string   `json:"media_id"`
		} `json:"payload"`
	}
	if err := devConn.ReadJSON(&wsEv); err != nil {
		t.Fatalf("expected cache_purge WS message, got err: %v", err)
	}
	if wsEv.Type != "cache_purge" || len(wsEv.Payload.SHA256Hashes) != 1 || wsEv.Payload.SHA256Hashes[0] != asset.SHA256Hash {
		t.Fatalf("unexpected cache_purge payload: %+v", wsEv)
	}

	// Offline players fetching manifest see deleted hash in purged_asset_hashes
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)
	if len(man.PurgedAssetHashes) != 1 || man.PurgedAssetHashes[0] != asset.SHA256Hash {
		t.Fatalf("expected purged_asset_hashes=[%s], got %+v", asset.SHA256Hash, man.PurgedAssetHashes)
	}

	// Re-uploading the exact same content clears the tombstone
	var mp2 bytes.Buffer
	mw2 := multipart.NewWriter(&mp2)
	fw2, _ := mw2.CreateFormFile("file", "ephemeral_logo.png")
	_, _ = fw2.Write([]byte("\x89PNG\r\n\x1a\nEPHEMERAL-BYTES"))
	_ = mw2.Close()
	upReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/media", &mp2)
	upReq2.Header.Set("Authorization", "Bearer "+adminToken)
	upReq2.Header.Set("Content-Type", mw2.FormDataContentType())
	upRec2 := httptest.NewRecorder()
	h.ServeHTTP(upRec2, upReq2)
	if upRec2.Code != http.StatusCreated {
		t.Fatalf("reupload failed: %d %s", upRec2.Code, upRec2.Body.String())
	}

	manRec2 := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env2 protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec2.Body.Bytes(), &env2)
	rawMan2, _ := base64.StdEncoding.DecodeString(env2.ManifestBytesB64)
	var man2 protocol.Manifest
	_ = json.Unmarshal(rawMan2, &man2)
	if len(man2.PurgedAssetHashes) != 0 {
		t.Fatalf("expected cleared tombstone after reupload, got %+v", man2.PurgedAssetHashes)
	}
}

func TestRemoteWindowKioskConfigManifestAndPush(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "Kiosk Player")

	// Connect device WS to verify PATCH /config pushes manifest_update immediately
	srv := httptest.NewServer(h)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	ts := time.Now().Unix()
	devSig := wscrypto.SignDeviceRequest(devPriv, http.MethodGet, "/api/v1/ws/device", ts, nil)
	devConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/v1/ws/device", http.Header{
		"X-Device-ID":        {devID},
		"X-Device-Timestamp": {fmt.Sprintf("%d", ts)},
		"X-Device-Signature": {devSig},
	})
	if err != nil {
		t.Fatalf("device ws dial failed: %v", err)
	}
	defer devConn.Close()

	// 1. Default flags are all false
	getRec := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+devID+"/config", adminToken, nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get config failed: %d %s", getRec.Code, getRec.Body.String())
	}
	var defCfg db.DeviceConfig
	if err := json.Unmarshal(getRec.Body.Bytes(), &defCfg); err != nil {
		t.Fatalf("unmarshal default config: %v", err)
	}
	if defCfg.Fullscreen || defCfg.AlwaysOnTop || defCfg.KioskMode {
		t.Fatalf("expected default window flags false, got %+v", defCfg)
	}

	// 2. Enabling kiosk_mode enforces fullscreen + always_on_top and pushes manifest_update
	patchRec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees": 0,
		"master_volume":    100,
		"bandwidth_kbps":   0,
		"kiosk_mode":       true,
	})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch kiosk config failed: %d %s", patchRec.Code, patchRec.Body.String())
	}
	var kioskCfg db.DeviceConfig
	_ = json.Unmarshal(patchRec.Body.Bytes(), &kioskCfg)
	if !kioskCfg.KioskMode || !kioskCfg.Fullscreen || !kioskCfg.AlwaysOnTop {
		t.Fatalf("expected kiosk_mode to enforce fullscreen & always_on_top, got %+v", kioskCfg)
	}

	_ = devConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var wsEv struct {
		Type string `json:"type"`
	}
	if err := devConn.ReadJSON(&wsEv); err != nil || wsEv.Type != "manifest_update" {
		t.Fatalf("expected manifest_update over WS after config PATCH, got %+v err=%v", wsEv, err)
	}

	// Signed manifest reflects kiosk_mode, fullscreen, always_on_top
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("get manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)
	if man.DeviceConfig == nil || !man.DeviceConfig.KioskMode || !man.DeviceConfig.Fullscreen || !man.DeviceConfig.AlwaysOnTop {
		t.Fatalf("expected kiosk flags in signed manifest, got %+v", man.DeviceConfig)
	}

	// 3. Disabling kiosk_mode & always_on_top while keeping fullscreen=true persists accurately
	patch2Rec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees": 0,
		"master_volume":    90,
		"bandwidth_kbps":   0,
		"fullscreen":       true,
		"always_on_top":    false,
		"kiosk_mode":       false,
	})
	if patch2Rec.Code != http.StatusOK {
		t.Fatalf("patch2 config failed: %d %s", patch2Rec.Code, patch2Rec.Body.String())
	}
	var fsOnlyCfg db.DeviceConfig
	_ = json.Unmarshal(patch2Rec.Body.Bytes(), &fsOnlyCfg)
	if !fsOnlyCfg.Fullscreen || fsOnlyCfg.AlwaysOnTop || fsOnlyCfg.KioskMode {
		t.Fatalf("expected fullscreen-only flags, got %+v", fsOnlyCfg)
	}

	// 4. Legacy partial PATCH omitting window flags preserves existing fullscreen=true
	patch3Rec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees": 180,
		"master_volume":    75,
		"bandwidth_kbps":   0,
	})
	if patch3Rec.Code != http.StatusOK {
		t.Fatalf("patch3 config failed: %d %s", patch3Rec.Code, patch3Rec.Body.String())
	}
	var preservedCfg db.DeviceConfig
	_ = json.Unmarshal(patch3Rec.Body.Bytes(), &preservedCfg)
	if !preservedCfg.Fullscreen || preservedCfg.AlwaysOnTop || preservedCfg.KioskMode || preservedCfg.RotationDegrees != 180 {
		t.Fatalf("expected omitted window flags to preserve fullscreen=true, got %+v", preservedCfg)
	}
}

func TestDeviceAutoGeolocationPrecisionAndOnDemandOnly(t *testing.T) {
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "Geo Screen")
	encodeBody := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		return b
	}

	// Connect device WS so we can assert on-demand locate_device push
	srv := httptest.NewServer(h)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	ts := time.Now().Unix()
	devSig := wscrypto.SignDeviceRequest(devPriv, http.MethodGet, "/api/v1/ws/device", ts, nil)
	devConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/v1/ws/device", http.Header{
		"X-Device-ID":        {devID},
		"X-Device-Timestamp": {fmt.Sprintf("%d", ts)},
		"X-Device-Signature": {devSig},
	})
	if err != nil {
		t.Fatalf("device ws dial failed: %v", err)
	}
	defer devConn.Close()

	// 1. New device manifest has has_location=false
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)
	if man.HasLocation {
		t.Fatalf("expected new device manifest has_location=false")
	}

	// 2. Initial imprecise fix (>150m) is rejected cleanly without saving
	impRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/location", devID, devPriv, encodeBody(map[string]any{
		"status":          "ok",
		"lat":             45.4642,
		"lng":             9.1900,
		"accuracy_meters": 800.0,
		"source":          "macos_corelocation",
		"force":           false,
	}))
	if impRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on imprecise location, got %d %s", impRec.Code, impRec.Body.String())
	}
	var impResp map[string]any
	_ = json.Unmarshal(impRec.Body.Bytes(), &impResp)
	if impResp["updated"] != false || impResp["reason"] != "imprecise" {
		t.Fatalf("expected updated=false reason=imprecise, got %+v", impResp)
	}

	// 3. Initial precise fix (<=150m) is saved automatically & flips manifest has_location=true
	okRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/location", devID, devPriv, encodeBody(map[string]any{
		"status":          "ok",
		"lat":             45.4642,
		"lng":             9.1900,
		"accuracy_meters": 28.0,
		"source":          "macos_corelocation",
		"force":           false,
	}))
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on initial precise location, got %d %s", okRec.Code, okRec.Body.String())
	}
	var okResp map[string]any
	_ = json.Unmarshal(okRec.Body.Bytes(), &okResp)
	if okResp["updated"] != true || okResp["reason"] != "initial_precise_fix" {
		t.Fatalf("expected initial_precise_fix update, got %+v", okResp)
	}

	manRec2 := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env2 protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec2.Body.Bytes(), &env2)
	rawMan2, _ := base64.StdEncoding.DecodeString(env2.ManifestBytesB64)
	var man2 protocol.Manifest
	_ = json.Unmarshal(rawMan2, &man2)
	if !man2.HasLocation {
		t.Fatalf("expected manifest has_location=true after initial precise fix")
	}

	// 4. Subsequent automatic report (force=false) or unsolicited force=true must NOT overwrite coords
	dupRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/location", devID, devPriv, encodeBody(map[string]any{
		"status":          "ok",
		"lat":             41.9028,
		"lng":             12.4964,
		"accuracy_meters": 12.0,
		"force":           false,
	}))
	var dupResp map[string]any
	_ = json.Unmarshal(dupRec.Body.Bytes(), &dupResp)
	if dupResp["updated"] != false || dupResp["reason"] != "already_located" {
		t.Fatalf("expected already_located skip, got %+v", dupResp)
	}

	unsolRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/location", devID, devPriv, encodeBody(map[string]any{
		"status":          "ok",
		"lat":             41.9028,
		"lng":             12.4964,
		"accuracy_meters": 12.0,
		"force":           true,
	}))
	var unsolResp map[string]any
	_ = json.Unmarshal(unsolRec.Body.Bytes(), &unsolResp)
	if unsolResp["updated"] != false || unsolResp["reason"] != "server_request_required" {
		t.Fatalf("expected server_request_required, got %+v", unsolResp)
	}

	// 5. Server UI triggers locate_device -> WS pushes command -> imprecise on-demand keeps old coords, precise updates
	cmdRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/command", adminToken, map[string]string{
		"action": "locate_device",
	})
	if cmdRec.Code != http.StatusAccepted {
		t.Fatalf("locate_device command failed: %d %s", cmdRec.Code, cmdRec.Body.String())
	}
	_ = devConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var wsEv struct {
		Type    string            `json:"type"`
		Payload map[string]string `json:"payload"`
	}
	if err := devConn.ReadJSON(&wsEv); err != nil || wsEv.Type != "command" || wsEv.Payload["action"] != "locate_device" {
		t.Fatalf("expected locate_device command over WS, got %+v err=%v", wsEv, err)
	}

	onDemandImp := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/location", devID, devPriv, encodeBody(map[string]any{
		"status":          "ok",
		"lat":             41.9028,
		"lng":             12.4964,
		"accuracy_meters": 500.0,
		"force":           true,
	}))
	var onDemandImpResp map[string]any
	_ = json.Unmarshal(onDemandImp.Body.Bytes(), &onDemandImpResp)
	if onDemandImpResp["updated"] != false || onDemandImpResp["reason"] != "imprecise" {
		t.Fatalf("expected imprecise on-demand rejection, got %+v", onDemandImpResp)
	}

	// Request again and reply with precise coordinates
	_ = doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/command", adminToken, map[string]string{
		"action": "locate_device",
	})
	onDemandOk := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/location", devID, devPriv, encodeBody(map[string]any{
		"status":          "ok",
		"lat":             41.9028,
		"lng":             12.4964,
		"accuracy_meters": 18.0,
		"source":          "macos_corelocation",
		"force":           true,
	}))
	var onDemandOkResp map[string]any
	_ = json.Unmarshal(onDemandOk.Body.Bytes(), &onDemandOkResp)
	if onDemandOkResp["updated"] != true || onDemandOkResp["reason"] != "on_demand_precise_fix" {
		t.Fatalf("expected on_demand_precise_fix update, got %+v", onDemandOkResp)
	}

	savedDev, err := repo.GetDevice(t.Context(), devID)
	if err != nil || savedDev.Lat == nil || *savedDev.Lat != 41.9028 || savedDev.Lng == nil || *savedDev.Lng != 12.4964 {
		t.Fatalf("expected updated DB coordinates (41.9028, 12.4964), got %+v err=%v", savedDev, err)
	}
}

func TestDeviceResolutionTelemetryAndDisplayFitConfig(t *testing.T) {
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "4K Display")

	encodeBody := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		return b
	}

	// 1. Telemetry reports actual screen_resolution -> DB devices.resolution is updated automatically
	telRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/telemetry", devID, devPriv, encodeBody(map[string]any{
		"cpu_percent":       12.5,
		"memory_free_mb":    2048,
		"disk_free_mb":      10240,
		"screen_resolution": "3456x2234",
		"app_version":       "1.6.0",
	}))
	if telRec.Code != http.StatusAccepted {
		t.Fatalf("telemetry failed: %d %s", telRec.Code, telRec.Body.String())
	}
	dev, err := repo.GetDevice(t.Context(), devID)
	if err != nil || dev.Resolution != "3456x2234" {
		t.Fatalf("expected updated device resolution 3456x2234, got %+v err=%v", dev, err)
	}

	// Invalid resolution string does not overwrite real resolution
	_ = doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/telemetry", devID, devPriv, encodeBody(map[string]any{
		"screen_resolution": "invalid-res",
	}))
	devAfter, _ := repo.GetDevice(t.Context(), devID)
	if devAfter.Resolution != "3456x2234" {
		t.Fatalf("expected invalid screen_resolution to be ignored, got %q", devAfter.Resolution)
	}

	// 2. Reject invalid display_fit / letterbox_color
	badFit := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees": 0,
		"master_volume":    100,
		"bandwidth_kbps":   0,
		"display_fit":      "diagonal",
	})
	if badFit.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid display_fit, got %d", badFit.Code)
	}

	badColor := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees": 0,
		"master_volume":    100,
		"bandwidth_kbps":   0,
		"letterbox_color":  "not-a-color",
	})
	if badColor.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid letterbox_color, got %d", badColor.Code)
	}

	// 3. Persist force_template_resolution, display_fit, letterbox_color & expose in signed manifest
	patchRec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees":          0,
		"master_volume":             100,
		"bandwidth_kbps":            0,
		"force_template_resolution": true,
		"display_fit":               "contain",
		"letterbox_color":           "transparent",
	})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch display fit config failed: %d %s", patchRec.Code, patchRec.Body.String())
	}

	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)
	if man.DeviceConfig == nil ||
		!man.DeviceConfig.ForceTemplateResolution ||
		man.DeviceConfig.DisplayFit != "contain" ||
		man.DeviceConfig.LetterboxColor != "transparent" {
		t.Fatalf("expected resolution/fit config in signed manifest, got %+v", man.DeviceConfig)
	}
}

func TestHierarchicalRemoteKioskUnlockPasswordAndSecurity(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "Kiosk Password Display")

	// 0. Crypto helper unit sanity
	directHash, err := wscrypto.HashKioskPassword("segreto123")
	if err != nil {
		t.Fatalf("HashKioskPassword failed: %v", err)
	}
	if !wscrypto.VerifyKioskPassword("segreto123", directHash) {
		t.Fatal("expected VerifyKioskPassword to match")
	}
	if wscrypto.VerifyKioskPassword("sbagliata", directHash) {
		t.Fatal("expected VerifyKioskPassword to reject wrong password")
	}

	// 1. Assign a template first so we can verify PATCH device group_id does not wipe template_id
	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name":   "Kiosk Tpl",
		"width":  1920,
		"height": 1080,
		"zones":  []any{},
	})
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)
	_ = doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID, adminToken, map[string]any{
		"template_id": tpl.ID,
	})

	fetchManifestHash := func() string {
		manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
		if manRec.Code != http.StatusOK {
			t.Fatalf("manifest fetch failed: %d %s", manRec.Code, manRec.Body.String())
		}
		var env protocol.SignedManifestEnvelope
		_ = json.Unmarshal(manRec.Body.Bytes(), &env)
		rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
		var man protocol.Manifest
		_ = json.Unmarshal(rawMan, &man)
		if man.DeviceConfig == nil {
			t.Fatal("expected non-nil device_config in manifest")
		}
		return man.DeviceConfig.KioskUnlockPasswordHash
	}

	// Initially no password hash
	if got := fetchManifestHash(); got != "" {
		t.Fatalf("expected empty kiosk password hash initially, got %q", got)
	}

	// 2. Reject short password (< 4 chars)
	shortWs := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", adminToken, map[string]any{
		"kiosk_unlock_password": "123",
	})
	if shortWs.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short workspace kiosk password, got %d", shortWs.Code)
	}

	// 3. Workspace-wide ("all") password propagates to device manifest without leaking plaintext/hash on admin JSON
	wsRec := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", adminToken, map[string]any{
		"kiosk_unlock_password": "all-pass-1",
	})
	if wsRec.Code != http.StatusOK {
		t.Fatalf("workspace update failed: %d %s", wsRec.Code, wsRec.Body.String())
	}
	if strings.Contains(wsRec.Body.String(), "all-pass-1") || strings.Contains(wsRec.Body.String(), "sha256$") {
		t.Fatalf("admin workspace JSON must never expose plaintext or hash: %s", wsRec.Body.String())
	}
	var wsResp db.Workspace
	_ = json.Unmarshal(wsRec.Body.Bytes(), &wsResp)
	if !wsResp.KioskPasswordSet {
		t.Fatal("expected workspace kiosk_password_set=true")
	}
	wsHash := fetchManifestHash()
	if !wscrypto.VerifyKioskPassword("all-pass-1", wsHash) {
		t.Fatalf("expected manifest to carry workspace password hash, got %q", wsHash)
	}

	// 4. Create group, assign device to group (without wiping template_id), and verify group overrides workspace
	grpRec := doJSON(t, h, http.MethodPost, "/api/v1/groups", adminToken, map[string]any{
		"name":                  "Vetrine",
		"description":           "Piano terra",
		"kiosk_unlock_password": "group-pass-2",
	})
	if grpRec.Code != http.StatusCreated {
		t.Fatalf("create group failed: %d %s", grpRec.Code, grpRec.Body.String())
	}
	var grp db.DeviceGroup
	_ = json.Unmarshal(grpRec.Body.Bytes(), &grp)
	if !grp.KioskPasswordSet {
		t.Fatal("expected group kiosk_password_set=true")
	}

	patchDev := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID, adminToken, map[string]any{
		"group_id": grp.ID,
	})
	if patchDev.Code != http.StatusOK {
		t.Fatalf("patch device group failed: %d %s", patchDev.Code, patchDev.Body.String())
	}
	var patchedDev db.Device
	_ = json.Unmarshal(patchDev.Body.Bytes(), &patchedDev)
	if patchedDev.TemplateID != tpl.ID || patchedDev.GroupID != grp.ID {
		t.Fatalf("expected template_id=%q and group_id=%q preserved, got %+v", tpl.ID, grp.ID, patchedDev)
	}

	grpHash := fetchManifestHash()
	if !wscrypto.VerifyKioskPassword("group-pass-2", grpHash) || wscrypto.VerifyKioskPassword("all-pass-1", grpHash) {
		t.Fatalf("expected group password to override workspace password, got %q", grpHash)
	}

	// 5. Single display override takes precedence over group and workspace
	devCfgRec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees":      0,
		"master_volume":         100,
		"bandwidth_kbps":        0,
		"kiosk_mode":            true,
		"kiosk_unlock_password": "dev-pass-3",
	})
	if devCfgRec.Code != http.StatusOK {
		t.Fatalf("patch device config failed: %d %s", devCfgRec.Code, devCfgRec.Body.String())
	}
	if strings.Contains(devCfgRec.Body.String(), "dev-pass-3") || strings.Contains(devCfgRec.Body.String(), "sha256$") {
		t.Fatalf("admin device config JSON must never expose plaintext or hash: %s", devCfgRec.Body.String())
	}
	var devCfgResp db.DeviceConfig
	_ = json.Unmarshal(devCfgRec.Body.Bytes(), &devCfgResp)
	if !devCfgResp.KioskPasswordSet {
		t.Fatal("expected device config kiosk_password_set=true")
	}
	devHash := fetchManifestHash()
	if !wscrypto.VerifyKioskPassword("dev-pass-3", devHash) {
		t.Fatalf("expected single display password to override group, got %q", devHash)
	}

	// 6. Clear single display -> falls back to group; clear group -> falls back to workspace; clear workspace -> empty
	_ = doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", adminToken, map[string]any{
		"rotation_degrees":      0,
		"master_volume":         100,
		"bandwidth_kbps":        0,
		"kiosk_unlock_password": "",
	})
	if !wscrypto.VerifyKioskPassword("group-pass-2", fetchManifestHash()) {
		t.Fatal("expected fallback to group password after clearing device override")
	}

	_ = doJSON(t, h, http.MethodPatch, "/api/v1/groups/"+grp.ID, adminToken, map[string]any{
		"kiosk_unlock_password": "",
	})
	if !wscrypto.VerifyKioskPassword("all-pass-1", fetchManifestHash()) {
		t.Fatal("expected fallback to workspace password after clearing group password")
	}

	_ = doJSON(t, h, http.MethodPatch, "/api/v1/workspace", adminToken, map[string]any{
		"kiosk_unlock_password": "",
	})
	if got := fetchManifestHash(); got != "" {
		t.Fatalf("expected empty kiosk password hash after clearing workspace password, got %q", got)
	}
}

func TestPublicLANDiscoveryEndpointMatchesExactServerID(t *testing.T) {
	h, _, wsModel := newTestServer(t)

	// Matching server_id (case-insensitive) returns 200 OK
	reqMatch := httptest.NewRequest(http.MethodGet, "/api/v1/public/discovery?server_id="+strings.ToUpper(wsModel.ServerID), nil)
	recMatch := httptest.NewRecorder()
	h.ServeHTTP(recMatch, reqMatch)
	if recMatch.Code != http.StatusOK {
		t.Fatalf("expected 200 for matching server_id, got %d %s", recMatch.Code, recMatch.Body.String())
	}
	if !strings.Contains(recMatch.Body.String(), `"matched":true`) {
		t.Fatalf("expected matched:true in response, got %s", recMatch.Body.String())
	}

	// Empty or non-matching server_id returns 404 without leaking actual server_id
	for _, query := range []string{"", "?server_id=", "?server_id=srv-wrong-0000"} {
		reqMiss := httptest.NewRequest(http.MethodGet, "/api/v1/public/discovery"+query, nil)
		recMiss := httptest.NewRecorder()
		h.ServeHTTP(recMiss, reqMiss)
		if recMiss.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %q, got %d %s", query, recMiss.Code, recMiss.Body.String())
		}
		if strings.Contains(recMiss.Body.String(), wsModel.ServerID) {
			t.Fatalf("404 response leaked actual server_id: %s", recMiss.Body.String())
		}
	}
}
