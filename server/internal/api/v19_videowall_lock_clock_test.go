package api_test

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/videowall"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

func TestV19VideowallBezelsMixedTilesLockClockAndFixedZone(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	dev1ID, dev1Priv := pairTestDevice(t, h, token, wsModel.ServerID, "Display Milano")
	dev2ID, _ := pairTestDevice(t, h, token, wsModel.ServerID, "Display Roma")

	// 1. Official Clock Plugin is registered in Plugin Store catalog
	clockHits := pluginstore.Search("", "clock")
	foundClock := false
	for _, entry := range clockHits {
		if entry.ID == "com.whysignage.clock" {
			foundClock = true
			break
		}
	}
	if !foundClock {
		t.Fatalf("expected official com.whysignage.clock plugin in catalog")
	}

	// 2. Asymmetric horizontal vs vertical bezel geometry & mixed landscape/portrait tiles
	mixedWall := videowall.WallLayout{
		Name:           "Mixed H+V Lobby",
		Rows:           1,
		Cols:           2,
		ScreenWidthPx:  1920,
		ScreenHeightPx: 1080,
		ScreenWidthMM:  1200,
		ScreenHeightMM: 680,
		BezelLeftMM:    20,
		BezelRightMM:   20, // H gap = 40mm
		BezelTopMM:     5,
		BezelBottomMM:  5, // V gap = 10mm
		Tiles: []videowall.WallTilePlacement{
			{
				ID:          "t-land",
				DeviceID:    dev1ID,
				Row:         0,
				Col:         0,
				Orientation: "landscape",
				XMM:         0,
				YMM:         0,
				WidthMM:     1200,
				HeightMM:    680,
			},
			{
				ID:          "t-port",
				DeviceID:    dev2ID,
				Row:         0,
				Col:         1,
				Orientation: "portrait",
				XMM:         1240, // 1200 + 40mm H bezel gap
				YMM:         0,
				WidthMM:     680,
				HeightMM:    1200,
			},
		},
	}
	computed, err := videowall.ComputeAllTiles(mixedWall)
	if err != nil || len(computed) != 2 {
		t.Fatalf("ComputeAllTiles mixed failed: err=%v len=%d", err, len(computed))
	}
	// Total W = 1240 + 680 = 1920mm, Total H = 1200mm
	if math.Abs(computed[0].TotalCanvasWidthMM-1920) > 0.01 || math.Abs(computed[0].TotalCanvasHeightMM-1200) > 0.01 {
		t.Fatalf("unexpected mixed canvas dimensions: %+v", computed[0])
	}
	if math.Abs(computed[1].CropX-(1240.0/1920.0)) > 0.001 {
		t.Fatalf("portrait neighbor X did not respect 40mm horizontal bezel gap: cropX=%v", computed[1].CropX)
	}

	// 3. Create playlist with Clock item + create template using FixedItem (Clock) + DataSource
	dsRec := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources", token, map[string]any{
		"name":     "Listino Statico",
		"kind":     "manual",
		"csv_text": "voce,valore\nCaffé,1.50€",
	})
	if dsRec.Code != http.StatusCreated {
		t.Fatalf("create databound failed: %d %s", dsRec.Code, dsRec.Body.String())
	}
	var dsOut db.DataBoundSourceRecord
	_ = json.Unmarshal(dsRec.Body.Bytes(), &dsOut)

	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name":         "Wall Playlist",
		"sync_enabled": true,
		"items": []protocol.PlaylistItemSpec{
			{
				ID:         "it-clock",
				Type:       "clock",
				DurationMs: 15000,
				Order:      0,
				ClockConfig: &protocol.ClockConfigSpec{
					Mode:     "hybrid",
					Style:    "neon",
					Timezone: "Europe/Rome",
				},
			},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create wall playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	// Template 1 with FixedItem clock + FixedItem databound
	tpl1Rec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name":   "Zone Fissa + Clock",
		"width":  1920,
		"height": 1080,
		"zones": []protocol.ZoneSpec{
			{
				ID:     "z-clock-fixed",
				Name:   "Orologio Fisso",
				X:      0,
				Y:      0,
				W:      0.5,
				H:      1,
				ZIndex: 1,
				FixedItem: &protocol.PlaylistItemSpec{
					ID:       "fix-clk",
					Type:     "clock",
					Infinite: true,
					ClockConfig: &protocol.ClockConfigSpec{
						Mode:  "analog",
						Title: "Milano",
					},
				},
			},
			{
				ID:     "z-db-fixed",
				Name:   "Prezzi Fissi",
				X:      0.5,
				Y:      0,
				W:      0.5,
				H:      1,
				ZIndex: 2,
				FixedItem: &protocol.PlaylistItemSpec{
					ID:           "fix-db",
					Type:         "databound",
					DataSourceID: dsOut.ID,
					WidgetLayout: "menu",
					Infinite:     true,
				},
			},
		},
	})
	if tpl1Rec.Code != http.StatusCreated {
		t.Fatalf("create tpl1 failed: %d %s", tpl1Rec.Code, tpl1Rec.Body.String())
	}
	var tpl1 db.Template
	_ = json.Unmarshal(tpl1Rec.Body.Bytes(), &tpl1)

	tpl2Rec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name":   "Template Alternativo",
		"width":  1920,
		"height": 1080,
		"zones": []protocol.ZoneSpec{
			{ID: "z2", Name: "Solo", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1},
		},
	})
	var tpl2 db.Template
	_ = json.Unmarshal(tpl2Rec.Body.Bytes(), &tpl2)

	// Assign tpl1 to dev1 and lock dev1
	if res := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+dev1ID, token, map[string]any{
		"template_id":       tpl1.ID,
		"assignment_locked": true,
	}); res.Code != http.StatusOK {
		t.Fatalf("assign & lock failed: %d %s", res.Code, res.Body.String())
	}

	// Verify FixedItem databound snapshot & clock survived into signed manifest
	man1Rec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", dev1ID, dev1Priv, nil)
	if man1Rec.Code != http.StatusOK {
		t.Fatalf("manifest1 failed: %d %s", man1Rec.Code, man1Rec.Body.String())
	}
	var env1 protocol.SignedManifestEnvelope
	_ = json.Unmarshal(man1Rec.Body.Bytes(), &env1)
	raw1, _ := base64.StdEncoding.DecodeString(env1.ManifestBytesB64)
	var man1 protocol.Manifest
	_ = json.Unmarshal(raw1, &man1)
	if len(man1.Template.Zones) != 2 || man1.Template.Zones[0].FixedItem == nil || man1.Template.Zones[0].FixedItem.Type != "clock" {
		t.Fatalf("expected FixedItem clock on zone 0, got: %+v", man1.Template.Zones)
	}
	if len(man1.DataSources) != 1 || man1.DataSources[0].ID != dsOut.ID {
		t.Fatalf("expected FixedItem DataSource snapshot collected in manifest, got %+v", man1.DataSources)
	}

	// Attempting to change template on locked dev1 returns 409 Conflict
	conflictPatch := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+dev1ID, token, map[string]any{
		"template_id": tpl2.ID,
	})
	if conflictPatch.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict patching locked device template, got %d %s", conflictPatch.Code, conflictPatch.Body.String())
	}

	// Attempting to publish another template ONLY to locked dev1 returns 409 Conflict
	conflictPub := doJSON(t, h, http.MethodPost, "/api/v1/publish", token, map[string]any{
		"template_id": tpl2.ID,
		"device_ids":  []string{dev1ID},
	})
	if conflictPub.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict publishing to locked device, got %d %s", conflictPub.Code, conflictPub.Body.String())
	}

	// Attempting to assign locked dev1 in videowall returns 409 Conflict
	mixedWall.PlaylistID = pl.ID
	conflictVW := doJSON(t, h, http.MethodPost, "/api/v1/videowalls", token, mixedWall)
	if conflictVW.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict creating videowall with locked device, got %d %s", conflictVW.Code, conflictVW.Body.String())
	}

	// Unlock dev1 -> videowall creation succeeds AND dev1 manifest receives wall PlaylistID + wall aspect template!
	if res := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+dev1ID, token, map[string]any{
		"assignment_locked": false,
	}); res.Code != http.StatusOK {
		t.Fatalf("unlock failed: %d %s", res.Code, res.Body.String())
	}

	okVW := doJSON(t, h, http.MethodPost, "/api/v1/videowalls", token, mixedWall)
	if okVW.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created after unlocking device, got %d %s", okVW.Code, okVW.Body.String())
	}

	man2Rec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", dev1ID, dev1Priv, nil)
	if man2Rec.Code != http.StatusOK {
		t.Fatalf("manifest2 failed: %d %s", man2Rec.Code, man2Rec.Body.String())
	}
	var env2 protocol.SignedManifestEnvelope
	_ = json.Unmarshal(man2Rec.Body.Bytes(), &env2)
	raw2, _ := base64.StdEncoding.DecodeString(env2.ManifestBytesB64)
	var man2 protocol.Manifest
	_ = json.Unmarshal(raw2, &man2)
	if man2.VideowallTile == nil || man2.VideowallTile.TotalCanvasWidthMM != 1920 || man2.VideowallTile.TotalCanvasHeightMM != 1200 {
		t.Fatalf("expected mixed VideowallTile metadata on dev1 manifest, got %+v", man2.VideowallTile)
	}
	if len(man2.Template.Zones) != 1 || man2.Template.Zones[0].PlaylistID != pl.ID {
		t.Fatalf("expected wall playlist_id to override single-screen template, got zones=%+v", man2.Template.Zones)
	}
	if man2.Template.Width != 1920 || man2.Template.Height != 1200 {
		t.Fatalf("expected wall virtual template dimensions to match physical aspect (1920x1200), got %dx%d", man2.Template.Width, man2.Template.Height)
	}
}
