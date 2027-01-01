package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestV234DynamicQRHubEndToEnd(t *testing.T) {
	srv, _, _ := newTestServerInstance(t)
	h := srv.Handler()
	token := setupAdminToken(t, h)

	// Verify Plugin Store contains com.whysignage.qr-hub
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"com.whysignage.qr-hub"`) {
		t.Fatalf("expected com.whysignage.qr-hub in store, got %d", catRec.Code)
	}

	// 1. Create dynamic QR pointing initially to Wi-Fi
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/qr/campaigns", token, map[string]any{
		"name":             "Lobby Table Poster",
		"short_code":       "lobby-234",
		"target_type":      "wifi",
		"wifi_ssid":        "WhySignage-Guest",
		"wifi_password":    "welcome2026",
		"wifi_encryption":  "WPA",
		"foreground_color": "#0f172a",
		"background_color": "#ffffff",
		"display_title":    "Scan for Wi-Fi",
		"default_locale":   "it",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var camp struct {
		ID        string `json:"id"`
		ShortCode string `json:"short_code"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &camp); err != nil {
		t.Fatalf("decode campaign: %v", err)
	}
	if camp.ShortCode != "lobby-234" {
		t.Fatalf("unexpected short_code %q", camp.ShortCode)
	}

	// 2. Scan /q/lobby-234 (Wi-Fi portal)
	scanReq := httptest.NewRequest(http.MethodGet, "/q/lobby-234?locale=it", nil)
	scanReq.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)")
	scanRec := httptest.NewRecorder()
	h.ServeHTTP(scanRec, scanReq)
	if scanRec.Code != http.StatusOK || !strings.Contains(scanRec.Body.String(), "WhySignage-Guest") {
		t.Fatalf("expected wifi portal page, got %d: %s", scanRec.Code, scanRec.Body.String())
	}

	// 3. Re-target the SAME printed QR (lobby-234) to a Contact Form
	updFormRec := doJSON(t, h, http.MethodPut, "/api/v1/qr/campaigns/"+camp.ID, token, map[string]any{
		"target_type": "form",
		"form_schema": map[string]any{
			"heading": "Join VIP Club", "daily_count_label": "Iscritti oggi", "daily_count_timezone": "Europe/Rome",
			"ask_name":  true,
			"ask_email": true,
		},
	})
	if updFormRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on update, got %d", updFormRec.Code)
	}

	// Submit lead via public form endpoint
	subRec := doJSON(t, h, http.MethodPost, "/api/v1/public/qr-submit/lobby-234", "", map[string]any{
		"name":    "Giulia Rossi",
		"email":   "giulia@example.com",
		"consent": true,
	})
	if subRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 submission, got %d: %s", subRec.Code, subRec.Body.String())
	}

	state := doJSON(t, h, http.MethodGet, "/api/v1/public/qr/lobby-234/state", "", nil)
	var stats map[string]any
	if json.Unmarshal(state.Body.Bytes(), &stats) != nil || stats["submissions_today"] != float64(1) || strings.Contains(state.Body.String(), "giulia") {
		t.Fatal(state.Body.String())
	}
	// 4. Re-target SAME short code to external URL with UTM parameters
	updURLRec := doJSON(t, h, http.MethodPut, "/api/v1/qr/campaigns/"+camp.ID, token, map[string]any{
		"target_type":  "url",
		"target_url":   "https://whysignage.com/promo",
		"utm_source":   "lobby_screen",
		"utm_campaign": "spring",
	})
	if updURLRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on url update, got %d", updURLRec.Code)
	}

	redirReq := httptest.NewRequest(http.MethodGet, "/q/lobby-234", nil)
	redirReq.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14)")
	redirRec := httptest.NewRecorder()
	h.ServeHTTP(redirRec, redirReq)
	if redirRec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", redirRec.Code)
	}
	locHeader := redirRec.Header().Get("Location")
	if !strings.Contains(locHeader, "https://whysignage.com/promo") || !strings.Contains(locHeader, "utm_source=lobby_screen") {
		t.Fatalf("unexpected redirect location: %q", locHeader)
	}

	// 5. Downloadable SVG, Display Poster & vCard .vcf
	svgRec := doJSON(t, h, http.MethodGet, "/api/v1/public/qr/lobby-234/qr.svg?download=1", "", nil)
	if svgRec.Code != http.StatusOK || !strings.Contains(svgRec.Body.String(), "<svg") || !strings.Contains(svgRec.Body.String(), "#0f172a") {
		t.Fatalf("invalid colored qr svg: %d %s", svgRec.Code, svgRec.Body.String())
	}

	dispRec := doJSON(t, h, http.MethodGet, "/qr/display/lobby-234?locale=ar", "", nil)
	if dispRec.Code != http.StatusOK || !strings.Contains(dispRec.Body.String(), `dir="rtl"`) {
		t.Fatalf("expected RTL display poster page, got %d", dispRec.Code)
	}

	vcfRec := doJSON(t, h, http.MethodGet, "/api/v1/public/qr/lobby-234/vcard.vcf", "", nil)
	if vcfRec.Code != http.StatusOK || !strings.Contains(vcfRec.Body.String(), "BEGIN:VCARD") {
		t.Fatalf("expected valid vcard, got %d", vcfRec.Code)
	}

	// 6. Analytics, CSV export & Quick Playlist
	anRec := doJSON(t, h, http.MethodGet, "/api/v1/qr/campaigns/"+camp.ID+"/analytics", token, nil)
	var an struct {
		TotalScans       int            `json:"total_scans"`
		SubmissionsCount int            `json:"submissions_count"`
		ByOS             map[string]int `json:"by_os"`
	}
	_ = json.Unmarshal(anRec.Body.Bytes(), &an)
	if an.TotalScans != 2 || an.SubmissionsCount != 1 {
		t.Fatalf("unexpected analytics: %+v", an)
	}

	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/qr/campaigns/"+camp.ID+"/submissions.csv", token, nil)
	if csvRec.Code != http.StatusOK || !strings.Contains(csvRec.Body.String(), "Giulia Rossi") {
		t.Fatalf("unexpected csv: %d %s", csvRec.Code, csvRec.Body.String())
	}

	qpRec := doJSON(t, h, http.MethodPost, "/api/v1/qr/campaigns/"+camp.ID+"/quick-playlist", token, map[string]any{"locale": "it"})
	if qpRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 playlist, got %d", qpRec.Code)
	}
}
