package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestV243JapaneseLocaleCoreHelpersAndParity(t *testing.T) {
	for _, raw := range []string{"ja", "JA", "ja-JP", "ja_jp"} {
		norm, ok := normalizeSupportedLocale(raw)
		if !ok || norm != "ja" {
			t.Fatalf("normalizeSupportedLocale(%q) = (%q, %v), want (\"ja\", true)", raw, norm, ok)
		}
	}

	holidays := ComputeNationalHolidays("JP", 2026)
	expected := map[string]string{
		"2026-01-01": "元日",
		"2026-01-12": "成人の日",
		"2026-02-11": "建国記念の日",
		"2026-02-23": "天皇誕生日",
		"2026-03-20": "春分の日",
		"2026-04-29": "昭和の日",
		"2026-05-03": "憲法記念日",
		"2026-05-04": "みどりの日",
		"2026-05-05": "こどもの日",
		"2026-07-20": "海の日",
		"2026-08-11": "山の日",
		"2026-09-21": "敬老の日",
		"2026-09-23": "秋分の日",
		"2026-10-12": "スポーツの日",
		"2026-11-03": "文化の日",
		"2026-11-23": "勤労感謝の日",
	}
	for dt, name := range expected {
		if holidays[dt] != name {
			t.Fatalf("JP holiday on %s = %q, want %q", dt, holidays[dt], name)
		}
	}
	if _, hasXmas := holidays["2026-12-25"]; hasXmas {
		t.Fatalf("2026-12-25 must not be a Japanese national holiday")
	}

	mockJaTranslator := func(text, targetLocale string) string {
		if strings.HasPrefix(strings.ToLower(targetLocale), "ja") {
			return strings.ReplaceAll(text, "Welcome to", "ようこそ")
		}
		return text
	}
	glossed := applyProtectedGlossaryTranslation("Welcome to Radio Granellìk", "ja", []string{"Radio Granellìk"}, mockJaTranslator)
	if !strings.Contains(glossed, "ようこそ") || !strings.Contains(glossed, "Radio Granellìk") {
		t.Fatalf("protected glossary Japanese translation unexpected: %q", glossed)
	}

	var gotTargetLang string
	dlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Text       []string `json:"text"`
			TargetLang string   `json:"target_lang"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		gotTargetLang = payload.TargetLang
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"translations":[{"text":"Radio Granellìk へようこそ"}]}`))
	}))
	defer dlSrv.Close()
	t.Setenv("DEEPL_API_BASE_URL", dlSrv.URL)

	srv := &Server{opsHTTP: dlSrv.Client()}
	out, err := srv.translateViaProvider(context.Background(), "deepl", "key:fx", "en", "ja-JP", "Welcome to Radio Granellìk")
	if err != nil {
		t.Fatalf("translateViaProvider deepl ja-JP error: %v", err)
	}
	if gotTargetLang != "JA" {
		t.Fatalf("DeepL target_lang = %q, want \"JA\"", gotTargetLang)
	}
	if !strings.Contains(out, "Radio Granellìk") {
		t.Fatalf("expected Radio Granellìk in output, got %q", out)
	}

	tables := map[string]map[string]map[string]string{
		"queuePublicI18n":   queuePublicI18n,
		"menuPublicI18n":    menuPublicI18n,
		"qrPublicI18n":      qrPublicI18n,
		"weatherPublicI18n": weatherPublicI18n,
		"airportPublicI18n": airportPublicI18n,
		"trainPublicI18n":   trainPublicI18n,
		"bookingPublicI18n": bookingPublicI18n,
	}
	for tblName, tbl := range tables {
		enMap := tbl["en"]
		jaMap := tbl["ja"]
		if len(jaMap) == 0 {
			t.Fatalf("%s missing ja table", tblName)
		}
		for k := range enMap {
			if strings.TrimSpace(jaMap[k]) == "" {
				t.Fatalf("%s[ja][%q] is empty", tblName, k)
			}
		}
	}
}
