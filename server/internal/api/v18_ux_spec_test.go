package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV18InfinitePlaylistZoneStylingCustomRBACAndPoPExports(t *testing.T) {
	h, repo, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Showcase 4K")

	// 1. Playlist with finite prefix item (5s) + infinite item (never switches to trailing item)
	const anchorMs int64 = 1767225600000
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name":            "Static + Prefix",
		"sync_enabled":    true,
		"epoch_anchor_ms": anchorMs,
		"items": []protocol.PlaylistItemSpec{
			{ID: "it-prefix", Type: "web", URL: "https://example.org/intro", DurationMs: 5000, Order: 0},
			{ID: "it-inf", Type: "web", URL: "https://example.org/always", DurationMs: 0, Infinite: true, Order: 1},
			{ID: "it-after", Type: "web", URL: "https://example.org/never", DurationMs: 5000, Order: 2},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	home := &db.Template{WorkspaceID: wsModel.ID, Name: "Home", Width: 1920, Height: 1080}
	if err := repo.SaveTemplate(t.Context(), home); err != nil {
		t.Fatal(err)
	}
	// 2. Template with zone border, radius, rotation, and return_template_id
	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name":   "Styled Interactive",
		"width":  1920,
		"height": 1080,
		"zones": []protocol.ZoneSpec{
			{
				ID:               "z-styled",
				Name:             "Styled Zone",
				X:                0.05,
				Y:                0.05,
				W:                0.9,
				H:                0.9,
				ZIndex:           1,
				Rotation:         12,
				BorderColor:      "#38bdf8",
				BorderWidth:      4,
				BorderRadius:     16,
				Interactive:      true,
				PlaylistID:       pl.ID,
				ReturnTemplateID: home.ID,
			},
		},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create styled template failed: %d %s", tplRec.Code, tplRec.Body.String())
	}
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	assignRec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID, token, map[string]any{
		"template_id": tpl.ID,
	})
	if assignRec.Code != http.StatusOK {
		t.Fatalf("assign template failed: %d %s", assignRec.Code, assignRec.Body.String())
	}

	// Verify signed manifest carries infinite item & zone styling
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("manifest fetch failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	pubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, pubBytes)
	if err != nil {
		t.Fatalf("VerifyManifest failed: %v", err)
	}
	if len(man.Template.Zones) != 1 || man.Template.Zones[0].BorderWidth != 4 || man.Template.Zones[0].BorderRadius != 16 || man.Template.Zones[0].BorderColor != "#38bdf8" || man.Template.Zones[0].ReturnTemplateID != home.ID {
		t.Fatalf("expected zone styling/return_template_id in signed manifest, got %+v", man.Template.Zones)
	}
	if len(man.Playlists) != 1 || !man.Playlists[0].Items[1].Infinite || man.Playlists[0].Items[1].DurationMs != 0 {
		t.Fatalf("expected infinite flag preserved in manifest, got %+v", man.Playlists)
	}

	// Deterministic ResolveZonePlayback respects prefix then locks permanently on infinite item
	plSpec := &man.Playlists[0]
	decPrefix := protocol.ResolveZonePlayback(time.UnixMilli(anchorMs+2000), "z-styled", nil, plSpec)
	if decPrefix.PlaylistItem == nil || decPrefix.PlaylistItem.ID != "it-prefix" {
		t.Fatalf("expected prefix item at +2s, got %+v", decPrefix.PlaylistItem)
	}
	decInf1 := protocol.ResolveZonePlayback(time.UnixMilli(anchorMs+7000), "z-styled", nil, plSpec)
	decInf2 := protocol.ResolveZonePlayback(time.UnixMilli(anchorMs+86400000), "z-styled", nil, plSpec)
	if decInf1.PlaylistItem == nil || decInf1.PlaylistItem.ID != "it-inf" || decInf2.PlaylistItem == nil || decInf2.PlaylistItem.ID != "it-inf" {
		t.Fatalf("expected permanent lock on it-inf, got %+v / %+v", decInf1.PlaylistItem, decInf2.PlaylistItem)
	}

	// 3. Custom RBAC role lifecycle + system role deletion protection + user role reassignment
	roleRec := doJSON(t, h, http.MethodPost, "/api/v1/roles", token, map[string]any{
		"name":        "Direttore Filiale",
		"permissions": []string{"devices.read", "templates.write"},
	})
	if roleRec.Code != http.StatusCreated {
		t.Fatalf("create custom role failed: %d %s", roleRec.Code, roleRec.Body.String())
	}
	var customRole db.Role
	_ = json.Unmarshal(roleRec.Body.Bytes(), &customRole)

	rolesListRec := doJSON(t, h, http.MethodGet, "/api/v1/roles", token, nil)
	var allRoles []db.Role
	_ = json.Unmarshal(rolesListRec.Body.Bytes(), &allRoles)
	var sysRoleID string
	for _, r := range allRoles {
		if r.IsSystem {
			sysRoleID = r.ID
			break
		}
	}
	if sysRoleID == "" {
		t.Fatal("expected at least one system role")
	}
	delSysRec := doJSON(t, h, http.MethodDelete, "/api/v1/roles/"+sysRoleID, token, nil)
	if delSysRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting system role, got %d %s", delSysRec.Code, delSysRec.Body.String())
	}

	userRec := doJSON(t, h, http.MethodPost, "/api/v1/users", token, map[string]string{
		"email":    "filiale@whysignage.com",
		"name":     "Marco Filiale",
		"password": "password123",
		"role":     "viewer",
	})
	if userRec.Code != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", userRec.Code, userRec.Body.String())
	}
	var createdUser db.User
	_ = json.Unmarshal(userRec.Body.Bytes(), &createdUser)

	patchUserRec := doJSON(t, h, http.MethodPatch, "/api/v1/users/"+createdUser.ID, token, map[string]string{
		"role":    customRole.Slug,
		"role_id": customRole.ID,
	})
	if patchUserRec.Code != http.StatusOK || !strings.Contains(patchUserRec.Body.String(), customRole.Slug) {
		t.Fatalf("update user role failed: %d %s", patchUserRec.Code, patchUserRec.Body.String())
	}

	delCustomRec := doJSON(t, h, http.MethodDelete, "/api/v1/roles/"+customRole.ID, token, nil)
	if delCustomRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting custom role, got %d %s", delCustomRec.Code, delCustomRec.Body.String())
	}

	// 4. Proof-of-Play filtered queries & JSON / CSV / PDF exports
	popBytes, _ := json.Marshal([]protocol.ProofOfPlayRecord{
		{
			ZoneID:       "z-styled",
			MediaID:      "med-a",
			Filename:     "spot_a.mp4",
			StartedAtUTC: "2026-11-20T10:00:00Z",
			EndedAtUTC:   "2026-11-20T10:00:15Z",
			PlayedMs:     15000,
		},
		{
			ZoneID:       "z-styled",
			MediaID:      "med-b",
			Filename:     "spot_b.mp4",
			StartedAtUTC: "2026-11-25T10:00:00Z",
			EndedAtUTC:   "2026-11-25T10:00:25Z",
			PlayedMs:     25000,
		},
	})
	popIngest := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/proof-of-play", devID, devPriv, popBytes)
	if popIngest.Code != http.StatusAccepted {
		t.Fatalf("pop ingest failed: %d %s", popIngest.Code, popIngest.Body.String())
	}

	jsonExport := doJSON(t, h, http.MethodGet, "/api/v1/analytics/proof-of-play?format=json&media_id=med-b&from=2026-11-22&to=2026-11-27", token, nil)
	if jsonExport.Code != http.StatusOK {
		t.Fatalf("pop json export failed: %d %s", jsonExport.Code, jsonExport.Body.String())
	}
	if !strings.Contains(jsonExport.Body.String(), `"total_plays":1`) || !strings.Contains(jsonExport.Body.String(), `"total_played_ms":25000`) {
		t.Fatalf("unexpected filtered JSON PoP export: %s", jsonExport.Body.String())
	}
	if ct := jsonExport.Header().Get("Content-Disposition"); !strings.Contains(ct, "whysignage-proof-of-play.json") {
		t.Fatalf("expected attachment filename header, got %q", ct)
	}
}
