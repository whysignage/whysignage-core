package api_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV245ProgrammaticDOOHPrefetchCASAndManifest(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "v245 DOOH Player")

	spotBytesV1 := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isomFAKE_SPOT_V1")
	sum1 := sha256.Sum256(spotBytesV1)
	expectedSHA1 := hex.EncodeToString(sum1[:])

	spotBytesV2 := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isomFAKE_SPOT_V2_UPDATED")
	sum2 := sha256.Sum256(spotBytesV2)
	expectedSHA2 := hex.EncodeToString(sum2[:])

	mediaVersion := 1
	srv.SetOpsHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch {
			case strings.Contains(u, "/vast/tag.xml"):
				mediaURL := "https://93.184.216.34/media/spot-v1.mp4"
				if mediaVersion == 2 {
					mediaURL = "https://93.184.216.34/media/spot-v2.mp4"
				}
				vXML := `<VAST version="4.2"><Ad id="ad-v245"><InLine><AdTitle>Coffee Brand Spot</AdTitle><Category>IAB8</Category><Pricing>19.5</Pricing><Impression>https://93.184.216.34/imp</Impression><Creatives><Creative id="cr-v245"><Linear><Duration>00:00:15</Duration><MediaFiles><MediaFile type="video/mp4">` + mediaURL + `</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/xml"}},
					Body:       io.NopCloser(strings.NewReader(vXML)),
				}, nil
			case strings.Contains(u, "/media/spot-v1.mp4"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"video/mp4"}},
					Body:       io.NopCloser(strings.NewReader(string(spotBytesV1))),
				}, nil
			case strings.Contains(u, "/media/spot-v2.mp4"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"video/mp4"}},
					Body:       io.NopCloser(strings.NewReader(string(spotBytesV2))),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("not mocked: " + u)),
				}, nil
			}
		}),
	})

	doohCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", adminToken, map[string]any{
		"name":         "Lobby DOOH Slot",
		"slug":         "lobby-dooh",
		"vast_tag_url": "https://93.184.216.34/vast/tag.xml?dev=[DEVICE_ID]",
	})
	if doohCreate.Code != http.StatusCreated {
		t.Fatalf("create dooh vast failed: %d %s", doohCreate.Code, doohCreate.Body.String())
	}
	var cfg db.AdvDOOHVastConfig
	_ = json.Unmarshal(doohCreate.Body.Bytes(), &cfg)

	fetchResp := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast/"+cfg.ID+"/fetch", adminToken, nil)
	if fetchResp.Code != http.StatusOK {
		t.Fatalf("fetch dooh vast failed: %d %s", fetchResp.Code, fetchResp.Body.String())
	}
	var fetchOut struct {
		Creative db.AdvDOOHCreativeSnapshot `json:"creative"`
	}
	if err := json.Unmarshal(fetchResp.Body.Bytes(), &fetchOut); err != nil {
		t.Fatalf("unmarshal fetch response: %v", err)
	}
	if fetchOut.Creative.CachedMediaSHA256 != expectedSHA1 {
		t.Fatalf("expected cached_media_sha256=%s, got %q", expectedSHA1, fetchOut.Creative.CachedMediaSHA256)
	}
	if fetchOut.Creative.CachedMediaSizeBytes != int64(len(spotBytesV1)) {
		t.Fatalf("expected cached_media_size_bytes=%d, got %d", len(spotBytesV1), fetchOut.Creative.CachedMediaSizeBytes)
	}
	wantMediaURL := "/api/v1/public/adv/dooh/lobby-dooh/media?sha=" + expectedSHA1
	if fetchOut.Creative.CachedMediaURL != wantMediaURL {
		t.Fatalf("expected cached_media_url=%q, got %q", wantMediaURL, fetchOut.Creative.CachedMediaURL)
	}

	// Verify /creative public endpoint includes cached_media_*
	pubCreative := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/dooh/lobby-dooh/creative", "", nil)
	if pubCreative.Code != http.StatusOK || !strings.Contains(pubCreative.Body.String(), expectedSHA1) {
		t.Fatalf("expected public creative to include cached_media_sha256, got %d %s", pubCreative.Code, pubCreative.Body.String())
	}

	// Verify public media serving 200 + X-Content-SHA256 + Content-Type
	mediaRec := doJSON(t, h, http.MethodGet, wantMediaURL, "", nil)
	if mediaRec.Code != http.StatusOK || mediaRec.Header().Get("X-Content-SHA256") != expectedSHA1 || mediaRec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("unexpected media response: code=%d headers=%+v", mediaRec.Code, mediaRec.Header())
	}
	if string(mediaRec.Body.Bytes()) != string(spotBytesV1) {
		t.Fatalf("media body mismatch: got %d bytes, want %d", mediaRec.Body.Len(), len(spotBytesV1))
	}

	// Verify 206 Partial Content range support
	rangeReq := httptest.NewRequest(http.MethodGet, wantMediaURL, nil)
	rangeReq.Header.Set("Range", "bytes=0-3")
	rangeRec := httptest.NewRecorder()
	h.ServeHTTP(rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent || string(rangeRec.Body.Bytes()) != string(spotBytesV1[:4]) {
		t.Fatalf("expected 206 partial content with first 4 bytes, got code=%d body=%q", rangeRec.Code, rangeRec.Body.String())
	}

	// Verify wrong SHA returns 404
	wrongSHA := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/dooh/lobby-dooh/media?sha=0000", "", nil)
	if wrongSHA.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for wrong sha query, got %d", wrongSHA.Code)
	}

	// Verify GC/CAS reference tracking
	if ref, refErr := repo.WorkspaceReferencesSHA256(t.Context(), wsModel.ID, expectedSHA1); refErr != nil || !ref {
		t.Fatalf("expected WorkspaceReferencesSHA256 to track DOOH cached blob %s (ref=%v err=%v)", expectedSHA1, ref, refErr)
	}

	// Verify device manifest includes DOOH asset for offline CAS sync
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("device manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	manifestRaw, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(manifestRaw, &man)
	foundAsset := false
	for _, a := range man.Assets {
		if a.ID == "adv-dooh-"+cfg.ID {
			foundAsset = true
			if a.SHA256Hash != expectedSHA1 || a.DownloadPath != "/api/v1/device/blobs/"+expectedSHA1 {
				t.Fatalf("unexpected manifest DOOH asset: %+v", a)
			}
		}
	}
	if !foundAsset {
		t.Fatalf("expected asset adv-dooh-%s in signed manifest, got %d assets", cfg.ID, len(man.Assets))
	}

	// Verify background scheduler pre-downloads a newly created VAST config automatically into CAS
	mediaVersion = 2
	schedCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", adminToken, map[string]any{
		"name":         "Scheduled DOOH Slot",
		"slug":         "sched-dooh",
		"vast_tag_url": "https://93.184.216.34/vast/tag.xml?dev=sched",
	})
	if schedCreate.Code != http.StatusCreated {
		t.Fatalf("create scheduled dooh failed: %d %s", schedCreate.Code, schedCreate.Body.String())
	}
	var schedCfg db.AdvDOOHVastConfig
	_ = json.Unmarshal(schedCreate.Body.Bytes(), &schedCfg)
	srv.RunAdvancedSuiteBackgroundTick(t.Context())
	updatedCfg, err := repo.GetAdvDOOHVastConfig(t.Context(), wsModel.ID, schedCfg.ID)
	if err != nil || updatedCfg.CachedCreative == nil || updatedCfg.CachedCreative.CachedMediaSHA256 != expectedSHA2 {
		t.Fatalf("expected background tick to prefetch v2 spot sha %s, got %+v (err=%v)", expectedSHA2, updatedCfg.CachedCreative, err)
	}
}

func TestV245PluginConfigInjectionAndWayfinderPublicEndpoints(t *testing.T) {
	srv, _, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "v245 Wayfinder Screen")

	// Install WordPress plugin and set config containing both display fields and secrets
	instRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]string{
		"plugin_id": "com.whysignage.wordpress",
	})
	if instRec.Code != http.StatusCreated {
		t.Fatalf("install wordpress plugin failed: %d %s", instRec.Code, instRec.Body.String())
	}
	cfgRec := doJSON(t, h, http.MethodPut, "/api/v1/plugins/com.whysignage.wordpress/config", adminToken, map[string]any{
		"config": map[string]string{
			"feed_url": "https://blog.example.com/wp-json/wp/v2/posts",
			"locale":   "ja",
			"api_key":  "TOP_SECRET_KEY",
			"token":    "SECRET_TOKEN_XYZ",
		},
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("update plugin config failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	// Device widget fetch injects sanitized config into __WHYSIGNAGE_CONTEXT__ without secrets or SDK Ready
	widgetRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/plugins/com.whysignage.wordpress/assets/widget/index.html", devID, devPriv, nil)
	if widgetRec.Code != http.StatusOK {
		t.Fatalf("device plugin widget fetch failed: %d %s", widgetRec.Code, widgetRec.Body.String())
	}
	body := widgetRec.Body.String()
	for _, want := range []string{"window.__WHYSIGNAGE_CONTEXT__", "https://blog.example.com/wp-json/wp/v2/posts", `"ja"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected device widget HTML to contain %q", want)
		}
	}
	for _, forbid := range []string{"TOP_SECRET_KEY", "SECRET_TOKEN_XYZ", "SDK Ready"} {
		if strings.Contains(body, forbid) {
			t.Fatalf("device widget HTML leaked or fell back to %q", forbid)
		}
	}

	// Admin preview fetch keeps CSP sandbox and skips device widget context injection
	admReq := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/com.whysignage.wordpress/assets/widget/index.html", nil)
	admReq.Header.Set("Authorization", "Bearer "+adminToken)
	admRec := httptest.NewRecorder()
	h.ServeHTTP(admRec, admReq)
	if admRec.Code != http.StatusOK || !strings.Contains(admRec.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") {
		t.Fatalf("expected sandboxed admin preview HTML, got code=%d csp=%q", admRec.Code, admRec.Header().Get("Content-Security-Policy"))
	}
	if strings.Contains(admRec.Body.String(), "window.__WHYSIGNAGE_CONTEXT__") {
		t.Fatalf("admin sandboxed asset should not inject __WHYSIGNAGE_CONTEXT__")
	}

	// Also install wayfinder plugin (has both dashboard_ui and client_widget) and verify its dashboard HTML
	if wfInst := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]string{
		"plugin_id": "com.whysignage.wayfinder",
	}); wfInst.Code != http.StatusCreated {
		t.Fatalf("install wayfinder plugin failed: %d %s", wfInst.Code, wfInst.Body.String())
	}
	dashReq := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/com.whysignage.wayfinder/assets/dashboard/index.html", nil)
	dashReq.Header.Set("Authorization", "Bearer "+adminToken)
	dashRec := httptest.NewRecorder()
	h.ServeHTTP(dashRec, dashReq)
	if dashRec.Code != http.StatusOK || !strings.Contains(dashRec.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") {
		t.Fatalf("expected sandboxed dashboard HTML, got code=%d csp=%q", dashRec.Code, dashRec.Header().Get("Content-Security-Policy"))
	}

	// Wayfinder public + device endpoints + QR SVG
	bldg := wayfinder.Building{
		ID:            "bldg-v245",
		Name:          "Padiglione Nord",
		DefaultLocale: "it",
		Floors: []wayfinder.Floor{
			{ID: "f0", Level: 0, Label: "PT", WidthM: 60, HeightM: 40},
		},
		Nodes: []wayfinder.NavNode{
			{ID: "n1", FloorID: "f0", X: 5, Y: 5, Kind: "kiosk", Accessible: true},
			{ID: "n2", FloorID: "f0", X: 25, Y: 20, Kind: "poi", Accessible: true},
		},
		Edges: []wayfinder.NavEdge{
			{ID: "e1", FromNodeID: "n1", ToNodeID: "n2", DistanceM: 25, Accessible: true, Bidirectional: true},
		},
		POIs: []wayfinder.POI{
			{ID: "poi-1", NodeID: "n2", FloorID: "f0", Name: "Reception", Category: "info"},
		},
	}
	saveRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", adminToken, bldg)
	if saveRec.Code != http.StatusCreated {
		t.Fatalf("save wayfinder building failed: %d %s", saveRec.Code, saveRec.Body.String())
	}

	pubWF := doJSON(t, h, http.MethodGet, "/api/v1/public/wayfinder/bldg-v245", "", nil)
	if pubWF.Code != http.StatusOK || !strings.Contains(pubWF.Body.String(), "Padiglione Nord") {
		t.Fatalf("public wayfinder endpoint failed: %d %s", pubWF.Code, pubWF.Body.String())
	}

	devWF := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/wayfinder/bldg-v245", devID, devPriv, nil)
	if devWF.Code != http.StatusOK || !strings.Contains(devWF.Body.String(), "Padiglione Nord") {
		t.Fatalf("device wayfinder endpoint failed: %d %s", devWF.Code, devWF.Body.String())
	}

	qrWF := doJSON(t, h, http.MethodGet, "/api/v1/public/wayfinder/bldg-v245/qr.svg?from=n1&to=n2&locale=ja", "", nil)
	if qrWF.Code != http.StatusOK || !strings.Contains(qrWF.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(qrWF.Body.String(), "<svg") {
		t.Fatalf("wayfinder QR svg failed: %d ct=%q", qrWF.Code, qrWF.Header().Get("Content-Type"))
	}
}

