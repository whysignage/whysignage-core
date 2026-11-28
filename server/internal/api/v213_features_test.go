package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

func buildV213WASMWithKVAndEvent() []byte {
	encodeStr := func(s string) []byte {
		return append([]byte{byte(len(s))}, []byte(s)...)
	}
	// type 0: (i32, i32, i32, i32) -> i32
	// type 1: () -> i32
	typeBody := []byte{
		0x02,
		0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f,
		0x60, 0x00, 0x01, 0x7f,
	}
	typeSec := append([]byte{0x01, byte(len(typeBody))}, typeBody...)

	impBody := []byte{0x02}
	impBody = append(impBody, encodeStr("whysignage")...)
	impBody = append(impBody, encodeStr("ws_kv_set")...)
	impBody = append(impBody, 0x00, 0x00)
	impBody = append(impBody, encodeStr("whysignage")...)
	impBody = append(impBody, encodeStr("ws_emit_event")...)
	impBody = append(impBody, 0x00, 0x00)
	impSec := append([]byte{0x02, byte(len(impBody))}, impBody...)

	funcSec := []byte{0x03, 0x02, 0x01, 0x01}
	memSec := []byte{0x05, 0x03, 0x01, 0x00, 0x01}

	expBody := []byte{0x02}
	expBody = append(expBody, encodeStr("memory")...)
	expBody = append(expBody, 0x02, 0x00)
	expBody = append(expBody, encodeStr("plugin_init")...)
	expBody = append(expBody, 0x00, 0x02)
	expSec := append([]byte{0x07, byte(len(expBody))}, expBody...)

	fnBody := []byte{
		0x00,
		0x41, 0x10, 0x41, 0x02, 0x41, 0x14, 0x41, 0x02, 0x10, 0x00, 0x1a, // ws_kv_set("k1","v1")
		0x41, 0x18, 0x41, 0x03, 0x41, 0x1c, 0x41, 0x03, 0x10, 0x01, 0x1a, // ws_emit_event("evt","pay")
		0x41, 0x00,
		0x0b,
	}
	codeBody := append([]byte{0x01, byte(len(fnBody))}, fnBody...)
	codeSec := append([]byte{0x0a, byte(len(codeBody))}, codeBody...)

	dataBody := []byte{
		0x04,
		0x00, 0x41, 0x10, 0x0b, 0x02, 'k', '1',
		0x00, 0x41, 0x14, 0x0b, 0x02, 'v', '1',
		0x00, 0x41, 0x18, 0x0b, 0x03, 'e', 'v', 't',
		0x00, 0x41, 0x1c, 0x0b, 0x03, 'p', 'a', 'y',
	}
	dataSec := append([]byte{0x0b, byte(len(dataBody))}, dataBody...)

	wasm := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	for _, s := range [][]byte{typeSec, impSec, funcSec, memSec, expSec, codeSec, dataSec} {
		wasm = append(wasm, s...)
	}
	return wasm
}

