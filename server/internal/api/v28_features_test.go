package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func buildV28TestWASM() []byte {
	encStr := func(s string) []byte { return append([]byte{byte(len(s))}, []byte(s)...) }
	typeBody := []byte{
		0x03,
		0x60, 0x03, 0x7f, 0x7f, 0x7f, 0x00,
		0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f,
		0x60, 0x00, 0x01, 0x7f,
	}
	typeSec := append([]byte{0x01, byte(len(typeBody))}, typeBody...)

	impBody := []byte{0x02}
	impBody = append(impBody, encStr("whysignage")...)
	impBody = append(impBody, encStr("ws_log")...)
	impBody = append(impBody, 0x00, 0x00)
	impBody = append(impBody, encStr("whysignage")...)
	impBody = append(impBody, encStr("ws_kv_set")...)
	impBody = append(impBody, 0x00, 0x01)
	impSec := append([]byte{0x02, byte(len(impBody))}, impBody...)

	funcSec := []byte{0x03, 0x02, 0x01, 0x02}
	memSec := []byte{0x05, 0x03, 0x01, 0x00, 0x01}

	expBody := []byte{0x02}
	expBody = append(expBody, encStr("memory")...)
	expBody = append(expBody, 0x02, 0x00)
	expBody = append(expBody, encStr("plugin_init")...)
	expBody = append(expBody, 0x00, 0x02)
	expSec := append([]byte{0x07, byte(len(expBody))}, expBody...)

	fnBody := []byte{
		0x00,
		0x41, 0x01, 0x41, 0x00, 0x41, 0x02, 0x10, 0x00,
		0x41, 0x10, 0x41, 0x02, 0x41, 0x14, 0x41, 0x02, 0x10, 0x01, 0x1a,
		0x41, 0x00,
		0x0b,
	}
	codeBody := append([]byte{0x01, byte(len(fnBody))}, fnBody...)
	codeSec := append([]byte{0x0a, byte(len(codeBody))}, codeBody...)

	dataBody := []byte{
		0x03,
		0x00, 0x41, 0x00, 0x0b, 0x02, 'h', 'i',
		0x00, 0x41, 0x10, 0x0b, 0x02, 'k', '1',
		0x00, 0x41, 0x14, 0x0b, 0x02, 'v', '1',
	}
	dataSec := append([]byte{0x0b, byte(len(dataBody))}, dataBody...)

	wasm := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	for _, s := range [][]byte{typeSec, impSec, funcSec, memSec, expSec, codeSec, dataSec} {
		wasm = append(wasm, s...)
	}
	return wasm
}