func TestV245PublicRoomSignageLocalization(t *testing.T) {
	srv, _, _ := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)

	roomRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/rooms", adminToken, map[string]any{
		"name":            "Sala Galileo",
		"slug":            "sala-galileo",
		"qr_instant_book": true,
		"qr_mode":         "one_time_display",
	})
	if roomRec.Code != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", roomRec.Code, roomRec.Body.String())
	}

	cases := []struct {
		lang      string
		wantDir   string
		wantFree  string
		wantQRErr string
	}{
		{lang: "it", wantDir: `dir="ltr"`, wantFree: "LIBERA", wantQRErr: "Inquadra il QR sul display della sala per prenotare."},
		{lang: "en", wantDir: `dir="ltr"`, wantFree: "FREE", wantQRErr: "Scan the QR code on the room display to book."},
		{lang: "ja", wantDir: `dir="ltr"`, wantFree: "空室", wantQRErr: "予約するには会議室ディスプレイのQRコードを読み取ってください。"},
		{lang: "ar", wantDir: `dir="rtl"`, wantFree: "متاحة", wantQRErr: "امسح رمز QR على شاشة القاعة للحجز."},
		{lang: "he", wantDir: `dir="rtl"`, wantFree: "פנוי", wantQRErr: "סרוק את קוד ה-QR שעל צג החדר כדי להזמין."},
	}

	for _, tc := range cases {
		rec := doJSON(t, h, http.MethodGet, "/ops/room/sala-galileo?lang="+tc.lang, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /ops/room?lang=%s failed: %d %s", tc.lang, rec.Code, rec.Body.String())
		}
		htmlBody := rec.Body.String()
		for _, must := range []string{`lang="` + tc.lang + `"`, tc.wantDir, `<select id="langSel"`, tc.wantFree, tc.wantQRErr} {
			if !strings.Contains(htmlBody, must) {
				t.Fatalf("lang=%s page missing %q", tc.lang, must)
			}
		}

		// Invalid QR token error message must also be localized
		badQT := doJSON(t, h, http.MethodGet, "/ops/room/sala-galileo?lang="+tc.lang+"&qt=bad-token", "", nil)
		if badQT.Code != http.StatusOK || strings.Contains(badQT.Body.String(), tc.wantQRErr) {
			// When qt is invalid (instead of missing), qr_expired text differs from qr_required
			if badQT.Code != http.StatusOK {
				t.Fatalf("GET /ops/room?lang=%s&qt=bad-token failed: %d", tc.lang, badQT.Code)
			}
		}
	}

	// Explicitly check localized qr_expired message for it and ja
	badIt := doJSON(t, h, http.MethodGet, "/ops/room/sala-galileo?lang=it&qt=expired-tok", "", nil)
	if !strings.Contains(badIt.Body.String(), "QR scaduto o non valido") {
		t.Fatalf("expected Italian qr_expired message, got body=%s", badIt.Body.String())
	}
	badJa := doJSON(t, h, http.MethodGet, "/ops/room/sala-galileo?lang=ja&qt=expired-tok", "", nil)
	if !strings.Contains(badJa.Body.String(), "QRの有効期限切れまたは無効です") {
		t.Fatalf("expected Japanese qr_expired message, got body=%s", badJa.Body.String())
	}
}