func TestV213CrossTenantIDORAndWSIsolation(t *testing.T) {
	h, _, wsA := newTestServer(t)
	tokenA := setupAdminToken(t, h)

	// Create Tenant B and switch JWT context to Tenant B
	createB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", tokenA, map[string]any{
		"name":   "Tenant B",
		"locale": "en",
	})
	if createB.Code != http.StatusCreated {
		t.Fatalf("create tenant B: %d %s", createB.Code, createB.Body.String())
	}
	var wsB db.Workspace
	_ = json.Unmarshal(createB.Body.Bytes(), &wsB)

	swB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants/"+wsB.ID+"/switch", tokenA, nil)
	if swB.Code != http.StatusOK {
		t.Fatalf("switch tenant B: %d %s", swB.Code, swB.Body.String())
	}
	var swRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(swB.Body.Bytes(), &swRes)
	tokenB := swRes.Token

	// Seed Tenant A resources
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", tokenA, map[string]int{"open_minutes": 15})
	devPub, _, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsA.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment("IDOR-1111", devPubB64),
		Hostname:         "tenant-a-screen",
		OSType:           "linux",
	})
	var pairRes protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairRes)
	if appRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/approve", tokenA, protocol.ApproveDeviceRequest{
		ConfirmationCode: "IDOR-1111",
		Name:             "A Screen",
	}); appRec.Code != http.StatusOK {
		t.Fatalf("approve A device: %d %s", appRec.Code, appRec.Body.String())
	}

	grpRec := doJSON(t, h, http.MethodPost, "/api/v1/groups", tokenA, map[string]string{"name": "Group A"})
	var grp db.DeviceGroup
	_ = json.Unmarshal(grpRec.Body.Bytes(), &grp)

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", tokenA, map[string]any{
		"name": "Template A", "width": 1920, "height": 1080,
		"zones": []protocol.ZoneSpec{{ID: "z1", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1}},
	})
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", tokenA, map[string]any{"name": "Playlist A", "items": []any{}})
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	ovRec := doJSON(t, h, http.MethodPost, "/api/v1/overrides", tokenA, map[string]any{
		"name": "Override A", "zone_id": "z1", "media_type": "web", "url": "https://a.local",
		"start_time_utc": time.Now().UTC().Format(time.RFC3339),
		"end_time_utc":   time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	})
	var ov db.ZoneOverride
	_ = json.Unmarshal(ovRec.Body.Bytes(), &ov)

	tsRec := doJSON(t, h, http.MethodPost, "/api/v1/template-schedules", tokenA, map[string]any{
		"name": "Sched A", "template_id": tpl.ID, "start_hhmm": "08:00", "end_hhmm": "18:00",
	})
	var tSched db.TemplateSchedule
	_ = json.Unmarshal(tsRec.Body.Bytes(), &tSched)

	trigRec := doJSON(t, h, http.MethodPost, "/api/v1/triggers", tokenA, map[string]any{
		"name": "Trig A", "source_type": "webhook", "zone_id": "z1", "media_type": "web", "url": "https://a.local", "duration_sec": 60,
	})
	var trig db.TriggerRule
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trig)

	dbRec := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources", tokenA, map[string]any{
		"name": "DB A", "kind": "manual", "rows": []map[string]any{{"k": "v"}},
	})
	var dbSrc db.DataBoundSourceRecord
	_ = json.Unmarshal(dbRec.Body.Bytes(), &dbSrc)

	vwRec := doJSON(t, h, http.MethodPost, "/api/v1/videowalls", tokenA, map[string]any{
		"name": "Wall A", "rows": 1, "cols": 2, "screen_width_mm": 1200, "screen_height_mm": 680,
	})
	var wall struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(vwRec.Body.Bytes(), &wall)

	whRec := doJSON(t, h, http.MethodPost, "/api/v1/webhooks", tokenA, map[string]any{
		"name": "Hook A", "url": "https://hooks.slack.com/services/A/B/C", "events": []string{"approval"},
	})
	var hook db.NotificationWebhook
	_ = json.Unmarshal(whRec.Body.Bytes(), &hook)

	ssoRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", tokenA, map[string]any{
		"kind": "oidc", "name": "Okta A",
	})
	var sso db.SSOProviderRecord
	_ = json.Unmarshal(ssoRec.Body.Bytes(), &sso)

	etkRec := doJSON(t, h, http.MethodPost, "/api/v1/enrollment-tokens", tokenA, map[string]any{"max_uses": 5})
	var etk struct {
		Info db.EnrollmentToken `json:"info"`
	}
	_ = json.Unmarshal(etkRec.Body.Bytes(), &etk)

	// Cross-tenant requests using Tenant B JWT must all be rejected with 403
	idorCases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPatch, "/api/v1/devices/" + pairRes.DeviceID, map[string]string{"name": "Hijack"}},
		{http.MethodDelete, "/api/v1/devices/" + pairRes.DeviceID, nil},
		{http.MethodGet, "/api/v1/devices/" + pairRes.DeviceID + "/config", nil},
		{http.MethodPatch, "/api/v1/devices/" + pairRes.DeviceID + "/config", map[string]int{"rotation_degrees": 90, "master_volume": 50}},
		{http.MethodGet, "/api/v1/devices/" + pairRes.DeviceID + "/events", nil},
		{http.MethodGet, "/api/v1/devices/" + pairRes.DeviceID + "/power-schedule", nil},
		{http.MethodPost, "/api/v1/devices/" + pairRes.DeviceID + "/live-stream/start", map[string]int{"fps": 2}},
		{http.MethodPost, "/api/v1/devices/" + pairRes.DeviceID + "/command", map[string]string{"action": "reboot"}},
		{http.MethodDelete, "/api/v1/groups/" + grp.ID, nil},
		{http.MethodDelete, "/api/v1/enrollment-tokens/" + etk.Info.ID, nil},
		{http.MethodGet, "/api/v1/templates/" + tpl.ID, nil},
		{http.MethodDelete, "/api/v1/templates/" + tpl.ID, nil},
		{http.MethodGet, "/api/v1/playlists/" + pl.ID, nil},
		{http.MethodDelete, "/api/v1/playlists/" + pl.ID, nil},
		{http.MethodPost, "/api/v1/publish", map[string]any{"template_id": tpl.ID, "device_ids": []string{pairRes.DeviceID}}},
		{http.MethodDelete, "/api/v1/overrides/" + ov.ID, nil},
		{http.MethodDelete, "/api/v1/template-schedules/" + tSched.ID, nil},
		{http.MethodDelete, "/api/v1/triggers/" + trig.ID, nil},
		{http.MethodGet, "/api/v1/databound/sources/" + dbSrc.ID + "/data", nil},
		{http.MethodDelete, "/api/v1/databound/sources/" + dbSrc.ID, nil},
		{http.MethodGet, "/api/v1/videowalls/" + wall.ID + "/tiles", nil},
		{http.MethodDelete, "/api/v1/videowalls/" + wall.ID, nil},
		{http.MethodDelete, "/api/v1/webhooks/" + hook.ID, nil},
		{http.MethodDelete, "/api/v1/enterprise/sso/providers/" + sso.ID, nil},
	}
	for _, tc := range idorCases {
		rec := doJSON(t, h, tc.method, tc.path, tokenB, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for cross-tenant %s %s, got %d (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Verify WebSocket BroadcastWorkspace isolation: Tenant A mutations must not reach Tenant B dashboard socket
	ts := httptest.NewServer(h)
	defer ts.Close()
	wsURLA := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/dashboard?token=" + tokenA
	wsURLB := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws/dashboard?token=" + tokenB
	connA, _, err := websocket.DefaultDialer.Dial(wsURLA, nil)
	if err != nil {
		t.Fatalf("dial ws A: %v", err)
	}
	defer connA.Close()
	connB, _, err := websocket.DefaultDialer.Dial(wsURLB, nil)
	if err != nil {
		t.Fatalf("dial ws B: %v", err)
	}
	defer connB.Close()

	// Trigger a playlist_updated event in Tenant A
	_ = doJSON(t, h, http.MethodPut, "/api/v1/playlists/"+pl.ID, tokenA, map[string]any{
		"name":  "Playlist A Updated",
		"items": []any{},
	})

	_ = connA.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msgA, errA := connA.ReadMessage()
	if errA != nil || !strings.Contains(string(msgA), "playlist_updated") {
		t.Fatalf("expected Tenant A WS to receive playlist_updated, got err=%v msg=%s", errA, string(msgA))
	}

	_ = connB.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	_, msgB, errB := connB.ReadMessage()
	if errB == nil {
		t.Fatalf("expected Tenant B WS NOT to receive Tenant A event, got %s", string(msgB))
	}
}

func TestV213PluginWASMPersistentKVAndEvents(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	wasmBytes := buildV213WASMWithKVAndEvent()
	sum := sha256.Sum256(wasmBytes)
	wasmSHA := hex.EncodeToString(sum[:])

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("plugin.json")
	manifestJSON := fmt.Sprintf(`{
		"id":"com.acme.kvtest",
		"name":"Acme KV Test",
		"version":"1.0.0",
		"description":"Persistent WASM KV",
		"author":"Acme",
		"license":"MIT",
		"min_core_version":"1.0.0",
		"categories":["utilities"],
		"permissions":["events.emit"],
		"layers":{
			"backend_wasm":{"entrypoint":"backend/plugin.wasm","sha256":%q,"memory_limit_mb":16}
		}
	}`, wasmSHA)
	_, _ = f1.Write([]byte(manifestJSON))
	f2, _ := zw.Create("backend/plugin.wasm")
	_, _ = f2.Write(wasmBytes)
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "kvtest.zip")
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

	// Put an existing custom KV entry and verify invoke merges & persists both
	putKV := doJSON(t, h, http.MethodPut, "/api/v1/plugins/com.acme.kvtest/kv", token, map[string]any{
		"kv": map[string]string{"preset": "hello"},
	})
	if putKV.Code != http.StatusOK {
		t.Fatalf("PUT plugin kv failed: %d %s", putKV.Code, putKV.Body.String())
	}

	invRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/com.acme.kvtest/invoke", token, map[string]any{})
	if invRec.Code != http.StatusOK {
		t.Fatalf("invoke wasm failed: %d %s", invRec.Code, invRec.Body.String())
	}
	var invRes struct {
		ExitCode int               `json:"exit_code"`
		KV       map[string]string `json:"kv"`
		Events   []struct {
			Name    string `json:"Name"`
			Payload string `json:"Payload"`
		} `json:"events"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invRes)
	if invRes.KV["k1"] != "v1" || invRes.KV["preset"] != "hello" || len(invRes.Events) != 1 || invRes.Events[0].Name != "evt" {
		t.Fatalf("unexpected invoke result: %+v", invRes)
	}

	// Verify persistence on GET /kv and delete key
	getKV := doJSON(t, h, http.MethodGet, "/api/v1/plugins/com.acme.kvtest/kv", token, nil)
	if getKV.Code != http.StatusOK || !strings.Contains(getKV.Body.String(), `"k1":"v1"`) || !strings.Contains(getKV.Body.String(), `"preset":"hello"`) {
		t.Fatalf("GET plugin kv failed: %d %s", getKV.Code, getKV.Body.String())
	}

	delKey := doJSON(t, h, http.MethodDelete, "/api/v1/plugins/com.acme.kvtest/kv/preset", token, nil)
	if delKey.Code != http.StatusNoContent {
		t.Fatalf("DELETE plugin kv key failed: %d %s", delKey.Code, delKey.Body.String())
	}

	// Verify audit log captured PLUGIN_EVENT_EMITTED
	logsRec := doJSON(t, h, http.MethodGet, "/api/v1/audit-logs", token, nil)
	if !strings.Contains(logsRec.Body.String(), "PLUGIN_EVENT_EMITTED") {
		t.Fatalf("expected PLUGIN_EVENT_EMITTED audit log, got %s", logsRec.Body.String())
	}
}

func TestV213HebrewProfileLocaleAndWorkspaceLocale(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	meRec := doJSON(t, h, http.MethodPatch, "/api/v1/auth/me", token, map[string]string{
		"name":   "Admin HE",
		"locale": "he",
	})
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"locale":"he"`) {
		t.Fatalf("expected PATCH /api/v1/auth/me with locale=he to return 200, got %d %s", meRec.Code, meRec.Body.String())
	}

	wsRec := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", token, map[string]any{
		"default_locale": "he",
	})
	if wsRec.Code != http.StatusOK || !strings.Contains(wsRec.Body.String(), `"default_locale":"he"`) {
		t.Fatalf("expected PATCH /api/v1/workspace with default_locale=he to return 200, got %d %s", wsRec.Code, wsRec.Body.String())
	}

	badWsRec := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", token, map[string]any{
		"default_locale": "xx",
	})
	if badWsRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid workspace default_locale, got %d", badWsRec.Code)
	}
}
