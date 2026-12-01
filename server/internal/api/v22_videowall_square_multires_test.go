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
)

func TestV22SquareAndMultiResolutionVideowallManifests(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	dev4K, dev4KPriv := pairTestDevice(t, h, token, wsModel.ServerID, "4K Display")
	devHD, devHDPriv := pairTestDevice(t, h, token, wsModel.ServerID, "HD Display")
	devSq, devSqPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Square Display")

	// Simulate real device resolution reports stored in Device.Resolution
	for _, pair := range []struct {
		id, res string
	}{
		{dev4K, "3840x2160"},
		{devHD, "1280x720"},
		{devSq, "1080x1080"},
	} {
		if res := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+pair.id, token, map[string]any{
			"resolution": pair.res,
		}); res.Code != http.StatusOK {
			t.Fatalf("patch resolution %s failed: %d %s", pair.id, res.Code, res.Body.String())
		}
	}

	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name":         "Multi-Res Sync Wall",
		"sync_enabled": true,
		"items": []protocol.PlaylistItemSpec{
			{
				ID:         "it-clk",
				Type:       "clock",
				DurationMs: 10000,
				Order:      0,
				ClockConfig: &protocol.ClockConfigSpec{
					Mode:     "digital",
					Timezone: "UTC",
				},
			},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	// Create mixed square + 4K + HD videowall
	wallPayload := videowall.WallLayout{
		Name:           "Mixed Resolution + Square Wall",
		Rows:           1,
		Cols:           3,
		ScreenWidthPx:  1920,
		ScreenHeightPx: 1080,
		ScreenWidthMM:  1210,
		ScreenHeightMM: 680,
		BezelLeftMM:    5,
		BezelRightMM:   5,
		BezelTopMM:     5,
		BezelBottomMM:  5,
		PlaylistID:     pl.ID,
		Tiles: []videowall.WallTilePlacement{
			{
				ID:          "t-4k",
				DeviceID:    dev4K,
				Row:         0,
				Col:         0,
				Orientation: "landscape",
				XMM:         0,
				YMM:         0,
				WidthMM:     1210,
				HeightMM:    680,
				WidthPx:     3840,
				HeightPx:    2160,
			},
			{
				ID:          "t-hd",
				DeviceID:    devHD,
				Row:         0,
				Col:         1,
				Orientation: "landscape",
				XMM:         1220,
				YMM:         0,
				WidthMM:     1210,
				HeightMM:    680,
				WidthPx:     1280,
				HeightPx:    720,
			},
			{
				ID:          "t-sq",
				DeviceID:    devSq,
				Row:         0,
				Col:         2,
				Orientation: "square",
				XMM:         2440,
				YMM:         0,
				WidthMM:     680,
				HeightMM:    680,
				WidthPx:     1080,
				HeightPx:    1080,
			},
		},
	}

	vwRec := doJSON(t, h, http.MethodPost, "/api/v1/videowalls", token, wallPayload)
	if vwRec.Code != http.StatusCreated {
		t.Fatalf("create videowall failed: %d %s", vwRec.Code, vwRec.Body.String())
	}

	fetchManifest := func(devID string, priv []byte) protocol.Manifest {
		rec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, priv, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("manifest for %s failed: %d %s", devID, rec.Code, rec.Body.String())
		}
		var env protocol.SignedManifestEnvelope
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		raw, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
		var man protocol.Manifest
		_ = json.Unmarshal(raw, &man)
		return man
	}

	m4K := fetchManifest(dev4K, dev4KPriv)
	mHD := fetchManifest(devHD, devHDPriv)
	mSq := fetchManifest(devSq, devSqPriv)

	if m4K.VideowallTile == nil || mHD.VideowallTile == nil || mSq.VideowallTile == nil {
		t.Fatalf("expected VideowallTile in all 3 manifests")
	}
	if m4K.VideowallTile.TileWidthPx != 3840 || mHD.VideowallTile.TileWidthPx != 1280 || mSq.VideowallTile.TileWidthPx != 1080 {
		t.Fatalf("unexpected tile px specs: 4k=%d hd=%d sq=%d",
			m4K.VideowallTile.TileWidthPx, mHD.VideowallTile.TileWidthPx, mSq.VideowallTile.TileWidthPx)
	}
	if mSq.VideowallTile.Orientation != "square" || mSq.VideowallTile.TileWidthMM != 680 || mSq.VideowallTile.TileHeightMM != 680 {
		t.Fatalf("expected square 680x680mm spec, got %+v", mSq.VideowallTile)
	}
	// Total W = 2440 + 680 = 3120mm, Total H = 680mm; virtual template aspect must match 3120/680 across all 3 screens
	if m4K.Template.Width != mSq.Template.Width || m4K.Template.Height != mSq.Template.Height {
		t.Fatalf("expected identical master wall template on all screens, got %dx%d vs %dx%d",
			m4K.Template.Width, m4K.Template.Height, mSq.Template.Width, mSq.Template.Height)
	}
	expectedH := math.Round(1920.0 * (680.0 / 3120.0))
	if math.Abs(float64(mSq.Template.Height)-expectedH) > 2 {
		t.Fatalf("expected wall template height ~%.0f, got %d", expectedH, mSq.Template.Height)
	}
}
