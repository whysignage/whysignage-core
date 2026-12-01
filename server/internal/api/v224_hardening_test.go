package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func TestV224CompleteSpecAndAddendumHardening(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	// 1. RBAC ValidateZoneOwnership catches deletion & canonical JSON edits of owned zones
	ownedZones := []protocol.ZoneSpec{
		{ID: "z-locked", Name: "Locked", OwnerRoleID: "role-admin", X: 0, Y: 0, W: 1, H: 1},
		{ID: "z-free", Name: "Free", X: 0, Y: 0.8, W: 1, H: 0.2},
	}
	if err := rbac.ValidateZoneOwnership("role-editor", false, ownedZones, ownedZones[:1]); err != nil {
		t.Fatalf("unexpected error deleting unowned zone: %v", err)
	}
	if err := rbac.ValidateZoneOwnership("role-editor", false, ownedZones, ownedZones[1:]); err == nil {
		t.Fatal("expected ValidateZoneOwnership to reject deletion of role-admin owned zone")
	}
	mutatedZones := []protocol.ZoneSpec{
		{ID: "z-locked", Name: "Locked", OwnerRoleID: "role-admin", X: 0.1, Y: 0, W: 0.9, H: 1},
		ownedZones[1],
	}
	if err := rbac.ValidateZoneOwnership("role-editor", false, ownedZones, mutatedZones); err == nil {
		t.Fatal("expected ValidateZoneOwnership to reject geometry mutation of owned zone")
	}

	// 2. Per-user ui_mode, retention_days, failed login audit log & date/actor/offset audit filtering
	badLogin := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "admin@whysignage.com",
		"password": "wrong-password-123",
	})
	if badLogin.Code == http.StatusOK {
		t.Fatal("expected bad login to fail")
	}
	patchMe := doJSON(t, h, http.MethodPatch, "/api/v1/auth/me", adminToken, map[string]string{
		"ui_mode": "easy",
	})
	if patchMe.Code != http.StatusOK || !strings.Contains(patchMe.Body.String(), `"ui_mode":"easy"`) {
		t.Fatalf("PATCH /auth/me ui_mode failed: %d %s", patchMe.Code, patchMe.Body.String())
	}
	updWs := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", adminToken, map[string]any{
		"retention_days": 14,
	})
	if updWs.Code != http.StatusOK || !strings.Contains(updWs.Body.String(), `"retention_days":14`) {
		t.Fatalf("PATCH /workspace retention_days failed: %d %s", updWs.Code, updWs.Body.String())
	}
	today := time.Now().UTC().Format("2006-01-02")
	auditRec := doJSON(t, h, http.MethodGet, "/api/v1/audit-logs?action=AUTH_LOGIN_FAILED&from="+today+"&to="+today+"&limit=10&offset=0", adminToken, nil)
	if auditRec.Code != http.StatusOK || !strings.Contains(auditRec.Body.String(), "AUTH_LOGIN_FAILED") {
		t.Fatalf("expected AUTH_LOGIN_FAILED in filtered audit logs: %d %s", auditRec.Code, auditRec.Body.String())
	}

	// 3. Registry verify rejects untrusted self-signed envelope & OIDC/SAML strict hardening
	_, untrustedPriv, _ := wscrypto.GenerateEd25519KeyPair()
	signedEnv, err := plugin.SignRegistry(plugin.RegistryDocument{Version: 1}, untrustedPriv)
	if err != nil {
		t.Fatalf("SignRegistry: %v", err)
	}
	verReg := doJSON(t, h, http.MethodPost, "/api/v1/plugins/registry/verify", adminToken, signedEnv)
	if verReg.Code == http.StatusOK {
		t.Fatalf("expected untrusted self-signed registry verify to be rejected, got 200")
	}

	// 4. Unanimous multi-reviewer approval quick-link lock
	appr := &db.ApprovalRequest{
		WorkspaceID:       wsModel.ID,
		ResourceType:      "playlist",
		ResourceID:        "pl-test-1",
		Policy:            "unanimous",
		RequiredApprovals: 2,
		Status:            "pending_approval",
	}
	if err := repo.CreateApprovalRequest(ctx, appr); err != nil {
		t.Fatalf("CreateApprovalRequest: %v", err)
	}
	qlRec := doJSON(t, h, http.MethodGet, "/api/v1/approvals/"+appr.ID+"/quick-link", adminToken, nil)
	if qlRec.Code != http.StatusOK {
		t.Fatalf("quick-link failed: %d %s", qlRec.Code, qlRec.Body.String())
	}
	var qlOut struct {
		ReviewURL string `json:"review_url"`
	}
	_ = json.Unmarshal(qlRec.Body.Bytes(), &qlOut)
	parsedQL, _ := url.Parse(qlOut.ReviewURL)
	tok := parsedQL.Query().Get("token")
	formBody := url.Values{"token": {tok}, "decision": {"approved"}, "reviewer_label": {"Quick"}}.Encode()
	qReq := httptest.NewRequest(http.MethodPost, "/approvals/quick/"+appr.ID, strings.NewReader(formBody))
	qReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	qRec := httptest.NewRecorder()
	h.ServeHTTP(qRec, qReq)
	if qRec.Code != http.StatusConflict && qRec.Code != http.StatusForbidden {
		t.Fatalf("expected 409/403 blocking unanimous quick approval, got %d %s", qRec.Code, qRec.Body.String())
	}

	// 5. DisplayOutput.PlaylistID + extended_videowall VideowallTileSpec + Media asset ImpressionURLs/NURL in manifest
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "MultiOut Display")
	imgPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 1}
	shaSumPNG := sha256.Sum256(imgPNG)
	shaPNG := hex.EncodeToString(shaSumPNG[:])
	assetDO := &db.MediaAsset{
		WorkspaceID:    wsModel.ID,
		Filename:       "wall-banner.png",
		MimeType:       "image/png",
		SizeBytes:      int64(len(imgPNG)),
		DurationMs:     8000,
		SHA256Hash:     shaPNG,
		ApprovalStatus: "approved",
		ImpressionURLs: []string{"https://trk.example.com/imp?id=1"},
		NURL:           "https://trk.example.com/win?id=1",
	}
	if err := repo.CreateMediaAsset(ctx, assetDO); err != nil {
		t.Fatalf("CreateMediaAsset: %v", err)
	}
	plDO := &db.Playlist{
		WorkspaceID:   wsModel.ID,
		Name:          "Wall Output Playlist",
		EpochAnchorMs: 1767225600000,
		Items: []protocol.PlaylistItemSpec{
			{ID: "i1", MediaID: assetDO.ID, Type: "image", DurationMs: 8000, Order: 0},
		},
	}
	_ = repo.SavePlaylist(ctx, plDO)
	outRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/outputs", adminToken, map[string]any{
		"output_port": "HDMI-1",
		"name":        "Right Tile",
		"mode":        "extended_videowall",
		"playlist_id": plDO.ID,
		"resolution":  "1920x1080",
		"x_offset":    1920,
		"y_offset":    0,
		"enabled":     true,
		"bezel_config": map[string]any{
			"total_canvas_width_px":  3840,
			"total_canvas_height_px": 1080,
			"bezel_left_mm":          12,
			"bezel_right_mm":         12,
			"bezel_top_mm":           10,
			"bezel_bottom_mm":        10,
		},
	})
	if outRec.Code != http.StatusCreated && outRec.Code != http.StatusOK {
		t.Fatalf("create DisplayOutput failed: %d %s", outRec.Code, outRec.Body.String())
	}

	tsNow := time.Now().Unix()
	mSig := wscrypto.SignDeviceRequest(devPriv, http.MethodGet, "/api/v1/device/manifest", tsNow, nil)
	mReq := httptest.NewRequest(http.MethodGet, "/api/v1/device/manifest?output=HDMI-1", nil)
	mReq.Header.Set("X-Device-ID", devID)
	mReq.Header.Set("X-Device-Timestamp", fmt.Sprintf("%d", tsNow))
	mReq.Header.Set("X-Device-Signature", mSig)
	mRec := httptest.NewRecorder()
	h.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("GET output manifest failed: %d %s", mRec.Code, mRec.Body.String())
	}
	var signedManifestEnv protocol.SignedManifestEnvelope
	_ = json.Unmarshal(mRec.Body.Bytes(), &signedManifestEnv)
	rawManifest, _ := wscrypto.DecodeBase64(signedManifestEnv.ManifestBytesB64)
	var manifest protocol.Manifest
	_ = json.Unmarshal(rawManifest, &manifest)
	if manifest.VideowallTile == nil || manifest.VideowallTile.CropW <= 0 || manifest.VideowallTile.CropX <= 0 {
		t.Fatalf("expected extended_videowall VideowallTile crop geometry, got %+v", manifest.VideowallTile)
	}
	if len(manifest.Assets) == 0 || len(manifest.Assets[0].ImpressionURLs) != 1 || manifest.Assets[0].NURL == "" {
		t.Fatalf("expected ImpressionURLs & NURL in manifest asset, got %+v", manifest.Assets)
	}

	// 6. Smart playlist approval_status & valid_from/expires_at filtering
	past := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	future := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	hRej := sha256.Sum256([]byte("rej"))
	_ = repo.CreateMediaAsset(ctx, &db.MediaAsset{
		WorkspaceID:    wsModel.ID,
		Filename:       "rejected.png",
		MimeType:       "image/png",
		SizeBytes:      10,
		DurationMs:     5000,
		SHA256Hash:     hex.EncodeToString(hRej[:]),
		Tags:           []string{"promo"},
		ApprovalStatus: "rejected",
	})
	hExp := sha256.Sum256([]byte("exp"))
	_ = repo.CreateMediaAsset(ctx, &db.MediaAsset{
		WorkspaceID:    wsModel.ID,
		Filename:       "expired.png",
		MimeType:       "image/png",
		SizeBytes:      10,
		DurationMs:     5000,
		SHA256Hash:     hex.EncodeToString(hExp[:]),
		Tags:           []string{"promo"},
		ExpiresAt:      past,
		ApprovalStatus: "approved",
	})
	hMp3 := sha256.Sum256([]byte("mp3"))
	okAudio := &db.MediaAsset{
		WorkspaceID:    wsModel.ID,
		Filename:       "spot.mp3",
		MimeType:       "audio/mpeg",
		SizeBytes:      10,
		DurationMs:     5000,
		SHA256Hash:     hex.EncodeToString(hMp3[:]),
		Tags:           []string{"promo"},
		ValidFrom:      past,
		ExpiresAt:      future,
		ApprovalStatus: "approved",
	}
	_ = repo.CreateMediaAsset(ctx, okAudio)
	smartRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", adminToken, map[string]any{
		"name":       "Smart Filtered",
		"smart_rule": "promo",
	})
	if smartRec.Code != http.StatusCreated {
		t.Fatalf("create smart playlist failed: %d %s", smartRec.Code, smartRec.Body.String())
	}
	var smartPl db.Playlist
	_ = json.Unmarshal(smartRec.Body.Bytes(), &smartPl)
	if len(smartPl.Items) != 1 || smartPl.Items[0].MediaID != okAudio.ID || smartPl.Items[0].Type != "audio" {
		t.Fatalf("expected only active approved audio asset in smart playlist, got %+v", smartPl.Items)
	}

	// 7. Transcode ClaimTranscodeJob atomic lock & ResetStaleRunningTranscodeJobs
	job := &db.TranscodeJob{WorkspaceID: wsModel.ID, MediaID: assetDO.ID, TargetProfile: "1080p_h264", Status: "queued"}
	_ = repo.CreateTranscodeJob(ctx, job)
	c1, err1 := repo.ClaimTranscodeJob(ctx, job.ID)
	c2, err2 := repo.ClaimTranscodeJob(ctx, job.ID)
	if err1 != nil || err2 != nil || !c1 || c2 {
		t.Fatalf("expected atomic claim first=true second=false, got c1=%v c2=%v (%v, %v)", c1, c2, err1, err2)
	}
	resetN, rErr := repo.ResetStaleRunningTranscodeJobs(ctx)
	if rErr != nil || resetN < 1 {
		t.Fatalf("expected >=1 stale running job reset, got %d (%v)", resetN, rErr)
	}

	// 8. Official catalog plugin install creates WASM + Dashboard + Widget CAS assets + Prometheus metrics
	instRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]string{
		"plugin_id": "com.whysignage.wayfinder",
	})
	if instRec.Code != http.StatusCreated && instRec.Code != http.StatusOK {
		t.Fatalf("catalog install failed: %d %s", instRec.Code, instRec.Body.String())
	}
	uiRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/com.whysignage.wayfinder/assets/dashboard/index.html", adminToken, nil)
	if uiRec.Code != http.StatusOK || !strings.Contains(strings.ToLower(uiRec.Body.String()), "<html") {
		t.Fatalf("expected plugin dashboard HTML 200 OK, got %d %s", uiRec.Code, uiRec.Body.String())
	}
	widRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/com.whysignage.wayfinder/assets/widget/index.html", adminToken, nil)
	if widRec.Code != http.StatusOK || !strings.Contains(strings.ToLower(widRec.Body.String()), "<html") {
		t.Fatalf("expected plugin widget HTML 200 OK, got %d %s", widRec.Code, widRec.Body.String())
	}

	metRec := doJSON(t, h, http.MethodGet, "/metrics", adminToken, nil)
	if metRec.Code != http.StatusOK || !strings.Contains(metRec.Body.String(), "whysignage_go_goroutines") || !strings.Contains(metRec.Body.String(), "whysignage_ws_connections_active") {
		t.Fatalf("expected go_goroutines & ws_connections_active in /metrics, got %d %s", metRec.Code, metRec.Body.String())
	}
}
