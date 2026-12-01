package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/videowall"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV17VideowallWayfinderAndProfileMe(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Videowall Tile Display")

	// 1. Save Wayfinder Building and reference it inside a playlist item
	bldg := wayfinder.Building{
		ID:            "bldg-v17",
		Name:          "Torre Nord",
		DefaultLocale: "it",
		Floors: []wayfinder.Floor{
			{ID: "f0", Level: 0, Label: "Piano Terra", WidthM: 50, HeightM: 35},
		},
		Nodes: []wayfinder.NavNode{
			{ID: "kiosk-0", FloorID: "f0", X: 5, Y: 10, Kind: "kiosk", Accessible: true, Label: "Ingresso"},
		},
		Edges: []wayfinder.NavEdge{},
		POIs: []wayfinder.POI{
			{ID: "poi-infopoint", NodeID: "kiosk-0", FloorID: "f0", Name: "Info Point", Category: "info"},
		},
	}
	saveWfRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", token, bldg)
	if saveWfRec.Code != http.StatusCreated {
		t.Fatalf("create wayfinder building failed: %d %s", saveWfRec.Code, saveWfRec.Body.String())
	}

	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name":         "Playlist Mappa Sync",
		"sync_enabled": true,
		"items": []protocol.PlaylistItemSpec{
			{
				ID:                  "it-wf-1",
				Type:                "wayfinder",
				WayfinderBuildingID: bldg.ID,
				DurationMs:          20000,
				Order:               0,
			},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create wayfinder playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	// 2. Create Videowall and update via PUT /api/v1/videowalls/{id} with device assignment + playlist
	vwRec := doJSON(t, h, http.MethodPost, "/api/v1/videowalls", token, videowall.WallLayout{
		Name:           "Lobby 2x2",
		Rows:           2,
		Cols:           2,
		ScreenWidthMM:  1000,
		ScreenHeightMM: 500,
		BezelLeftMM:    5,
		BezelRightMM:   5,
		BezelTopMM:     5,
		BezelBottomMM:  5,
	})
	if vwRec.Code != http.StatusCreated {
		t.Fatalf("create videowall failed: %d %s", vwRec.Code, vwRec.Body.String())
	}
	var createdVW videowall.WallLayout
	_ = json.Unmarshal(vwRec.Body.Bytes(), &createdVW)

	putVW := doJSON(t, h, http.MethodPut, "/api/v1/videowalls/"+createdVW.ID, token, videowall.WallLayout{
		ID:             createdVW.ID,
		Name:           "Lobby 2x2 Aggiornato",
		Rows:           2,
		Cols:           2,
		ScreenWidthMM:  1000,
		ScreenHeightMM: 500,
		BezelLeftMM:    5,
		BezelRightMM:   5,
		BezelTopMM:     5,
		BezelBottomMM:  5,
		PlaylistID:     pl.ID,
		Assignments:    map[string]string{"1:0": devID},
	})
	if putVW.Code != http.StatusOK {
		t.Fatalf("update videowall failed: %d %s", putVW.Code, putVW.Body.String())
	}

	// 3. Verify signed manifest for devID carries VideowallTile (row=1, col=0), auto-created Zone + Playlist, and WayfinderBuildings
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("get device manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	pubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, pubBytes)
	if err != nil {
		t.Fatalf("VerifyManifest failed: %v", err)
	}
	if man.VideowallTile == nil || man.VideowallTile.Row != 1 || man.VideowallTile.Col != 0 || man.VideowallTile.WallID != createdVW.ID {
		t.Fatalf("expected VideowallTile row=1 col=0 for wall %s, got %+v", createdVW.ID, man.VideowallTile)
	}
	if man.VideowallTile.CropW <= 0 || man.VideowallTile.CropW >= 0.6 {
		t.Fatalf("unexpected bezel crop width for 2x2 wall: %+v", man.VideowallTile)
	}
	if len(man.Template.Zones) != 1 || man.Template.Zones[0].PlaylistID != pl.ID {
		t.Fatalf("expected auto-assigned fullscreen videowall zone for playlist %s, got %+v", pl.ID, man.Template.Zones)
	}
	if len(man.WayfinderBuildings) != 1 || man.WayfinderBuildings[0].ID != bldg.ID {
		t.Fatalf("expected embedded wayfinder building %s in manifest, got %+v", bldg.ID, man.WayfinderBuildings)
	}
	if len(man.Playlists) != 1 || len(man.Playlists[0].Items) != 1 || man.Playlists[0].Items[0].WayfinderBuildingID != bldg.ID {
		t.Fatalf("expected wayfinder playlist item in manifest, got %+v", man.Playlists)
	}

	// 4. Operator Self-Service Profile & Password Change via PATCH /api/v1/auth/me
	badPassRec := doJSON(t, h, http.MethodPatch, "/api/v1/auth/me", token, map[string]string{
		"name":             "Admin Renamed",
		"locale":           "en",
		"current_password": "wrong-password",
		"new_password":     "newpass1234",
	})
	if badPassRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong current_password, got %d %s", badPassRec.Code, badPassRec.Body.String())
	}

	okProfileRec := doJSON(t, h, http.MethodPatch, "/api/v1/auth/me", token, map[string]string{
		"name":             "Simone Operatore",
		"locale":           "en",
		"current_password": "supersecret123",
		"new_password":     "newsecret999",
	})
	if okProfileRec.Code != http.StatusOK || !strings.Contains(okProfileRec.Body.String(), "Simone Operatore") {
		t.Fatalf("expected 200 on PATCH /api/v1/auth/me, got %d %s", okProfileRec.Code, okProfileRec.Body.String())
	}

	newToken := loginUserToken(t, h, "admin@whysignage.com", "newsecret999")
	if newToken == "" {
		t.Fatal("expected login with updated password to succeed")
	}
}