func TestV28FleetBulkActionsRespectsLockAndLogsAudit(t *testing.T) {
	h, repo, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()
	ws, err := repo.GetDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("get default workspace: %v", err)
	}

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name": "Bulk Target", "width": 1920, "height": 1080,
		"zones": []protocol.ZoneSpec{{ID: "main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1}},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create template: %d %s", tplRec.Code, tplRec.Body.String())
	}
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	grpRec := doJSON(t, h, http.MethodPost, "/api/v1/groups", adminToken, map[string]any{
		"name": "Atrio", "description": "Lobby displays",
	})
	if grpRec.Code != http.StatusCreated {
		t.Fatalf("create group: %d %s", grpRec.Code, grpRec.Body.String())
	}
	var grp db.DeviceGroup
	_ = json.Unmarshal(grpRec.Body.Bytes(), &grp)

	for _, id := range []string{"dev-bulk-1", "dev-bulk-2"} {
		if err := repo.UpsertPendingDevice(ctx, &db.Device{
			ID: id, WorkspaceID: ws.ID, Name: id, Hostname: id, OSType: "linux", Resolution: "1920x1080",
			PubEd25519: "pk-" + id, PairingStatus: "pending", Status: "online", TelemetryJSON: "{}",
		}); err != nil {
			t.Fatalf("insert device %s: %v", id, err)
		}
		if err := repo.ApproveDevice(ctx, id, id, "", ""); err != nil {
			t.Fatalf("approve device %s: %v", id, err)
		}
	}
	if err := repo.SetDeviceAssignmentLock(ctx, "dev-bulk-2", true); err != nil {
		t.Fatalf("lock dev-bulk-2: %v", err)
	}

	bulkTpl := doJSON(t, h, http.MethodPost, "/api/v1/devices/bulk", adminToken, map[string]any{
		"device_ids":  []string{"dev-bulk-1", "dev-bulk-2"},
		"action":      "assign_template",
		"template_id": tpl.ID,
	})
	if bulkTpl.Code != http.StatusOK {
		t.Fatalf("bulk assign_template failed: %d %s", bulkTpl.Code, bulkTpl.Body.String())
	}
	var tplRes struct {
		Updated       []string `json:"updated"`
		SkippedLocked []string `json:"skipped_locked"`
	}
	_ = json.Unmarshal(bulkTpl.Body.Bytes(), &tplRes)
	if len(tplRes.Updated) != 1 || tplRes.Updated[0] != "dev-bulk-1" {
		t.Fatalf("expected dev-bulk-1 updated, got %+v", tplRes.Updated)
	}
	if len(tplRes.SkippedLocked) != 1 || tplRes.SkippedLocked[0] != "dev-bulk-2" {
		t.Fatalf("expected dev-bulk-2 skipped_locked, got %+v", tplRes.SkippedLocked)
	}

	bulkGrp := doJSON(t, h, http.MethodPost, "/api/v1/devices/bulk", adminToken, map[string]any{
		"device_ids": []string{"dev-bulk-1", "dev-bulk-2"},
		"action":     "assign_group",
		"group_id":   grp.ID,
	})
	if bulkGrp.Code != http.StatusOK {
		t.Fatalf("bulk assign_group failed: %d %s", bulkGrp.Code, bulkGrp.Body.String())
	}
	d1, _ := repo.GetDevice(ctx, "dev-bulk-1")
	d2, _ := repo.GetDevice(ctx, "dev-bulk-2")
	if d1.TemplateID != tpl.ID || d1.GroupID != grp.ID {
		t.Fatalf("expected dev-bulk-1 updated with template & group, got %+v", d1)
	}
	if d2.TemplateID != "" || d2.GroupID != grp.ID {
		t.Fatalf("expected locked dev-bulk-2 to preserve empty template & receive group, got %+v", d2)
	}

	bulkCmd := doJSON(t, h, http.MethodPost, "/api/v1/devices/bulk", adminToken, map[string]any{
		"device_ids": []string{"dev-bulk-1", "dev-bulk-2"},
		"action":     "display_off",
	})
	if bulkCmd.Code != http.StatusOK {
		t.Fatalf("bulk display_off failed: %d %s", bulkCmd.Code, bulkCmd.Body.String())
	}

	logsRec := doJSON(t, h, http.MethodGet, "/api/v1/audit-logs", adminToken, nil)
	if !strings.Contains(logsRec.Body.String(), "FLEET_BULK_ACTION") {
		t.Fatalf("expected FLEET_BULK_ACTION audit log, got %s", logsRec.Body.String())
	}
}

func TestV28AutomaticZoneApprovalPolicyEnforcementAndQuorum(t *testing.T) {
	h, repo, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	for _, u := range []map[string]string{
		{"email": "ed-v28@whysignage.com", "name": "Ed", "password": "password123", "role": "editor"},
		{"email": "ap1-v28@whysignage.com", "name": "Ap1", "password": "password123", "role": "approver"},
		{"email": "ap2-v28@whysignage.com", "name": "Ap2", "password": "password123", "role": "approver"},
	} {
		if r := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, u); r.Code != http.StatusCreated {
			t.Fatalf("create user %s: %d %s", u["email"], r.Code, r.Body.String())
		}
	}
	editorToken := loginUserToken(t, h, "ed-v28@whysignage.com", "password123")
	ap1Token := loginUserToken(t, h, "ap1-v28@whysignage.com", "password123")
	ap2Token := loginUserToken(t, h, "ap2-v28@whysignage.com", "password123")

	originalPlaylist := &db.Playlist{WorkspaceID: ws.ID, Name: "pl-orig"}
	if err := repo.SavePlaylist(t.Context(), originalPlaylist); err != nil {
		t.Fatal(err)
	}
	replacementPlaylist := &db.Playlist{WorkspaceID: ws.ID, Name: "pl-new"}
	if err := repo.SavePlaylist(t.Context(), replacementPlaylist); err != nil {
		t.Fatal(err)
	}

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name": "Protected Layout", "width": 1920, "height": 1080,
		"zones": []protocol.ZoneSpec{
			{
				ID:             "z-prot",
				Name:           "Corporate Banner",
				X:              0,
				Y:              0,
				W:              1,
				H:              1,
				ZIndex:         1,
				OwnerRoleID:    "role-editor",
				ApprovalPolicy: "quorum",
				ApprovalQuorum: 3,
				PlaylistID:     originalPlaylist.ID,
			},
		},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create template: %d %s", tplRec.Code, tplRec.Body.String())
	}
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	editedZones := append([]protocol.ZoneSpec{}, tpl.Zones...)
	editedZones[0].PlaylistID = replacementPlaylist.ID

	putRec := doJSON(t, h, http.MethodPut, "/api/v1/templates/"+tpl.ID, editorToken, map[string]any{
		"name": "Protected Layout", "width": 1920, "height": 1080, "zones": editedZones,
	})
	if putRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 pending_approval for editor modifying quorum zone, got %d %s", putRec.Code, putRec.Body.String())
	}
	var pendRes struct {
		Status          string             `json:"status"`
		ApprovalRequest db.ApprovalRequest `json:"approval_request"`
	}
	_ = json.Unmarshal(putRec.Body.Bytes(), &pendRes)
	if pendRes.Status != "pending_approval" || pendRes.ApprovalRequest.RequiredApprovals != 3 {
		t.Fatalf("unexpected pending approval payload: %+v", pendRes)
	}

	liveBefore, _ := repo.GetTemplate(context.Background(), tpl.ID)
	if liveBefore.Zones[0].PlaylistID != originalPlaylist.ID {
		t.Fatalf("live template modified before quorum met: %+v", liveBefore.Zones[0])
	}

	// Approve 3 times (approver 1, approver 2, admin) -> quorum 3 met -> live template updates!
	for _, tok := range []string{ap1Token, ap2Token, adminToken} {
		revRec := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+pendRes.ApprovalRequest.ID+"/review", tok, map[string]string{
			"decision": "approved",
			"comment":  "LGTM",
		})
		if revRec.Code != http.StatusOK {
			t.Fatalf("review failed: %d %s", revRec.Code, revRec.Body.String())
		}
	}

	liveAfter, _ := repo.GetTemplate(context.Background(), tpl.ID)
	if liveAfter.Zones[0].PlaylistID != replacementPlaylist.ID {
		t.Fatalf("expected live template updated after 3 approvals, got %s", liveAfter.Zones[0].PlaylistID)
	}
}

