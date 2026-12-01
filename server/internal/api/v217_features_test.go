package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV217RoleGroupRBACIsolation(t *testing.T) {
	h, repo, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	grpARec := doJSON(t, h, http.MethodPost, "/api/v1/groups", adminToken, map[string]any{
		"name": "Zona Nord", "description": "North region",
	})
	grpBRec := doJSON(t, h, http.MethodPost, "/api/v1/groups", adminToken, map[string]any{
		"name": "Zona Sud", "description": "South region",
	})
	if grpARec.Code != http.StatusCreated || grpBRec.Code != http.StatusCreated {
		t.Fatalf("create groups failed: %d / %d", grpARec.Code, grpBRec.Code)
	}
	var grpA, grpB db.DeviceGroup
	_ = json.Unmarshal(grpARec.Body.Bytes(), &grpA)
	_ = json.Unmarshal(grpBRec.Body.Bytes(), &grpB)

	for _, tc := range []struct {
		id    string
		group string
	}{
		{"dev-north-1", grpA.ID},
		{"dev-south-1", grpB.ID},
	} {
		if err := repo.UpsertPendingDevice(ctx, &db.Device{
			ID: tc.id, WorkspaceID: ws.ID, Name: tc.id, Hostname: tc.id, OSType: "linux", Resolution: "1920x1080",
			PubEd25519: "pk-" + tc.id, PairingStatus: "pending", Status: "online", TelemetryJSON: "{}",
		}); err != nil {
			t.Fatalf("insert device %s: %v", tc.id, err)
		}
		if err := repo.ApproveDevice(ctx, tc.id, tc.id, tc.group, ""); err != nil {
			t.Fatalf("approve device %s: %v", tc.id, err)
		}
	}

	roleRec := doJSON(t, h, http.MethodPost, "/api/v1/roles", adminToken, map[string]any{
		"name":              "Direttore Nord",
		"permissions":       []string{"devices.read", "devices.write", "devices.preview", "playlists.write"},
		"allowed_group_ids": []string{grpA.ID},
	})
	if roleRec.Code != http.StatusCreated {
		t.Fatalf("create scoped role failed: %d %s", roleRec.Code, roleRec.Body.String())
	}
	var scopedRole db.Role
	_ = json.Unmarshal(roleRec.Body.Bytes(), &scopedRole)
	if len(scopedRole.AllowedGroupIDs) != 1 || scopedRole.AllowedGroupIDs[0] != grpA.ID {
		t.Fatalf("expected role allowed_group_ids=[%s], got %+v", grpA.ID, scopedRole.AllowedGroupIDs)
	}

	userRec := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]string{
		"email": "nord@whysignage.com", "name": "Nord Mgr", "password": "password123", "role": scopedRole.Slug,
	})
	if userRec.Code != http.StatusCreated {
		t.Fatalf("create scoped user failed: %d %s", userRec.Code, userRec.Body.String())
	}
	nordToken := loginUserToken(t, h, "nord@whysignage.com", "password123")

	listRec := doJSON(t, h, http.MethodGet, "/api/v1/devices", nordToken, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list devices failed: %d %s", listRec.Code, listRec.Body.String())
	}
	if !strings.Contains(listRec.Body.String(), "dev-north-1") || strings.Contains(listRec.Body.String(), "dev-south-1") {
		t.Fatalf("expected only dev-north-1 visible, got %s", listRec.Body.String())
	}

	mapRec := doJSON(t, h, http.MethodGet, "/api/v1/fleet/map", nordToken, nil)
	if mapRec.Code != http.StatusOK {
		t.Fatalf("fleet map failed: %d %s", mapRec.Code, mapRec.Body.String())
	}
	if !strings.Contains(mapRec.Body.String(), "dev-north-1") || strings.Contains(mapRec.Body.String(), "dev-south-1") {
		t.Fatalf("expected fleet map filtered to allowed group, got %s", mapRec.Body.String())
	}

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name": "Tpl Nord", "width": 1920, "height": 1080,
		"zones": []protocol.ZoneSpec{{ID: "main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1}},
	})
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPatch, "/api/v1/devices/dev-south-1", map[string]string{"name": "Hijack"}},
		{http.MethodPost, "/api/v1/devices/dev-south-1/command", map[string]string{"action": "reboot"}},
		{http.MethodPost, "/api/v1/devices/bulk", map[string]any{"device_ids": []string{"dev-south-1"}, "action": "reboot"}},
		{http.MethodPost, "/api/v1/publish", map[string]any{"template_id": tpl.ID, "device_ids": []string{"dev-south-1"}}},
	} {
		rec := doJSON(t, h, tc.method, tc.path, nordToken, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for out-of-scope %s %s, got %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	okPatch := doJSON(t, h, http.MethodPatch, "/api/v1/devices/dev-north-1", nordToken, map[string]string{"name": "Totem Nord Updated"})
	if okPatch.Code != http.StatusOK {
		t.Fatalf("expected 200 patching device in allowed group, got %d %s", okPatch.Code, okPatch.Body.String())
	}
}

func TestV217DeviceGroupApprovalPolicyOnPublish(t *testing.T) {
	h, repo, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	grpRec := doJSON(t, h, http.MethodPost, "/api/v1/groups", adminToken, map[string]any{
		"name": "Hall VIP", "description": "Approval required", "approval_policy": "single", "required_approvals": 1,
	})
	if grpRec.Code != http.StatusCreated {
		t.Fatalf("create gated group failed: %d %s", grpRec.Code, grpRec.Body.String())
	}
	var grp db.DeviceGroup
	_ = json.Unmarshal(grpRec.Body.Bytes(), &grp)

	if err := repo.UpsertPendingDevice(ctx, &db.Device{
		ID: "dev-vip-1", WorkspaceID: ws.ID, Name: "VIP 1", Hostname: "vip-1", OSType: "linux", Resolution: "1920x1080",
		PubEd25519: "pk-vip", PairingStatus: "pending", Status: "online", TelemetryJSON: "{}",
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ApproveDevice(ctx, "dev-vip-1", "VIP 1", grp.ID, ""); err != nil {
		t.Fatal(err)
	}

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name": "VIP Promo", "width": 1920, "height": 1080,
		"zones": []protocol.ZoneSpec{{ID: "main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1}},
	})
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	if r := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]string{
		"email": "ed-v217@whysignage.com", "name": "Ed", "password": "password123", "role": "editor",
	}); r.Code != http.StatusCreated {
		t.Fatalf("create editor failed: %d %s", r.Code, r.Body.String())
	}
	editorToken := loginUserToken(t, h, "ed-v217@whysignage.com", "password123")

	pubRec := doJSON(t, h, http.MethodPost, "/api/v1/publish", editorToken, map[string]any{
		"template_id": tpl.ID,
		"device_ids":  []string{"dev-vip-1"},
	})
	if pubRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 pending_approval on gated group publish, got %d %s", pubRec.Code, pubRec.Body.String())
	}
	var pubRes struct {
		Status          string             `json:"status"`
		ApprovalRequest db.ApprovalRequest `json:"approval_request"`
	}
	_ = json.Unmarshal(pubRec.Body.Bytes(), &pubRes)
	if pubRes.Status != "pending_approval" || pubRes.ApprovalRequest.ResourceType != "publish" {
		t.Fatalf("unexpected publish approval response: %+v", pubRes)
	}

	// Before approval, device template must remain empty
	devBefore, _ := repo.GetDevice(ctx, "dev-vip-1")
	if devBefore.TemplateID != "" {
		t.Fatalf("expected device template unchanged prior to approval, got %q", devBefore.TemplateID)
	}

	// Admin approves -> template assigned automatically
	revRec := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+pubRes.ApprovalRequest.ID+"/review", adminToken, map[string]string{
		"decision": "approved",
		"comment":  "Approved for Hall VIP",
	})
	if revRec.Code != http.StatusOK {
		t.Fatalf("review approval failed: %d %s", revRec.Code, revRec.Body.String())
	}
	devAfter, _ := repo.GetDevice(ctx, "dev-vip-1")
	if devAfter.TemplateID != tpl.ID {
		t.Fatalf("expected device assigned template %q after approval, got %q", tpl.ID, devAfter.TemplateID)
	}
}

