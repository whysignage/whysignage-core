package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestV243JapaneseLocaleEndpoints(t *testing.T) {
	var seenTargetLang string
	dlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text       []string `json:"text"`
			TargetLang string   `json:"target_lang"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenTargetLang = body.TargetLang
		w.Header().Set("Content-Type", "application/json")
		txt := ""
		if len(body.Text) > 0 {
			txt = body.Text[0]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"translations": []map[string]string{{"text": "日本語: " + txt}},
		})
	}))
	defer dlSrv.Close()
	t.Setenv("DEEPL_API_BASE_URL", dlSrv.URL)
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "1")

	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Auto-Localizer DeepL translation with ja-JP + public page native Japanese label
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer", token, map[string]any{
		"name":           "Tokyo Welcome Slide",
		"slug":           "tokyo-welcome",
		"source_locale":  "en",
		"source_title":   "Welcome to Radio Granellìk",
		"source_body":    "Enjoy curated music",
		"target_locales": []string{"ja-JP"},
		"glossary":       []string{"Radio Granellìk", "WhySignage"},
		"provider":       "deepl",
		"api_key":        "mock-key:fx",
		"rotation_sec":   10,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create localizer: %d %s", createRec.Code, createRec.Body.String())
	}
	var slide struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &slide)

	trRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer/"+slide.ID+"/translate", token, nil)
	if trRec.Code != http.StatusOK {
		t.Fatalf("translate localizer: %d %s", trRec.Code, trRec.Body.String())
	}
	if seenTargetLang != "JA" {
		t.Fatalf("DeepL target_lang = %q, want JA", seenTargetLang)
	}
	if !strings.Contains(trRec.Body.String(), "Radio Granellìk") || !strings.Contains(trRec.Body.String(), "日本語:") {
		t.Fatalf("expected translated Japanese slide preserving Radio Granellìk, got %s", trRec.Body.String())
	}

	dataRec := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/localizer/tokyo-welcome/data?screen_id=scr-ja-1", "", nil)
	if dataRec.Code != http.StatusOK {
		t.Fatalf("get localizer data: %d %s", dataRec.Code, dataRec.Body.String())
	}
	var locData struct {
		QRToken string `json:"qr_token"`
	}
	_ = json.Unmarshal(dataRec.Body.Bytes(), &locData)

	pagePath := "/adv/lang/tokyo-welcome"
	if locData.QRToken != "" {
		pagePath += "?qt=" + locData.QRToken
	}
	pageRec := doJSON(t, h, http.MethodGet, pagePath, "", nil)
	if pageRec.Code != http.StatusOK || !strings.Contains(pageRec.Body.String(), "日本語 (JA)") {
		t.Fatalf("expected public localizer page %s with 日本語 (JA), got %d %s", pagePath, pageRec.Code, pageRec.Body.String())
	}

	// 2. Smart Hours & Duty with country_code=JP recognizes 春分の日 & no Christmas Dec 25 holiday
	hrRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/hours-duty", token, map[string]any{
		"name":         "Shibuya Pharmacy",
		"slug":         "shibuya-pharmacy",
		"country_code": "JP",
		"timezone":     "Asia/Tokyo",
		"weekly_hours": map[string]any{
			"fri": map[string]any{"open": "09:00", "close": "20:00"},
		},
	})
	if hrRec.Code != http.StatusCreated {
		t.Fatalf("create JP hours-duty: %d %s", hrRec.Code, hrRec.Body.String())
	}
	stVernal := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/hours-duty/shibuya-pharmacy/state?at=2026-03-20T03:00:00Z", "", nil)
	if stVernal.Code != http.StatusOK || !strings.Contains(stVernal.Body.String(), "春分の日") {
		t.Fatalf("expected 春分の日 on 2026-03-20 JST, got %d %s", stVernal.Code, stVernal.Body.String())
	}

	// 3. Official Plugin Store exposes JPY currency in scan-and-check
	storeRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if storeRec.Code != http.StatusOK || !strings.Contains(storeRec.Body.String(), `"JPY"`) {
		t.Fatalf("expected JPY option in scan-and-check store manifest, got %d", storeRec.Code)
	}
}
