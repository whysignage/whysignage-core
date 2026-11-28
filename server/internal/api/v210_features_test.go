package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func TestV210FeedConditionTriggerPlaylistGovernanceAndApproverRoles(t *testing.T) {
	h, repo, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// 1. Trigger Rule with source_type=weather & condition_expr persistence
	trgRec := doJSON(t, h, http.MethodPost, "/api/v1/triggers", adminToken, map[string]any{
		"name":           "Allerta Caldo",
		"source_type":    "weather",
		"zone_id":        "main",
		"media_type":     "web",
		"url":            "https://api.open-meteo.com/v1/forecast?latitude=45.46&longitude=9.19&current=temperature_2m",
		"condition_expr": "current.temperature_2m > 32",
		"duration_sec":   180,
	})
	if trgRec.Code != http.StatusCreated {
		t.Fatalf("create weather trigger failed: %d %s", trgRec.Code, trgRec.Body.String())
	}
	var createdTrg db.TriggerRule
	_ = json.Unmarshal(trgRec.Body.Bytes(), &createdTrg)
	if createdTrg.ConditionExpr != "current.temperature_2m > 32" || createdTrg.SourceType != "weather" {
		t.Fatalf("expected persisted condition_expr/source_type, got %+v", createdTrg)
	}

	trgListRec := doJSON(t, h, http.MethodGet, "/api/v1/triggers", adminToken, nil)
	var trgList []db.TriggerRule
	if err := json.Unmarshal(trgListRec.Body.Bytes(), &trgList); err != nil {
		t.Fatalf("unmarshal trigger list: %v (%s)", err, trgListRec.Body.String())
	}
	if len(trgList) == 0 || trgList[0].ConditionExpr != "current.temperature_2m > 32" {
		t.Fatalf("expected condition_expr in GET /api/v1/triggers, got %+v", trgList)
	}

	// 2. Create custom roles (Marketing Owner, Approver A, Approver B, Unrelated Approver C) + users
	roleSpecs := []struct {
		name  string
		slug  string
		perms []string
	}{
		{"Marketing Editor", "mkt_editor", []string{rbac.PermPlaylistsRead, rbac.PermPlaylistsWrite, rbac.PermTemplatesRead}},
		{"Branch Editor", "branch_editor", []string{rbac.PermPlaylistsRead, rbac.PermPlaylistsWrite, rbac.PermTemplatesRead}},
		{"Approver A", "approver_a", []string{rbac.PermApprovalsReview, rbac.PermTemplatesRead, rbac.PermPlaylistsRead}},
		{"Approver B", "approver_b", []string{rbac.PermApprovalsReview, rbac.PermTemplatesRead, rbac.PermPlaylistsRead}},
		{"Approver C", "approver_c", []string{rbac.PermApprovalsReview, rbac.PermTemplatesRead, rbac.PermPlaylistsRead}},
	}
	roleIDs := map[string]string{}
	for _, rs := range roleSpecs {
		rRec := doJSON(t, h, http.MethodPost, "/api/v1/roles", adminToken, map[string]any{
			"name":        rs.name,
			"slug":        rs.slug,
			"permissions": rs.perms,
		})
		if rRec.Code != http.StatusCreated {
			t.Fatalf("create role %s failed: %d %s", rs.slug, rRec.Code, rRec.Body.String())
		}
		var roleObj db.Role
		_ = json.Unmarshal(rRec.Body.Bytes(), &roleObj)
		roleIDs[rs.slug] = roleObj.ID
	}

	for _, u := range []map[string]string{
		{"email": "mkt@whysignage.com", "name": "Mkt", "password": "password123", "role": "mkt_editor", "role_id": roleIDs["mkt_editor"]},
		{"email": "branch@whysignage.com", "name": "Branch", "password": "password123", "role": "branch_editor", "role_id": roleIDs["branch_editor"]},
		{"email": "appa@whysignage.com", "name": "AppA", "password": "password123", "role": "approver_a", "role_id": roleIDs["approver_a"]},
		{"email": "appb@whysignage.com", "name": "AppB", "password": "password123", "role": "approver_b", "role_id": roleIDs["approver_b"]},
		{"email": "appc@whysignage.com", "name": "AppC", "password": "password123", "role": "approver_c", "role_id": roleIDs["approver_c"]},
	} {
		if r := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, u); r.Code != http.StatusCreated {
			t.Fatalf("create user %s: %d %s", u["email"], r.Code, r.Body.String())
		}
	}

	mktToken := loginUserToken(t, h, "mkt@whysignage.com", "password123")
	branchToken := loginUserToken(t, h, "branch@whysignage.com", "password123")
	appAToken := loginUserToken(t, h, "appa@whysignage.com", "password123")
	appBToken := loginUserToken(t, h, "appb@whysignage.com", "password123")
	appCToken := loginUserToken(t, h, "appc@whysignage.com", "password123")

	// Create Playlist & Template binding it to a protected zone owned by mkt_editor with unanimous designated approvers [A, B]
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", adminToken, map[string]any{
		"name":         "Promo Principale",
		"sync_enabled": false,
		"items": []protocol.PlaylistItemSpec{
			{ID: "it-orig", Type: "web", URL: "https://orig.example", DurationMs: 10000, Order: 0},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create playlist: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name": "Lobby Governance", "width": 1920, "height": 1080,
		"zones": []protocol.ZoneSpec{
			{
				ID:              "z-corp",
				Name:            "Corporate",
				X:               0,
				Y:               0,
				W:               1,
				H:               1,
				ZIndex:          1,
				PlaylistID:      pl.ID,
				OwnerRoleID:     roleIDs["mkt_editor"],
				ApprovalPolicy:  "unanimous",
				ApproverRoleIDs: []string{roleIDs["approver_a"], roleIDs["approver_b"]},
			},
		},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create template: %d %s", tplRec.Code, tplRec.Body.String())
	}

	// 3. Branch editor tries to update playlist bound to Marketing-owned zone -> 403 Forbidden
	forbidPl := doJSON(t, h, http.MethodPut, "/api/v1/playlists/"+pl.ID, branchToken, map[string]any{
		"name": "Hijacked Promo",
		"items": []protocol.PlaylistItemSpec{
			{ID: "it-bad", Type: "web", URL: "https://bad.example", DurationMs: 5000, Order: 0},
		},
	})
	if forbidPl.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when non-owner modifies zone playlist, got %d %s", forbidPl.Code, forbidPl.Body.String())
	}

	// 4. Marketing editor updates playlist -> 202 pending_approval with required_approvals == 2 (designated [A, B])
	pendPl := doJSON(t, h, http.MethodPut, "/api/v1/playlists/"+pl.ID, mktToken, map[string]any{
		"name": "Promo V2 Approvata",
		"items": []protocol.PlaylistItemSpec{
			{ID: "it-v2", Type: "web", URL: "https://approved.example", DurationMs: 12000, Order: 0},
		},
	})
	if pendPl.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for protected playlist update, got %d %s", pendPl.Code, pendPl.Body.String())
	}
	var pendRes struct {
		Status          string             `json:"status"`
		ApprovalRequest db.ApprovalRequest `json:"approval_request"`
	}
	_ = json.Unmarshal(pendPl.Body.Bytes(), &pendRes)
	if pendRes.Status != "pending_approval" || pendRes.ApprovalRequest.RequiredApprovals != 2 {
		t.Fatalf("unexpected pending playlist approval payload: %+v", pendRes)
	}

	// Live playlist must still have original name before approval
	livePlBefore, _ := repo.GetPlaylist(context.Background(), pl.ID)
	if livePlBefore.Name != "Promo Principale" {
		t.Fatalf("live playlist mutated before approval: %s", livePlBefore.Name)
	}

	// 5. Undesignated Approver C tries to review -> 403 Forbidden
	forbidRev := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+pendRes.ApprovalRequest.ID+"/review", appCToken, map[string]string{
		"decision": "approved",
	})
	if forbidRev.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when undesignated role reviews zone approval, got %d %s", forbidRev.Code, forbidRev.Body.String())
	}

	// 6. Designated Approver A + Approver B approve -> status becomes approved and live playlist updates!
	revA := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+pendRes.ApprovalRequest.ID+"/review", appAToken, map[string]string{
		"decision": "approved",
		"comment":  "OK A",
	})
	if revA.Code != http.StatusOK {
		t.Fatalf("approver A failed: %d %s", revA.Code, revA.Body.String())
	}
	revB := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+pendRes.ApprovalRequest.ID+"/review", appBToken, map[string]string{
		"decision": "approved",
		"comment":  "OK B",
	})
	if revB.Code != http.StatusOK {
		t.Fatalf("approver B failed: %d %s", revB.Code, revB.Body.String())
	}
	var finalAr db.ApprovalRequest
	_ = json.Unmarshal(revB.Body.Bytes(), &finalAr)
	if finalAr.Status != "approved" {
		t.Fatalf("expected final approval status 'approved', got %s", finalAr.Status)
	}

	livePlAfter, _ := repo.GetPlaylist(context.Background(), pl.ID)
	if livePlAfter.Name != "Promo V2 Approvata" || len(livePlAfter.Items) != 1 || livePlAfter.Items[0].ID != "it-v2" {
		t.Fatalf("expected live playlist updated after unanimous approval, got %+v", livePlAfter)
	}
}