func TestV28WASMPluginSandboxInvokeEndpoint(t *testing.T) {
	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	wasmBytes := buildV28TestWASM()
	wasmSum := sha256.Sum256(wasmBytes)
	wasmHex := hex.EncodeToString(wasmSum[:])

	manifest := map[string]any{
		"id":               "com.whysignage.v28wasm",
		"name":             "V28 WASM Counter",
		"version":          "1.0.0",
		"description":      "Test Wazero invocation",
		"author":           "WhySignage QA",
		"license":          "MIT",
		"min_core_version": "1.0.0",
		"permissions":      []string{"storage.kv"},
		"layers": map[string]any{
			"backend_wasm": map[string]any{
				"entrypoint":      "plugin.wasm",
				"sha256":          wasmHex,
				"memory_limit_mb": 8,
			},
			"client_widget": map[string]any{
				"entrypoint":     "widget/index.html",
				"offline_bundle": true,
				"sdk_version":    "1.0",
			},
		},
	}
	manBytes, _ := json.Marshal(manifest)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for name, body := range map[string][]byte{
		"plugin.json":       manBytes,
		"plugin.wasm":       wasmBytes,
		"widget/index.html": []byte("<html><body>Widget</body></html>"),
	} {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		_, _ = fw.Write(body)
	}
	_ = zw.Close()

	var mpBody bytes.Buffer
	mw := multipart.NewWriter(&mpBody)
	part, _ := mw.CreateFormFile("file", "v28wasm.zip")
	_, _ = part.Write(zipBuf.Bytes())
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &mpBody)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("Authorization", "Bearer "+adminToken)
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload plugin zip failed: %d %s", upRec.Code, upRec.Body.String())
	}

	invRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/com.whysignage.v28wasm/invoke", adminToken, map[string]any{
		"kv": map[string]string{"seed": "ok"},
	})
	if invRec.Code != http.StatusOK {
		t.Fatalf("invoke plugin wasm failed: %d %s", invRec.Code, invRec.Body.String())
	}
	var invOut struct {
		PluginID string            `json:"plugin_id"`
		ExitCode int32             `json:"exit_code"`
		Logs     []map[string]any  `json:"logs"`
		KV       map[string]string `json:"kv"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invOut)
	if invOut.ExitCode != 0 || len(invOut.Logs) != 1 || invOut.KV["k1"] != "v1" || invOut.KV["seed"] != "ok" {
		t.Fatalf("unexpected wasm invoke output: %+v", invOut)
	}

	// Disable plugin -> 409 Conflict
	togRec := doJSON(t, h, http.MethodPatch, "/api/v1/plugins/com.whysignage.v28wasm/toggle", adminToken, map[string]bool{
		"enabled": false,
	})
	if togRec.Code != http.StatusOK {
		t.Fatalf("toggle disabled failed: %d %s", togRec.Code, togRec.Body.String())
	}
	disRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/com.whysignage.v28wasm/invoke", adminToken, nil)
	if disRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when invoking disabled plugin, got %d %s", disRec.Code, disRec.Body.String())
	}
}