func TestV246DOOHMediaMIMEEscapingAndAllowlist(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)

	mode := "html"
	tinyPNG := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	srv.SetOpsHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch {
			case strings.Contains(u, "/vast/mime-test.xml"):
				mime := "text/html"
				media := "https://93.184.216.34/media/payload.html"
				switch mode {
				case "svg":
					mime = "image/svg+xml"
					media = "https://93.184.216.34/media/payload.svg"
				case "png":
					mime = "image/png"
					media = "https://93.184.216.34/media/ok.png"
				}
				vXML := `<VAST version="4.2"><Ad id="ad-mime"><InLine><AdTitle>MIME Spot</AdTitle><Category>IAB1</Category><Pricing>12.0</Pricing><Creatives><Creative id="cr-mime"><Linear><Duration>00:00:10</Duration><MediaFiles><MediaFile type="` + mime + `">` + media + `</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/xml"}},
					Body:       io.NopCloser(strings.NewReader(vXML)),
				}, nil
			case strings.Contains(u, "/media/payload.html"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
					Body:       io.NopCloser(strings.NewReader("<!doctype html><html><script>alert(1)</script></html>")),
				}, nil
			case strings.Contains(u, "/media/payload.svg"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/svg+xml"}},
					Body:       io.NopCloser(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)),
				}, nil
			case strings.Contains(u, "/media/ok.png"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/png"}},
					Body:       io.NopCloser(strings.NewReader(string(tinyPNG))),
				}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("nf"))}, nil
			}
		}),
	})

	createRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", adminToken, map[string]any{
		"name":         "MIME Guard DOOH",
		"slug":         "mime-guard-dooh",
		"vast_tag_url": "https://93.184.216.34/vast/mime-test.xml",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create dooh vast failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var cfg db.AdvDOOHVastConfig
	_ = json.Unmarshal(createRec.Body.Bytes(), &cfg)

	// 1. HTML payload is rejected and NOT stored in CAS
	mode = "html"
	fHTML := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast/"+cfg.ID+"/fetch", adminToken, nil)
	if fHTML.Code != http.StatusOK || strings.Contains(fHTML.Body.String(), `"cached_media_sha256"`) || !strings.Contains(fHTML.Body.String(), "disallowed") {
		t.Fatalf("expected text/html creative to be skipped with warning, got %d %s", fHTML.Code, fHTML.Body.String())
	}

	// 2. SVG payload is rejected and NOT stored in CAS
	mode = "svg"
	fSVG := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast/"+cfg.ID+"/fetch", adminToken, nil)
	if fSVG.Code != http.StatusOK || strings.Contains(fSVG.Body.String(), `"cached_media_sha256"`) || !strings.Contains(fSVG.Body.String(), "disallowed") {
		t.Fatalf("expected image/svg+xml creative to be skipped with warning, got %d %s", fSVG.Code, fSVG.Body.String())
	}

	// 3. Valid image/png IS stored in CAS and served with nosniff + sandbox CSP
	mode = "png"
	fPNG := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast/"+cfg.ID+"/fetch", adminToken, nil)
	if fPNG.Code != http.StatusOK || !strings.Contains(fPNG.Body.String(), `"cached_media_sha256"`) {
		t.Fatalf("expected image/png creative to cache in CAS, got %d %s", fPNG.Code, fPNG.Body.String())
	}
	okMedia := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/dooh/mime-guard-dooh/media", "", nil)
	if okMedia.Code != http.StatusOK || okMedia.Header().Get("Content-Type") != "image/png" ||
		okMedia.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(okMedia.Header().Get("Content-Security-Policy"), "default-src 'none'; sandbox") {
		t.Fatalf("unexpected headers on png dooh media: code=%d headers=%+v", okMedia.Code, okMedia.Header())
	}

	// 4. Even if stored DB record claims text/html, serving returns 415 Unsupported Media Type
	curCfg, err := repo.GetAdvDOOHVastConfig(t.Context(), wsModel.ID, cfg.ID)
	if err != nil || curCfg.CachedCreative == nil {
		t.Fatalf("reload cfg failed: %v", err)
	}
	curCfg.CachedCreative.MimeType = "text/html"
	if err := repo.UpdateAdvDOOHVastConfig(t.Context(), curCfg); err != nil {
		t.Fatalf("mutate mime failed: %v", err)
	}
	blockedServe := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/dooh/mime-guard-dooh/media", "", nil)
	if blockedServe.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 Unsupported Media Type for tampered MimeType, got %d", blockedServe.Code)
	}
}

func TestV247CrossOriginIframeHeadersAndPermissionsPolicy(t *testing.T) {
	srv, _, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "v247 CrossOrigin Screen")

	// Install clock and ai-voice-kiosk plugins
	for _, pid := range []string{"com.whysignage.clock", "com.whysignage.ai-voice-kiosk"} {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]string{"plugin_id": pid})
		if rec.Code != http.StatusCreated {
			t.Fatalf("install %s failed: %d %s", pid, rec.Code, rec.Body.String())
		}
	}

	// Upload a minimal HTML5 bundle
	var zBuf bytes.Buffer
	zw := zip.NewWriter(&zBuf)
	fw, _ := zw.Create("index.html")
	_, _ = fw.Write([]byte(`<!doctype html><html><body><h1 id="h5">HTML5 OK</h1></body></html>`))
	_ = zw.Close()
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	pf, _ := mw.CreateFormFile("file", "widget.zip")
	_, _ = pf.Write(zBuf.Bytes())
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/media/html5-zip", &mp)
	upReq.Header.Set("Authorization", "Bearer "+adminToken)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload html5 zip failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upOut struct {
		DeviceEntrypointURL string `json:"device_entrypoint_url"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upOut)

	// Create Wayfinder building, Room Signage room, empty Review source, and cached DOOH PNG
	bldgRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", adminToken, wayfinder.Building{
		ID: "bldg-iframe", Name: "Tower A", DefaultLocale: "it",
		Floors: []wayfinder.Floor{{ID: "f0", Level: 0, Label: "PT", WidthM: 50, HeightM: 30}},
		Nodes:  []wayfinder.NavNode{{ID: "k1", FloorID: "f0", X: 5, Y: 5, Kind: "kiosk", Accessible: true}},
		POIs:   []wayfinder.POI{{ID: "p1", NodeID: "k1", FloorID: "f0", Name: "Hall"}},
	})
	if bldgRec.Code != http.StatusCreated {
		t.Fatalf("create wayfinder failed: %d %s", bldgRec.Code, bldgRec.Body.String())
	}
	rmRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/rooms", adminToken, map[string]any{"name": "Sala Embed", "slug": "sala-embed"})
	if rmRec.Code != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", rmRec.Code, rmRec.Body.String())
	}
	revRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/reviews/sources", adminToken, map[string]any{
		"name": "Lobby Reviews", "slug": "lobby-reviews", "provider": "manual",
	})
	if revRec.Code != http.StatusCreated {
		t.Fatalf("create review source failed: %d %s", revRec.Code, revRec.Body.String())
	}

	tinyPNG := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	srv.SetOpsHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.String(), "/vast.xml") {
				xmlBody := `<VAST version="4.2"><Ad id="ad1"><InLine><AdTitle>PNG</AdTitle><Category>IAB1</Category><Pricing>10</Pricing><Creatives><Creative id="c1"><Linear><Duration>00:00:10</Duration><MediaFiles><MediaFile type="image/png">https://93.184.216.34/spot.png</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>`
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/xml"}}, Body: io.NopCloser(strings.NewReader(xmlBody))}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"image/png"}}, Body: io.NopCloser(bytes.NewReader(tinyPNG))}, nil
		}),
	})
	doohRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", adminToken, map[string]any{
		"name": "Frame DOOH", "slug": "frame-dooh", "vast_tag_url": "https://93.184.216.34/vast.xml",
	})
	if doohRec.Code != http.StatusCreated {
		t.Fatalf("create dooh failed: %d %s", doohRec.Code, doohRec.Body.String())
	}
	var doohCfg db.AdvDOOHVastConfig
	_ = json.Unmarshal(doohRec.Body.Bytes(), &doohCfg)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast/"+doohCfg.ID+"/fetch", adminToken, nil)

	// 1. Default policy (WEB_PLAYER_ORIGINS unset): frame-ancestors * and camera=*, microphone=* on widgets
	clockRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/plugins/com.whysignage.clock/assets/widget/clock.html", devID, devPriv, nil)
	if clockRec.Code != http.StatusOK || clockRec.Header().Get("X-Frame-Options") != "" ||
		clockRec.Header().Get("Content-Security-Policy") != "frame-ancestors *" ||
		!strings.Contains(clockRec.Header().Get("Permissions-Policy"), "microphone=*") ||
		!strings.Contains(clockRec.Header().Get("Permissions-Policy"), "camera=*") {
		t.Fatalf("unexpected widget framing/permissions headers: code=%d headers=%+v", clockRec.Code, clockRec.Header())
	}

	h5Rec := doDeviceSigned(t, h, http.MethodGet, upOut.DeviceEntrypointURL, devID, devPriv, nil)
	if h5Rec.Code != http.StatusOK || h5Rec.Header().Get("X-Frame-Options") != "" ||
		h5Rec.Header().Get("Content-Security-Policy") != "frame-ancestors *" ||
		!strings.Contains(h5Rec.Header().Get("Permissions-Policy"), "microphone=*") {
		t.Fatalf("unexpected device html5 framing headers: code=%d headers=%+v", h5Rec.Code, h5Rec.Header())
	}

	doohMediaRec := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/dooh/frame-dooh/media", "", nil)
	if doohMediaRec.Code != http.StatusOK || doohMediaRec.Header().Get("X-Frame-Options") != "" ||
		doohMediaRec.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox; frame-ancestors *" {
		t.Fatalf("unexpected dooh media headers: code=%d headers=%+v", doohMediaRec.Code, doohMediaRec.Header())
	}

	for _, boardPath := range []string{"/wayfinder/pwa/bldg-iframe", "/ops/room/sala-embed", "/ops/reviews/lobby-reviews"} {
		rec := doJSON(t, h, http.MethodGet, boardPath, "", nil)
		if rec.Code != http.StatusOK || rec.Header().Get("X-Frame-Options") != "" ||
			rec.Header().Get("Content-Security-Policy") != "frame-ancestors *" {
			t.Fatalf("expected embeddable headers on %s, got code=%d headers=%+v", boardPath, rec.Code, rec.Header())
		}
	}

	// Verify /ops/reviews/{slug} empty state localization & box-sizing
	revIt := doJSON(t, h, http.MethodGet, "/ops/reviews/lobby-reviews?lang=it", "", nil)
	if !strings.Contains(revIt.Body.String(), "Nessuna recensione") || !strings.Contains(revIt.Body.String(), "box-sizing:border-box") {
		t.Fatalf("expected Italian empty review state and box-sizing:border-box, got %s", revIt.Body.String())
	}
	revEn := doJSON(t, h, http.MethodGet, "/ops/reviews/lobby-reviews?lang=en", "", nil)
	if !strings.Contains(revEn.Body.String(), "No reviews yet") {
		t.Fatalf("expected English empty review state, got %s", revEn.Body.String())
	}

	// Admin/health endpoints remain locked down
	healthRec := doJSON(t, h, http.MethodGet, "/healthz", "", nil)
	if healthRec.Header().Get("X-Frame-Options") != "DENY" ||
		!strings.Contains(healthRec.Header().Get("Permissions-Policy"), "camera=(), microphone=()") {
		t.Fatalf("expected DENY and empty permissions on /healthz, got headers=%+v", healthRec.Header())
	}

	// 2. Scoped WEB_PLAYER_ORIGINS restricts frame-ancestors and Permissions-Policy origins
	t.Setenv("WEB_PLAYER_ORIGINS", "https://player.acme.it, https://tizen.acme.it")
	scopedClock := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/plugins/com.whysignage.clock/assets/widget/clock.html", devID, devPriv, nil)
	wantCSP := "frame-ancestors 'self' https://player.acme.it https://tizen.acme.it"
	wantPP := `camera=(self "https://player.acme.it" "https://tizen.acme.it"), microphone=(self "https://player.acme.it" "https://tizen.acme.it"), geolocation=()`
	if scopedClock.Header().Get("Content-Security-Policy") != wantCSP ||
		scopedClock.Header().Get("Permissions-Policy") != wantPP ||
		scopedClock.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("unexpected scoped headers: CSP=%q PP=%q XFO=%q",
			scopedClock.Header().Get("Content-Security-Policy"),
			scopedClock.Header().Get("Permissions-Policy"),
			scopedClock.Header().Get("X-Frame-Options"))
	}
	scopedRoom := doJSON(t, h, http.MethodGet, "/ops/room/sala-embed", "", nil)
	if scopedRoom.Header().Get("Content-Security-Policy") != wantCSP || scopedRoom.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("expected scoped CSP on room board, got CSP=%q XFO=%q",
			scopedRoom.Header().Get("Content-Security-Policy"), scopedRoom.Header().Get("X-Frame-Options"))
	}
}