func TestV217WorkspaceMapTileURLAndFleetMap(t *testing.T) {
	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	badRec := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", adminToken, map[string]any{
		"map_tile_url": "ftp://invalid.local/{z}/{x}/{y}.png",
	})
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid map_tile_url scheme, got %d %s", badRec.Code, badRec.Body.String())
	}

	intranetURL := "http://tiles.intranet.local/{z}/{x}/{y}.png"
	okRec := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", adminToken, map[string]any{
		"map_tile_url": intranetURL,
	})
	if okRec.Code != http.StatusOK {
		t.Fatalf("update workspace map_tile_url failed: %d %s", okRec.Code, okRec.Body.String())
	}
	if !strings.Contains(okRec.Body.String(), intranetURL) {
		t.Fatalf("expected map_tile_url in workspace response, got %s", okRec.Body.String())
	}

	mapRec := doJSON(t, h, http.MethodGet, "/api/v1/fleet/map", adminToken, nil)
	if mapRec.Code != http.StatusOK {
		t.Fatalf("fleet map failed: %d %s", mapRec.Code, mapRec.Body.String())
	}
	if !strings.Contains(mapRec.Body.String(), intranetURL) {
		t.Fatalf("expected map_tile_url in /api/v1/fleet/map response, got %s", mapRec.Body.String())
	}
}
