package api_test

import (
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
