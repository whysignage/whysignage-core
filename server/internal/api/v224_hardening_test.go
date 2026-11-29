package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/dooh"
	"github.com/whysignage/whysignage-core/pkg/enterprise"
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

	// License verification with explicit Ed25519 key vs wrong key
	licPub, licPriv, _ := wscrypto.GenerateEd25519KeyPair()
	wrongPub, _, _ := wscrypto.GenerateEd25519KeyPair()
	signedLic, err := enterprise.SignLicense(enterprise.LicenseClaims{
		LicenseID:    "lic-test-1",
		OrgName:      wsModel.Name,
		Tier:         "enterprise",
		MaxDevices:   50,
		ExpiresAtUTC: time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
	}, licPriv)
	if err != nil {
		t.Fatalf("SignLicense: %v", err)
	}
	if _, vErr := enterprise.VerifyLicense(signedLic, licPub, time.Now()); vErr != nil {
		t.Fatalf("VerifyLicense valid failed: %v", vErr)
	}
	if _, wErr := enterprise.VerifyLicense(signedLic, wrongPub, time.Now()); wErr == nil {
		t.Fatal("expected VerifyLicense to fail with untrusted pubkey")
	}

	// SAML SP-initiated login redirect + form-urlencoded ACS unsigned rejection + assertion replay guard
	idpPriv, _ := rsa.GenerateKey(rand.Reader, 2048)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test-idp"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	certDER, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &idpPriv.PublicKey, idpPriv)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	idpRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", adminToken, map[string]any{
		"name":    "Corporate SAML",
		"kind":    "saml",
		"enabled": true,
		"config": map[string]any{
			"sso_url":       "https://idp.example.com/sso",
			"entity_id":     "https://whysignage.local/saml",
			"x509_cert_pem": string(certPEM),
		},
	})
	if idpRec.Code != http.StatusCreated {
		t.Fatalf("create SAML provider failed: %d %s", idpRec.Code, idpRec.Body.String())
	}
	var samlProv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(idpRec.Body.Bytes(), &samlProv)

	loginReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/saml/"+samlProv.ID+"/login", nil)
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusFound || !strings.Contains(loginRec.Header().Get("Location"), "SAMLRequest=") {
		t.Fatalf("expected 302 SAMLRequest redirect, got %d %q", loginRec.Code, loginRec.Header().Get("Location"))
	}

	okFirst, _ := repo.ConsumeSAMLAssertion(ctx, "assert-unique-1", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	okSecond, _ := repo.ConsumeSAMLAssertion(ctx, "assert-unique-1", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	if !okFirst || okSecond {
		t.Fatalf("expected first ConsumeSAMLAssertion=true and replay=false, got first=%v second=%v", okFirst, okSecond)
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

	// 8. AuthWeb custom_header + ScriptSteps + reverse proxy subpath/POST + stripping X-Frame-Options/CSP
	var capturedHdr, capturedPath, capturedMethod, capturedBody string
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedHdr = r.Header.Get("X-Dash-Key")
		capturedPath = r.URL.Path
		capturedMethod = r.Method
		b, _ := io.ReadAll(r.Body)
		capturedBody = string(b)
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		_, _ = w.Write([]byte("proxied-ok"))
	}))
	defer upSrv.Close()

	awRec := doJSON(t, h, http.MethodPost, "/api/v1/auth-web-sources", adminToken, map[string]any{
		"name":       "BI Proxy",
		"target_url": upSrv.URL + "/dash",
		"auth_type":  "custom_header",
		"mode":       "proxy",
		"credentials": map[string]any{
			"header_name":  "X-Dash-Key",
			"header_value": "secret-hdr-99",
		},
		"script_steps": []map[string]any{
			{"action": "wait_selector", "selector": "#ready", "timeout_ms": 2000},
		},
		"enabled": true,
	})
	if awRec.Code != http.StatusCreated || !strings.Contains(awRec.Body.String(), `"wait_selector"`) {
		t.Fatalf("create auth web source failed: %d %s", awRec.Code, awRec.Body.String())
	}
	var aw db.AuthWebSource
	_ = json.Unmarshal(awRec.Body.Bytes(), &aw)

	pxPath := "/api/v1/device/auth-proxy/" + aw.ID + "/api/query?v=2"
	pxBody := []byte(`{"q":"sales"}`)
	tsPx := time.Now().Unix()
	pxSig := wscrypto.SignDeviceRequest(devPriv, http.MethodPost, "/api/v1/device/auth-proxy/"+aw.ID+"/api/query", tsPx, pxBody)
	pxReq := httptest.NewRequest(http.MethodPost, pxPath, bytes.NewReader(pxBody))
	pxReq.Header.Set("X-Device-ID", devID)
	pxReq.Header.Set("X-Device-Timestamp", fmt.Sprintf("%d", tsPx))
	pxReq.Header.Set("X-Device-Signature", pxSig)
	pxRec := httptest.NewRecorder()
	h.ServeHTTP(pxRec, pxReq)
	if pxRec.Code != http.StatusOK || pxRec.Body.String() != "proxied-ok" {
		t.Fatalf("device auth-proxy subpath POST failed: %d %s", pxRec.Code, pxRec.Body.String())
	}
	if capturedHdr != "secret-hdr-99" || capturedPath != "/dash/api/query" || capturedMethod != http.MethodPost || capturedBody != `{"q":"sales"}` {
		t.Fatalf("unexpected upstream request hdr=%q path=%q method=%q body=%q", capturedHdr, capturedPath, capturedMethod, capturedBody)
	}
	if pxRec.Header().Get("X-Frame-Options") != "" || strings.Contains(pxRec.Header().Get("Content-Security-Policy"), "frame-ancestors") {
		t.Fatalf("expected X-Frame-Options & frame-ancestors stripped, got XFO=%q CSP=%q", pxRec.Header().Get("X-Frame-Options"), pxRec.Header().Get("Content-Security-Policy"))
	}

	// 9. DOOH VAST <Wrapper>, Impression beacon, OpenRTB NURL & MinCPM, Date window + Backfill compile, CSV/PDF reports
	var impHits, winHits atomic.Int32
	var doohMux http.ServeMux
	doohSrv := httptest.NewServer(&doohMux)
	defer doohSrv.Close()
	doohMux.HandleFunc("/imp", func(w http.ResponseWriter, r *http.Request) { impHits.Add(1); w.WriteHeader(200) })
	doohMux.HandleFunc("/win", func(w http.ResponseWriter, r *http.Request) { winHits.Add(1); w.WriteHeader(200) })
	doohMux.HandleFunc("/wrapper.xml", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><VAST version="3.0"><Ad><Wrapper><VASTAdTagURI>` + doohSrv.URL + `/inline.xml</VASTAdTagURI><Impression>` + doohSrv.URL + `/imp</Impression></Wrapper></Ad></VAST>`))
	})
	doohMux.HandleFunc("/inline.xml", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><VAST version="3.0"><Ad><InLine><Creatives><Creative><Linear><Duration>00:00:10</Duration><MediaFiles><MediaFile type="image/png">` + doohSrv.URL + `/ad.png</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>`))
	})
	doohMux.HandleFunc("/ad.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(imgPNG)
	})
	doohMux.HandleFunc("/rtb-low", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"1","seatbid":[{"bid":[{"id":"b1","price":1.5,"adm":"<VAST version='3.0'><Ad><InLine><Creatives><Creative><Linear><MediaFiles><MediaFile type='image/png'>` + doohSrv.URL + `/ad.png</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>"}]}]}`))
	})
	doohMux.HandleFunc("/rtb-win", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"1","seatbid":[{"bid":[{"id":"b2","price":5.0,"nurl":"` + doohSrv.URL + `/win","adm":"<VAST version='3.0'><Ad><InLine><Creatives><Creative><Linear><MediaFiles><MediaFile type='image/png'>` + doohSrv.URL + `/ad.png</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>"}]}]}`))
	})

	vastBFRec := doJSON(t, h, http.MethodPost, "/api/v1/dooh/backfill", adminToken, map[string]any{
		"name": "Wrapper VAST", "protocol": "vast", "endpoint_url": doohSrv.URL + "/wrapper.xml", "enabled": true,
	})
	var vastBF db.DOOHBackfillSource
	_ = json.Unmarshal(vastBFRec.Body.Bytes(), &vastBF)
	fetchVAST := doJSON(t, h, http.MethodPost, "/api/v1/dooh/backfill/"+vastBF.ID+"/fetch", adminToken, nil)
	if fetchVAST.Code != http.StatusOK || !strings.Contains(fetchVAST.Body.String(), "impression_urls") {
		t.Fatalf("VAST Wrapper backfill fetch failed: %d %s", fetchVAST.Code, fetchVAST.Body.String())
	}

	lowRTBRec := doJSON(t, h, http.MethodPost, "/api/v1/dooh/backfill", adminToken, map[string]any{
		"name": "LowRTB", "protocol": "openrtb", "endpoint_url": doohSrv.URL + "/rtb-low", "min_cpm": 3.0, "enabled": true,
	})
	var lowRTB db.DOOHBackfillSource
	_ = json.Unmarshal(lowRTBRec.Body.Bytes(), &lowRTB)
	if res := doJSON(t, h, http.MethodPost, "/api/v1/dooh/backfill/"+lowRTB.ID+"/fetch", adminToken, nil); res.Code == http.StatusOK {
		t.Fatalf("expected MinCPM floor rejection, got 200")
	}

	winRTBRec := doJSON(t, h, http.MethodPost, "/api/v1/dooh/backfill", adminToken, map[string]any{
		"name": "WinRTB", "protocol": "openrtb", "endpoint_url": doohSrv.URL + "/rtb-win", "min_cpm": 3.0, "enabled": true,
	})
	var winRTB db.DOOHBackfillSource
	_ = json.Unmarshal(winRTBRec.Body.Bytes(), &winRTB)
	if res := doJSON(t, h, http.MethodPost, "/api/v1/dooh/backfill/"+winRTB.ID+"/fetch", adminToken, nil); res.Code != http.StatusOK {
		t.Fatalf("OpenRTB backfill fetch failed: %d %s", res.Code, res.Body.String())
	}
	time.Sleep(150 * time.Millisecond)
	if winHits.Load() < 1 {
		t.Fatalf("expected OpenRTB nurl win notice hit")
	}

	// Expired campaign excluded by StartDate/EndDate + unfilled slot filled by programmatic asset
	_ = doJSON(t, h, http.MethodPost, "/api/v1/dooh/campaigns", adminToken, map[string]any{
		"name": "Expired Camp", "advertiser_id": "adv-old", "share_percent": 50,
		"media_ids": []string{assetDO.ID}, "start_date": "2020-01-01", "end_date": "2020-02-01", "enabled": true,
	})
	_ = doJSON(t, h, http.MethodPost, "/api/v1/dooh/campaigns", adminToken, map[string]any{
		"name": "Active Camp", "advertiser_id": "adv-1", "share_percent": 50,
		"media_ids": []string{assetDO.ID}, "start_date": "2024-01-01", "end_date": "2099-12-31", "enabled": true,
	})
	compRec := doJSON(t, h, http.MethodPost, "/api/v1/dooh/compile", adminToken, map[string]any{"total_slots": 4})
	if compRec.Code != http.StatusOK {
		t.Fatalf("DOOH compile failed: %d %s", compRec.Code, compRec.Body.String())
	}
	var compOut struct {
		Items  []protocol.PlaylistItemSpec `json:"items"`
		Report dooh.SoVCompilationReport   `json:"report"`
	}
	_ = json.Unmarshal(compRec.Body.Bytes(), &compOut)
	if len(compOut.Items) != 4 || compOut.Report.UnfilledBackfillSlots != 0 {
		t.Fatalf("expected 4 slots filled via campaign + programmatic backfill, got items=%d unfilled=%d", len(compOut.Items), compOut.Report.UnfilledBackfillSlots)
	}

	// PoP beacon firing + CSV & PDF DOOH export
	var vastFetchObj struct{ Asset db.MediaAsset `json:"asset"` }
	_ = json.Unmarshal(fetchVAST.Body.Bytes(), &vastFetchObj)
	popPayload, _ := json.Marshal([]protocol.ProofOfPlayRecord{
		{MediaID: vastFetchObj.Asset.ID, ZoneID: "main", StartedAtUTC: time.Now().Add(-10 * time.Second).UTC().Format(time.RFC3339), EndedAtUTC: time.Now().UTC().Format(time.RFC3339), PlayedMs: 10000},
		{MediaID: assetDO.ID, ZoneID: "main", StartedAtUTC: time.Now().Add(-8 * time.Second).UTC().Format(time.RFC3339), EndedAtUTC: time.Now().UTC().Format(time.RFC3339), PlayedMs: 8000},
	})
	popReq := httptest.NewRequest(http.MethodPost, "/api/v1/device/proof-of-play", bytes.NewReader(popPayload))
	tsPoP := time.Now().Unix()
	popSig := wscrypto.SignDeviceRequest(devPriv, http.MethodPost, "/api/v1/device/proof-of-play", tsPoP, popPayload)
	popReq.Header.Set("X-Device-ID", devID)
	popReq.Header.Set("X-Device-Timestamp", fmt.Sprintf("%d", tsPoP))
	popReq.Header.Set("X-Device-Signature", popSig)
	popRec := httptest.NewRecorder()
	h.ServeHTTP(popRec, popReq)
	if popRec.Code != http.StatusAccepted {
		t.Fatalf("device PoP failed: %d %s", popRec.Code, popRec.Body.String())
	}
	time.Sleep(150 * time.Millisecond)
	if impHits.Load() < 1 {
		t.Fatalf("expected async VAST impression beacon fired on PoP")
	}

	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/dooh/reports?format=csv", adminToken, nil)
	if csvRec.Code != http.StatusOK || !strings.Contains(csvRec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(csvRec.Body.String(), "Active Camp") {
		t.Fatalf("expected DOOH CSV export, got %d %q", csvRec.Code, csvRec.Body.String())
	}
	pdfRec := doJSON(t, h, http.MethodGet, "/api/v1/dooh/reports?format=pdf", adminToken, nil)
	if pdfRec.Code != http.StatusOK || !strings.HasPrefix(pdfRec.Body.String(), "%PDF-1.4") {
		t.Fatalf("expected DOOH PDF export, got %d", pdfRec.Code)
	}

	// 10. Official catalog plugin install creates WASM + Dashboard + Widget CAS assets + Prometheus metrics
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
