package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func uploadMultipartMedia(t *testing.T, h http.Handler, token, filename string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(content)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/media", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func doDeviceSignedURL(t *testing.T, h http.Handler, method, rawURL, deviceID string, priv ed25519.PrivateKey) *httptest.ResponseRecorder {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, rawURL, nil)
	ts := time.Now().Unix()
	sig := wscrypto.SignDeviceRequest(priv, method, parsed.Path, ts, nil)
	req.Header.Set("X-Device-ID", deviceID)
	req.Header.Set("X-Device-Timestamp", strconvFormat(ts))
	req.Header.Set("X-Device-Signature", sig)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestV222LifecycleSmartPlaylistsAndMultiOutputs(t *testing.T) {
	h, repo, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	ctx := context.Background()

	// Seed approved device with Ed25519 keypair
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devA := &db.Device{
		WorkspaceID:   wsModel.ID,
		Name:          "Milano Lobby",
		Hostname:      "milan-lobby-01",
		OSType:        "macos",
		Resolution:    "1920x1080",
		AppVersion:    "2.22.0",
		PairingStatus: "approved",
		PubEd25519:    wscrypto.EncodeBase64(devPub),
		PubX25519:     wscrypto.EncodeBase64(xPub.Bytes()),
		Status:        "online",
	}
	if err := repo.UpsertPendingDevice(ctx, devA); err != nil {
		t.Fatalf("seed devA: %v", err)
	}

	devBPub, _, _ := wscrypto.GenerateEd25519KeyPair()
	_, bxPub, _ := wscrypto.GenerateX25519KeyPair()
	devB := &db.Device{
		WorkspaceID:   wsModel.ID,
		Name:          "Roma Warehouse",
		Hostname:      "roma-wh-01",
		OSType:        "linux",
		Resolution:    "1920x1080",
		AppVersion:    "2.22.0",
		PairingStatus: "approved",
		PubEd25519:    wscrypto.EncodeBase64(devBPub),
		PubX25519:     wscrypto.EncodeBase64(bxPub.Bytes()),
		Status:        "online",
	}
	if err := repo.UpsertPendingDevice(ctx, devB); err != nil {
		t.Fatalf("seed devB: %v", err)
	}

	// 1. Tag devices via PATCH /api/v1/devices/{id}
	patchA := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devA.ID, token, map[string]any{
		"tags": []string{"location:milano", "zone:lobby", "promo"},
	})
	if patchA.Code != http.StatusOK {
		t.Fatalf("patch devA tags failed: %d %s", patchA.Code, patchA.Body.String())
	}
	patchB := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devB.ID, token, map[string]any{
		"tags": []string{"location:roma", "zone:magazzino"},
	})
	if patchB.Code != http.StatusOK {
		t.Fatalf("patch devB tags failed: %d %s", patchB.Code, patchB.Body.String())
	}

	// 2. Preview tag expressions on devices & syntax validation error
	prevBad := doJSON(t, h, http.MethodPost, "/api/v1/tags/preview", token, map[string]any{
		"expr":   "(location:milano AND",
		"entity": "devices",
	})
	if prevBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid expr, got %d", prevBad.Code)
	}
	prevOk := doJSON(t, h, http.MethodPost, "/api/v1/tags/preview", token, map[string]any{
		"expr":   "location:milano AND NOT zone:magazzino",
		"entity": "devices",
	})
	if prevOk.Code != http.StatusOK {
		t.Fatalf("expected 200 on tag preview, got %d %s", prevOk.Code, prevOk.Body.String())
	}
	var prevRes struct {
		MatchedCount int      `json:"matched_count"`
		MatchedIDs   []string `json:"matched_ids"`
	}
	_ = json.Unmarshal(prevOk.Body.Bytes(), &prevRes)
	if prevRes.MatchedCount != 1 || prevRes.MatchedIDs[0] != devA.ID {
		t.Fatalf("unexpected tag preview match: %+v", prevRes)
	}

	// 3. Upload media with lifecycle windows & test inverted validation
	badUpload := uploadMultipartMedia(t, h, token, "bad.jpg", []byte("fakeimg"), map[string]string{
		"valid_from": "2027-01-10T00:00:00Z",
		"expires_at": "2027-01-01T00:00:00Z",
	})
	if badUpload.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on inverted lifecycle dates, got %d", badUpload.Code)
	}

	validFrom := time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339)
	expiresAt := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	up1 := uploadMultipartMedia(t, h, token, "zeta-promo.jpg", []byte("\xff\xd8\xff\xe0img1"), map[string]string{
		"tags":         "promo,retail",
		"valid_from":   validFrom,
		"expires_at":   expiresAt,
		"auto_archive": "1",
	})
	if up1.Code != http.StatusCreated {
		t.Fatalf("upload 1 failed: %d %s", up1.Code, up1.Body.String())
	}
	var asset1 db.MediaAsset
	_ = json.Unmarshal(up1.Body.Bytes(), &asset1)
	if !asset1.AutoArchive || asset1.ValidFrom == "" || asset1.ExpiresAt == "" {
		t.Fatalf("expected lifecycle fields persisted, got %+v", asset1)
	}

	up2 := uploadMultipartMedia(t, h, token, "alpha-promo.jpg", []byte("\xff\xd8\xff\xe0img2"), map[string]string{
		"tags": "promo,holiday",
	})
	if up2.Code != http.StatusCreated {
		t.Fatalf("upload 2 failed: %d %s", up2.Code, up2.Body.String())
	}
	var asset2 db.MediaAsset
	_ = json.Unmarshal(up2.Body.Bytes(), &asset2)

	upArchived := uploadMultipartMedia(t, h, token, "excluded-archived.jpg", []byte("\xff\xd8\xff\xe0img3"), map[string]string{
		"tags": "promo,archived_tag",
	})
	if upArchived.Code != http.StatusCreated {
		t.Fatalf("upload 3 failed: %d", upArchived.Code)
	}
	var assetArch db.MediaAsset
	_ = json.Unmarshal(upArchived.Body.Bytes(), &assetArch)

	// Archive assetArch manually via PATCH /api/v1/media/{id}
	archRec := doJSON(t, h, http.MethodPatch, "/api/v1/media/"+assetArch.ID, token, map[string]any{
		"archived_at": time.Now().UTC().Format(time.RFC3339),
	})
	if archRec.Code != http.StatusOK {
		t.Fatalf("archive PUT failed: %d %s", archRec.Code, archRec.Body.String())
	}
	listActive := doJSON(t, h, http.MethodGet, "/api/v1/media", token, nil)
	var activeAssets []db.MediaAsset
	_ = json.Unmarshal(listActive.Body.Bytes(), &activeAssets)
	if len(activeAssets) != 2 {
		t.Fatalf("expected 2 active media assets, got %d", len(activeAssets))
	}
	listAll := doJSON(t, h, http.MethodGet, "/api/v1/media?include_archived=1", token, nil)
	var allAssets []db.MediaAsset
	_ = json.Unmarshal(listAll.Body.Bytes(), &allAssets)
	if len(allAssets) != 3 {
		t.Fatalf("expected 3 media assets with include_archived=1, got %d", len(allAssets))
	}

	// 4. Smart Playlist creation + sorting by filename ("alpha" before "zeta")
	badPl := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name":       "Bad Smart",
		"smart_rule": "promo AND (",
	})
	if badPl.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid smart_rule, got %d", badPl.Code)
	}
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name":       "Promo Smart Feed",
		"smart_rule": "promo && !archived_tag",
		"smart_sort": "name",
		"items":      []any{},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create smart playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var smartPl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &smartPl)
	if len(smartPl.Items) != 2 || smartPl.Items[0].MediaID != asset2.ID || smartPl.Items[1].MediaID != asset1.ID {
		t.Fatalf("expected alpha then zeta in smart playlist, got %+v", smartPl.Items)
	}

	// Create two templates: main (smart playlist) & secondary output template
	tplMainRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name":   "Main Smart Template",
		"width":  1920,
		"height": 1080,
		"zones": []map[string]any{
			{"id": "z-main", "name": "Main", "x": 0, "y": 0, "w": 1, "h": 1, "z_index": 1, "playlist_id": smartPl.ID},
		},
	})
	if tplMainRec.Code != http.StatusCreated {
		t.Fatalf("create tplMain failed: %d", tplMainRec.Code)
	}
	var tplMain db.Template
	_ = json.Unmarshal(tplMainRec.Body.Bytes(), &tplMain)

	tplHdmi2Rec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name":   "HDMI-2 Portrait Menu",
		"width":  1080,
		"height": 1920,
		"zones": []map[string]any{
			{
				"id":     "z-menu",
				"name":   "Menu",
				"x":      0,
				"y":      0,
				"w":      1,
				"h":      1,
				"z_index": 1,
				"fixed_item": map[string]any{
					"id":          "fx-1",
					"type":        "image",
					"media_id":    asset1.ID,
					"duration_ms": 8000,
				},
			},
		},
	})
	if tplHdmi2Rec.Code != http.StatusCreated {
		t.Fatalf("create tplHdmi2 failed: %d", tplHdmi2Rec.Code)
	}
	var tplHdmi2 db.Template
	_ = json.Unmarshal(tplHdmi2Rec.Body.Bytes(), &tplHdmi2)

	// 5. Publish Main Template via target_tag_expr (only devA matches!)
	pubRec := doJSON(t, h, http.MethodPost, "/api/v1/publish", token, map[string]any{
		"template_id":     tplMain.ID,
		"target_tag_expr": "location:milano && promo",
	})
	if pubRec.Code != http.StatusOK {
		t.Fatalf("publish by tag failed: %d %s", pubRec.Code, pubRec.Body.String())
	}
	gotA, _ := repo.GetDevice(ctx, devA.ID)
	gotB, _ := repo.GetDevice(ctx, devB.ID)
	if gotA.TemplateID != tplMain.ID || gotB.TemplateID != "" {
		t.Fatalf("expected only devA published with tplMain, got A=%q B=%q", gotA.TemplateID, gotB.TemplateID)
	}

	// 6. Create matching and non-matching overrides by target_tag_expr
	nowUTC := time.Now().UTC()
	ovMatch := doJSON(t, h, http.MethodPost, "/api/v1/overrides", token, map[string]any{
		"name":            "Milano Flash Banner",
		"zone_id":         "z-main",
		"target_tag_expr": "location:milano",
		"media_id":        asset1.ID,
		"media_type":      "image",
		"start_time_utc":  nowUTC.Add(-time.Minute).Format(time.RFC3339),
		"end_time_utc":    nowUTC.Add(time.Hour).Format(time.RFC3339),
		"priority":        3,
		"enabled":         true,
	})
	if ovMatch.Code != http.StatusCreated {
		t.Fatalf("create matching override failed: %d %s", ovMatch.Code, ovMatch.Body.String())
	}
	ovOther := doJSON(t, h, http.MethodPost, "/api/v1/overrides", token, map[string]any{
		"name":            "Roma Only Banner",
		"zone_id":         "z-main",
		"target_tag_expr": "location:roma",
		"media_id":        asset2.ID,
		"media_type":      "image",
		"start_time_utc":  nowUTC.Add(-time.Minute).Format(time.RFC3339),
		"end_time_utc":    nowUTC.Add(time.Hour).Format(time.RFC3339),
		"priority":        3,
		"enabled":         true,
	})
	if ovOther.Code != http.StatusCreated {
		t.Fatalf("create other override failed: %d", ovOther.Code)
	}

	// 7. Multi-Output CRUD on devA
	outRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devA.ID+"/outputs", token, map[string]any{
		"output_port": "HDMI-2",
		"name":        "Menu Totem Right",
		"template_id": tplHdmi2.ID,
		"resolution":  "1080x1920",
		"orientation": "portrait",
		"x_offset":    1920,
		"y_offset":    0,
		"enabled":     true,
	})
	if outRec.Code != http.StatusOK {
		t.Fatalf("upsert output failed: %d %s", outRec.Code, outRec.Body.String())
	}
	var savedOut db.DisplayOutput
	_ = json.Unmarshal(outRec.Body.Bytes(), &savedOut)

	// 8. Fetch default manifest for devA: check smart playlist items, lifecycle AssetSpec, matching override only, display_outputs & extra_templates
	manRec := doDeviceSignedURL(t, h, http.MethodGet, "/api/v1/device/manifest", devA.ID, devPriv)
	if manRec.Code != http.StatusOK {
		t.Fatalf("device manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, decErr := wscrypto.DecodeBase64(env.ManifestBytesB64)
	if decErr != nil {
		t.Fatalf("decode manifest_bytes_b64: %v", decErr)
	}
	var man protocol.Manifest
	if uErr := json.Unmarshal(rawMan, &man); uErr != nil {
		t.Fatalf("unmarshal manifest: %v", uErr)
	}
	if man.Template.ID != tplMain.ID {
		t.Fatalf("expected default template %q, got %q", tplMain.ID, man.Template.ID)
	}
	if len(man.DisplayOutputs) != 1 || man.DisplayOutputs[0].OutputPort != "HDMI-2" {
		t.Fatalf("expected DisplayOutputs with HDMI-2, got %+v", man.DisplayOutputs)
	}
	if len(man.ExtraTemplates) != 1 || man.ExtraTemplates[0].ID != tplHdmi2.ID {
		t.Fatalf("expected HDMI-2 template preloaded in extra_templates, got %+v", man.ExtraTemplates)
	}
	if len(man.ZoneOverrides) != 1 || man.ZoneOverrides[0].Name != "Milano Flash Banner" {
		t.Fatalf("expected only matching tag override in manifest, got %+v", man.ZoneOverrides)
	}
	if len(man.Playlists) != 1 || len(man.Playlists[0].Items) != 2 {
		t.Fatalf("expected resolved smart playlist with 2 active items, got %+v", man.Playlists)
	}
	foundAsset1 := false
	for _, a := range man.Assets {
		if a.ID == asset1.ID && a.ValidFrom == asset1.ValidFrom && a.ExpiresAt == asset1.ExpiresAt {
			foundAsset1 = true
		}
	}
	if !foundAsset1 {
		t.Fatalf("expected asset1 lifecycle valid_from/expires_at in manifest assets, got %+v", man.Assets)
	}

	// 9. Fetch manifest for secondary output ?output=hdmi-2 (case-insensitive)
	manOutRec := doDeviceSignedURL(t, h, http.MethodGet, "/api/v1/device/manifest?output=hdmi-2", devA.ID, devPriv)
	if manOutRec.Code != http.StatusOK {
		t.Fatalf("device manifest ?output=hdmi-2 failed: %d %s", manOutRec.Code, manOutRec.Body.String())
	}
	var envOut protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manOutRec.Body.Bytes(), &envOut)
	rawManOut, _ := wscrypto.DecodeBase64(envOut.ManifestBytesB64)
	var manOut protocol.Manifest
	_ = json.Unmarshal(rawManOut, &manOut)
	if manOut.Template.ID != tplHdmi2.ID {
		t.Fatalf("expected output manifest template %q, got %q", tplHdmi2.ID, manOut.Template.ID)
	}

	// 10. Delete output cleanly
	delOut := doJSON(t, h, http.MethodDelete, "/api/v1/devices/"+devA.ID+"/outputs/"+savedOut.ID, token, nil)
	if delOut.Code != http.StatusOK {
		t.Fatalf("delete output failed: %d %s", delOut.Code, delOut.Body.String())
	}
}