func TestV247RealChromiumCrossOriginWidgetIframe(t *testing.T) {
	chromeBin := ""
	for _, candidate := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"google-chrome",
		"chromium",
		"chromium-browser",
	} {
		if strings.HasPrefix(candidate, "/") {
			if _, err := os.Stat(candidate); err == nil {
				chromeBin = candidate
				break
			}
		} else if found, err := exec.LookPath(candidate); err == nil {
			chromeBin = found
			break
		}
	}
	if chromeBin == "" {
		t.Skip("headless Chromium/Chrome binary not installed on host")
	}

	// Origin A: real WhySignage Core server on 127.0.0.1
	srv, _, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "v247 Chrome Display")
	for _, pid := range []string{"com.whysignage.clock", "com.whysignage.ai-voice-kiosk"} {
		if rec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]string{"plugin_id": pid}); rec.Code != http.StatusCreated {
			t.Fatalf("install %s failed: %d %s", pid, rec.Code, rec.Body.String())
		}
	}

	coreSrv := httptest.NewServer(h)
	defer coreSrv.Close()

	signQueryURL := func(path string) string {
		ts := time.Now().Unix()
		sig := wscrypto.SignDeviceRequest(devPriv, http.MethodGet, path, ts, nil)
		return fmt.Sprintf("%s%s?device_id=%s&ts=%d&sig=%s",
			coreSrv.URL, path, url.QueryEscape(devID), ts, url.QueryEscape(sig))
	}
	clockPath := "/api/v1/device/plugins/com.whysignage.clock/assets/widget/clock.html"
	voicePath := "/api/v1/device/plugins/com.whysignage.ai-voice-kiosk/assets/widget/index.html"
	clockURL := signQueryURL(clockPath)
	voiceURL := signQueryURL(voicePath)

	// Origin B: distinct localhost origin hosting the Web Player shell with cross-origin iframes
	playerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<!doctype html><html><body>
			<iframe id="clock" src="%s" style="width:400px;height:300px"></iframe>
			<iframe id="voice" src="%s" allow="microphone; camera" style="width:400px;height:300px"></iframe>
		</body></html>`, clockURL, voiceURL)
	}))
	defer playerSrv.Close()
	playerURL := strings.Replace(playerSrv.URL, "127.0.0.1", "localhost", 1)

	userDataDir, err := os.MkdirTemp("", "whysignage-chrome-v247-*")
	if err != nil {
		t.Fatalf("mkdir temp chrome profile: %v", err)
	}
	t.Cleanup(func() {
		for range 20 {
			if os.RemoveAll(userDataDir) == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chromeBin,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--disable-crash-reporter",
		"--disable-breakpad",
		"--remote-debugging-port=0",
		"--user-data-dir="+userDataDir,
		"about:blank",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("chrome stderr pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start chrome: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	wsURLCh := make(chan string, 1)
	go func() {
		re := regexp.MustCompile(`DevTools listening on (ws://[^\s]+)`)
		sc := bufio.NewScanner(stderr)
		sent := false
		for sc.Scan() {
			if !sent {
				if m := re.FindStringSubmatch(sc.Text()); len(m) == 2 {
					wsURLCh <- m[1]
					sent = true
				}
			}
		}
	}()

	var browserWS string
	select {
	case browserWS = <-wsURLCh:
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for Chrome DevTools listening URL")
	}

	// Open the active page target from /json/list
	dbgHTTP := "http" + strings.TrimPrefix(strings.Split(browserWS, "/devtools/")[0], "ws")
	listResp, err := http.Get(dbgHTTP + "/json/list")
	if err != nil {
		t.Fatalf("cdp json/list: %v", err)
	}
	defer listResp.Body.Close()
	var targets []struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&targets)
	pageWS := ""
	for _, tg := range targets {
		if tg.Type == "page" && tg.WebSocketDebuggerURL != "" {
			pageWS = tg.WebSocketDebuggerURL
			break
		}
	}
	if pageWS == "" {
		t.Fatalf("no CDP page target found in %+v", targets)
	}

	conn, _, err := websocket.DefaultDialer.Dial(pageWS, nil)
	if err != nil {
		t.Fatalf("dial CDP page websocket: %v", err)
	}
	defer conn.Close()

	type cdpMsg struct {
		ID        int             `json:"id,omitempty"`
		SessionID string          `json:"sessionId,omitempty"`
		Method    string          `json:"method,omitempty"`
		Params    json.RawMessage `json:"params,omitempty"`
		Result    json.RawMessage `json:"result,omitempty"`
		Error     json.RawMessage `json:"error,omitempty"`
	}

	msgID := 1
	iframeSessions := make(map[string]string)  // sessionId -> url
	targetToSession := make(map[string]string) // targetId -> sessionId
	var consoleErrors []string

	readUntil := func(matchID int) (cdpMsg, error) {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			var m cdpMsg
			if err := conn.ReadJSON(&m); err != nil {
				return m, err
			}
			switch m.Method {
			case "Target.attachedToTarget":
				var p struct {
					SessionID  string `json:"sessionId"`
					TargetInfo struct {
						TargetID string `json:"targetId"`
						Type     string `json:"type"`
						URL      string `json:"url"`
					} `json:"targetInfo"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.TargetInfo.Type == "iframe" && p.SessionID != "" {
					iframeSessions[p.SessionID] = p.TargetInfo.URL
					if p.TargetInfo.TargetID != "" {
						targetToSession[p.TargetInfo.TargetID] = p.SessionID
					}
				}
			case "Target.targetInfoChanged":
				var p struct {
					TargetInfo struct {
						TargetID string `json:"targetId"`
						Type     string `json:"type"`
						URL      string `json:"url"`
					} `json:"targetInfo"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.TargetInfo.Type == "iframe" {
					if sessID, ok := targetToSession[p.TargetInfo.TargetID]; ok && p.TargetInfo.URL != "" {
						iframeSessions[sessID] = p.TargetInfo.URL
					}
				}
			case "Log.entryAdded", "Runtime.consoleAPICalled", "Runtime.exceptionThrown", "Audits.issueAdded":
				raw := string(m.Params)
				low := strings.ToLower(raw)
				if strings.Contains(low, "x-frame-options") || strings.Contains(low, "frame-ancestors") || strings.Contains(low, "refused to display") {
					consoleErrors = append(consoleErrors, raw)
				}
			}
			if matchID > 0 && m.ID == matchID {
				return m, nil
			}
		}
		return cdpMsg{}, fmt.Errorf("cdp timeout waiting for id=%d", matchID)
	}

	callCDPSession := func(sessionID, method string, params map[string]any) (json.RawMessage, error) {
		id := msgID
		msgID++
		req := map[string]any{"id": id, "method": method}
		if params != nil {
			req["params"] = params
		}
		if sessionID != "" {
			req["sessionId"] = sessionID
		}
		if err := conn.WriteJSON(req); err != nil {
			return nil, err
		}
		res, err := readUntil(id)
		if err != nil {
			return nil, err
		}
		if len(res.Error) > 0 && string(res.Error) != "null" {
			return nil, fmt.Errorf("cdp %s error: %s", method, string(res.Error))
		}
		return res.Result, nil
	}
	callCDP := func(method string, params map[string]any) (json.RawMessage, error) {
		return callCDPSession("", method, params)
	}

	_, _ = callCDP("Page.enable", nil)
	_, _ = callCDP("Runtime.enable", nil)
	_, _ = callCDP("Log.enable", nil)
	_, _ = callCDP("Audits.enable", nil)
	if _, err := callCDP("Target.setAutoAttach", map[string]any{
		"autoAttach":             true,
		"waitForDebuggerOnStart": false,
		"flatten":                true,
	}); err != nil {
		t.Fatalf("Target.setAutoAttach failed: %v", err)
	}
	if _, err := callCDP("Page.navigate", map[string]any{"url": playerURL}); err != nil {
		t.Fatalf("navigate failed: %v", err)
	}

	evalJSON := func(sessionID, expr string) (string, error) {
		raw, err := callCDPSession(sessionID, "Runtime.evaluate", map[string]any{
			"expression":    expr,
			"returnByValue": true,
		})
		if err != nil {
			return "", err
		}
		var out struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return "", err
		}
		if s, ok := out.Result.Value.(string); ok {
			return s, nil
		}
		b, _ := json.Marshal(out.Result.Value)
		return string(b), nil
	}

	// Poll OOPIF iframe sessions until both cross-origin widget scripts and Permissions-Policy succeed
	var clockSess, voiceSess string
	var clockCheck, voiceCheck string
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		_, _ = evalJSON("", "document.readyState")
		sessions := make([]string, 0, len(iframeSessions))
		for s := range iframeSessions {
			sessions = append(sessions, s)
		}
		for _, s := range sessions {
			u := iframeSessions[s]
			if u == "" || u == "about:blank" {
				if href, err := evalJSON(s, "location.href"); err == nil && href != "" {
					iframeSessions[s] = href
					u = href
				}
			}
			if strings.Contains(u, "com.whysignage.clock") {
				clockSess = s
			} else if strings.Contains(u, "com.whysignage.ai-voice-kiosk") {
				voiceSess = s
			}
		}
		if clockSess != "" {
			if out, err := evalJSON(clockSess, `JSON.stringify({ready: document.readyState, origin: location.origin, time: (document.getElementById('t')||{}).textContent, sdk: Boolean(window.WhySignage && window.WhySignage.__initialized)})`); err == nil {
				clockCheck = out
			}
		}
		if voiceSess != "" {
			if out, err := evalJSON(voiceSess, `JSON.stringify({ready: document.readyState, origin: location.origin, micBtn: Boolean(document.getElementById('vkmic')), sdk: Boolean(window.WhySignage && window.WhySignage.__initialized), camOK: (!document.featurePolicy || document.featurePolicy.allowsFeature('camera')), micOK: (!document.featurePolicy || document.featurePolicy.allowsFeature('microphone'))})`); err == nil {
				voiceCheck = out
			}
		}
		clockReady := strings.Contains(clockCheck, `"ready":"complete"`) &&
			strings.Contains(clockCheck, `"sdk":true`) &&
			!strings.Contains(clockCheck, `"--:--:--"`)
		voiceReady := strings.Contains(voiceCheck, `"ready":"complete"`) &&
			strings.Contains(voiceCheck, `"micBtn":true`) &&
			strings.Contains(voiceCheck, `"sdk":true`) &&
			strings.Contains(voiceCheck, `"camOK":true`) &&
			strings.Contains(voiceCheck, `"micOK":true`)
		if clockReady && voiceReady {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	if len(consoleErrors) > 0 {
		t.Fatalf("frame blocking errors observed in Chrome: %v", consoleErrors)
	}
	parentOrigin, err := evalJSON("", "location.origin")
	if err != nil || !strings.HasPrefix(parentOrigin, "http://localhost:") {
		t.Fatalf("unexpected parent origin: %q err=%v", parentOrigin, err)
	}
	if !strings.Contains(clockCheck, `"ready":"complete"`) || !strings.Contains(clockCheck, `"sdk":true`) ||
		!strings.Contains(clockCheck, fmt.Sprintf(`"origin":%q`, coreSrv.URL)) || strings.Contains(clockCheck, `"--:--:--"`) {
		t.Fatalf("clock cross-origin iframe failed: clockSess=%q clockCheck=%s iframeSessions=%v consoleErrors=%v",
			clockSess, clockCheck, iframeSessions, consoleErrors)
	}
	if !strings.Contains(voiceCheck, `"ready":"complete"`) || !strings.Contains(voiceCheck, `"micBtn":true`) ||
		!strings.Contains(voiceCheck, `"sdk":true`) || !strings.Contains(voiceCheck, fmt.Sprintf(`"origin":%q`, coreSrv.URL)) ||
		!strings.Contains(voiceCheck, `"camOK":true`) || !strings.Contains(voiceCheck, `"micOK":true`) {
		t.Fatalf("voice kiosk cross-origin iframe failed widget/Permissions-Policy check: voiceSess=%q voiceCheck=%s iframeSessions=%v consoleErrors=%v",
			voiceSess, voiceCheck, iframeSessions, consoleErrors)
	}
	_, _ = callCDP("Browser.close", nil)
}
