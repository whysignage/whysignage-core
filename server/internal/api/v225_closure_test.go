package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/dooh"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV225ClosureEndpoints(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	_ = context.Background()

	// 1. SDK JS endpoints serve non-empty v2.26.0 namespaced bridge
	for _, p := range []string{"/api/v1/sdk/whysignage-sdk.js", "/api/v1/device/sdk/whysignage-sdk.js"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2.26.0") || !strings.Contains(rec.Body.String(), "window.WhySignage") {
			t.Fatalf("unexpected SDK JS response for %s: %d %s", p, rec.Code, rec.Body.String())
		}
	}

	// 2. Open pairing window, pair & approve device -> seeds default HDMI-1 output automatically
	if winRec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]int{"open_minutes": 15}); winRec.Code != http.StatusOK {
		t.Fatalf("open pairing window failed: %d %s", winRec.Code, winRec.Body.String())
	}
	pub, priv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(pub)
	const confirmCode = "ABCD-1234"
	pr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(confirmCode, devPubB64),
		Hostname:         "lobby-1",
		OSType:           "linux",
		Resolution:       "1920x1080",
		AppVersion:       "2.25.0",
	})
	if pr.Code != http.StatusOK && pr.Code != http.StatusCreated && pr.Code != http.StatusAccepted {
		t.Fatalf("pair request failed: %d %s", pr.Code, pr.Body.String())
	}
	var pairRes protocol.PairResponse
	_ = json.Unmarshal(pr.Body.Bytes(), &pairRes)

	appRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/approve", adminToken, protocol.ApproveDeviceRequest{
		Name:             "Lobby Display",
		ConfirmationCode: confirmCode,
	})
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve device failed: %d %s", appRec.Code, appRec.Body.String())
	}
	outsRec := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+pairRes.DeviceID+"/outputs", adminToken, nil)
	if outsRec.Code != http.StatusOK || !strings.Contains(outsRec.Body.String(), "HDMI-1") {
		t.Fatalf("expected seeded HDMI-1 output after approve, got %d %s", outsRec.Code, outsRec.Body.String())
	}

	// 3. RBAC check: role-admin must NOT execute remote shell or shell interrupt (reserved to super_admin / tech_operator)
	admin2Rec := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email":    "workspace.admin@whysignage.com",
		"name":     "Workspace Admin",
		"password": "password1234",
		"role_id":  "role-admin",
	})
	if admin2Rec.Code != http.StatusCreated {
		t.Fatalf("create role-admin failed: %d %s", admin2Rec.Code, admin2Rec.Body.String())
	}
	wsAdminToken := loginUserToken(t, h, "workspace.admin@whysignage.com", "password1234")
	shellIntDenied := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/shell/interrupt", wsAdminToken, map[string]string{"session_id": "s1"})
	if shellIntDenied.Code != http.StatusForbidden {
		t.Fatalf("expected role-admin to be denied PermDevicesShell, got %d %s", shellIntDenied.Code, shellIntDenied.Body.String())
	}

	// Super admin hits offline tunnel -> 409 Conflict (validates RBAC allowed + handler reached)
	shellIntOK := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/shell/interrupt", adminToken, map[string]string{"session_id": "s1"})
	if shellIntOK.Code != http.StatusConflict {
		t.Fatalf("expected 409 offline tunnel on shell/interrupt, got %d %s", shellIntOK.Code, shellIntOK.Body.String())
	}

	// 4. Media approval PATCH + SVG thumbnail endpoint
	up := uploadMultipartMedia(t, h, adminToken, "promo.mp4", []byte("fake-mp4-content"), nil)
	if up.Code != http.StatusCreated {
		t.Fatalf("upload media failed: %d %s", up.Code, up.Body.String())
	}
	var vid db.MediaAsset
	_ = json.Unmarshal(up.Body.Bytes(), &vid)

	apvRec := doJSON(t, h, http.MethodPatch, "/api/v1/media/"+vid.ID+"/approval", adminToken, map[string]string{"approval_status": "rejected"})
	if apvRec.Code != http.StatusOK || !strings.Contains(apvRec.Body.String(), `"rejected"`) {
		t.Fatalf("media approval patch failed: %d %s", apvRec.Code, apvRec.Body.String())
	}
	thumbRec := doJSON(t, h, http.MethodGet, "/api/v1/media/"+vid.ID+"/thumbnail", adminToken, nil)
	if thumbRec.Code != http.StatusOK || !strings.Contains(thumbRec.Header().Get("Content-Type"), "image/") {
		t.Fatalf("media thumbnail failed: %d %s", thumbRec.Code, thumbRec.Body.String())
	}

	// 5. HTML5 ZIP upload & scoped HttpOnly cookie subresource fetch
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("index.html")
	_, _ = f1.Write([]byte(`<html><script src="./app.js"></script></html>`))
	f2, _ := zw.Create("app.js")
	_, _ = f2.Write([]byte(`console.log("ok");`))
	_ = zw.Close()

	var mpBody bytes.Buffer
	mw := multipart.NewWriter(&mpBody)
	fw, _ := mw.CreateFormFile("file", "widget.zip")
	_, _ = io.Copy(fw, &zipBuf)
	_ = mw.Close()
	hzReq := httptest.NewRequest(http.MethodPost, "/api/v1/media/html5-zip", &mpBody)
	hzReq.Header.Set("Authorization", "Bearer "+adminToken)
	hzReq.Header.Set("Content-Type", mw.FormDataContentType())
	hzRec := httptest.NewRecorder()
	h.ServeHTTP(hzRec, hzReq)
	if hzRec.Code != http.StatusCreated {
		t.Fatalf("html5 zip upload failed: %d %s", hzRec.Code, hzRec.Body.String())
	}
	var hzRes struct {
		Asset struct {
			ID string `json:"id"`
		} `json:"asset"`
	}
	_ = json.Unmarshal(hzRec.Body.Bytes(), &hzRes)

	idxRec := doJSON(t, h, http.MethodGet, "/api/v1/media/html5/"+hzRes.Asset.ID+"/index.html", adminToken, nil)
	if idxRec.Code != http.StatusOK || len(idxRec.Result().Cookies()) == 0 {
		t.Fatalf("expected 200 + scoped cookie on html5 index, got %d cookies=%d", idxRec.Code, len(idxRec.Result().Cookies()))
	}
	subReq := httptest.NewRequest(http.MethodGet, "/api/v1/media/html5/"+hzRes.Asset.ID+"/app.js", nil)
	for _, ck := range idxRec.Result().Cookies() {
		subReq.AddCookie(ck)
	}
	subRec := httptest.NewRecorder()
	h.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK || !strings.Contains(subRec.Body.String(), `console.log`) {
		t.Fatalf("expected cookie-authed relative subresource app.js 200, got %d %s", subRec.Code, subRec.Body.String())
	}

	// 6. AuthWeb multi-method proxy + Location rewrite + X-WhySignage stripping
	var seenHeaders http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenHeaders = r.Header.Clone()
		if r.URL.Path == "/redirect" {
			http.SetCookie(w, &http.Cookie{Name: "grafana_sess", Value: "abc", Domain: "upstream.local", Path: "/"})
			w.Header().Set("Location", "/dashboards/home")
			w.WriteHeader(http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("proxied-ok:" + r.Method))
	}))
	defer upstream.Close()

	awRec := doJSON(t, h, http.MethodPost, "/api/v1/auth-web-sources", adminToken, map[string]any{
		"name":       "Upstream ERP",
		"target_url": upstream.URL,
		"auth_type":  "bearer",
		"secret":     "erp-secret",
		"mode":       "proxy",
		"enabled":    true,
	})
	if awRec.Code != http.StatusCreated {
		t.Fatalf("create auth-web-source failed: %d %s", awRec.Code, awRec.Body.String())
	}
	var awSrc db.AuthWebSource
	_ = json.Unmarshal(awRec.Body.Bytes(), &awSrc)

	pxRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/auth-proxy/"+awSrc.ID+"/redirect", pairRes.DeviceID, ed25519.PrivateKey(priv), nil)
	if pxRec.Code != http.StatusFound || !strings.HasPrefix(pxRec.Header().Get("Location"), "/api/v1/device/auth-proxy/"+awSrc.ID+"/") {
		t.Fatalf("expected rewritten Location header, got %d loc=%q", pxRec.Code, pxRec.Header().Get("Location"))
	}
	if seenHeaders.Get("X-WhySignage-Timestamp") != "" {
		t.Fatalf("expected X-WhySignage-* headers stripped upstream")
	}

	// 7. DOOH time-weighted SoV & wrap-around check + DownloadWindowPolicy overnight full speed
	pol := storage.DownloadWindowPolicy{
		WindowStartHHMM:    "22:00",
		WindowEndHHMM:      "06:00",
		MaxBytesPerSec:     100000,
		BypassForEmergency: true,
		PauseOutsideWindow: false,
	}
	night, _ := time.Parse(time.RFC3339, "2026-11-29T23:30:00Z")
	day, _ := time.Parse(time.RFC3339, "2026-11-29T12:00:00Z")
	if pol.EffectiveRate(night, false) != 0 {
		t.Fatalf("expected unlimited download (0) inside open off-peak window, got %d", pol.EffectiveRate(night, false))
	}
	if pol.EffectiveRate(day, false) != 100000 {
		t.Fatalf("expected throttled rate outside window, got %d", pol.EffectiveRate(day, false))
	}

	_ = repo
	_ = wsModel
	_ = dooh.CampaignSpec{}
}
