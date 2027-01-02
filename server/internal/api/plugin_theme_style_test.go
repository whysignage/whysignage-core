package api

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func sampleDarkTheme() pluginTheme {
	return pluginTheme{
		BG:         "#0f172a",
		Surface:    "#1e293b",
		Primary:    "#38bdf8",
		Accent:     "#f59e0b",
		Text:       "#f8fafc",
		Muted:      "#94a3b8",
		FontFamily: `-apple-system, BlinkMacSystemFont, "Segoe UI", 'Helvetica Neue', Arial, sans-serif`,
	}
}

func TestPluginThemeJSONTags(t *testing.T) {
	in := sampleDarkTheme()
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var fields map[string]string
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("unmarshal map failed: %v", err)
	}
	want := []string{"bg", "surface", "primary", "accent", "text", "muted", "fontFamily"}
	if len(fields) != len(want) {
		t.Fatalf("got %d fields, want %d (%s)", len(fields), len(want), string(data))
	}
	for _, k := range want {
		if fields[k] == "" {
			t.Errorf("missing expected json key %q in %s", k, string(data))
		}
	}
	var roundTrip pluginTheme
	if err := json.Unmarshal(data, &roundTrip); err != nil {
		t.Fatalf("roundtrip unmarshal failed: %v", err)
	}
	if roundTrip != in {
		t.Fatalf("roundtrip mismatch: got %+v, want %+v", roundTrip, in)
	}
}

func TestPluginThemeValid(t *testing.T) {
	base := sampleDarkTheme()
	if !base.valid() {
		t.Fatalf("expected sample dark theme to be valid")
	}

	light := pluginTheme{
		BG:         "#FFFFFF",
		Surface:    "#f1f5f9",
		Primary:    "#0f4c81",
		Accent:     "#b45309",
		Text:       "#111827",
		Muted:      "#475569",
		FontFamily: "Inter, system-ui, -apple-system, sans-serif",
	}
	if !light.valid() {
		t.Fatalf("expected light theme with uppercase hex to be valid")
	}

	boundaryPass := light
	boundaryPass.Surface = "#ffffff"
	boundaryPass.Text = "#767676"
	if !boundaryPass.valid() {
		t.Fatalf("expected 4.54:1 contrast (#767676 on #ffffff) to pass")
	}

	boundaryFail := boundaryPass
	boundaryFail.Text = "#777777"
	if boundaryFail.valid() {
		t.Fatalf("expected 4.48:1 contrast (#777777 on #ffffff) to fail")
	}

	badCases := []struct {
		name   string
		mutate func(*pluginTheme)
	}{
		{"short hex", func(p *pluginTheme) { p.BG = "#000" }},
		{"alpha hex", func(p *pluginTheme) { p.Surface = "#1e293bff" }},
		{"missing hash", func(p *pluginTheme) { p.Primary = "38bdf8" }},
		{"non-hex", func(p *pluginTheme) { p.Accent = "#12345g" }},
		{"signed hex", func(p *pluginTheme) { p.Text = "#+fffff" }},
		{"empty muted", func(p *pluginTheme) { p.Muted = "" }},
		{"low contrast bg", func(p *pluginTheme) { p.BG = "#cbd5e1"; p.Text = "#f8fafc" }},
		{"low contrast surface", func(p *pluginTheme) { p.Surface = "#e2e8f0"; p.Text = "#f8fafc" }},
		{"empty font", func(p *pluginTheme) { p.FontFamily = "" }},
		{"spaces only font", func(p *pluginTheme) { p.FontFamily = "   " }},
		{"font over 140 bytes", func(p *pluginTheme) { p.FontFamily = strings.Repeat("a", 141) }},
		{"non-ascii font", func(p *pluginTheme) { p.FontFamily = `"Café", sans-serif` }},
		{"newline in font", func(p *pluginTheme) { p.FontFamily = "Arial\n, sans-serif" }},
		{"tab in font", func(p *pluginTheme) { p.FontFamily = "Arial,\tsans-serif" }},
		{"nul in font", func(p *pluginTheme) { p.FontFamily = "Arial\x00" }},
		{"css injection semicolon", func(p *pluginTheme) { p.FontFamily = "Arial; color: red" }},
		{"css injection brace", func(p *pluginTheme) { p.FontFamily = "Arial} body{display:none" }},
		{"html tag breakout", func(p *pluginTheme) { p.FontFamily = "Arial</style><script>alert(1)</script>" }},
		{"css url function", func(p *pluginTheme) { p.FontFamily = "url(https://example.com)" }},
		{"mismatched quotes", func(p *pluginTheme) { p.FontFamily = `"Segoe UI', sans-serif` }},
		{"empty quotes", func(p *pluginTheme) { p.FontFamily = `"", sans-serif` }},
		{"trailing comma", func(p *pluginTheme) { p.FontFamily = "Arial, " }},
		{"double leading dash", func(p *pluginTheme) { p.FontFamily = "--ws-font, sans-serif" }},
		{"digits only token", func(p *pluginTheme) { p.FontFamily = "12345, sans-serif" }},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			p := base
			tc.mutate(&p)
			if p.valid() {
				t.Errorf("expected invalid theme for %s: %+v", tc.name, p)
			}
		})
	}

	exact140 := base
	exact140.FontFamily = strings.Repeat("a", 140)
	if !exact140.valid() {
		t.Errorf("expected 140-byte ASCII font family to be valid")
	}
}

func TestApplyPluginThemeNonOfficialAndCaseInsensitiveHead(t *testing.T) {
	theme := sampleDarkTheme()
	raw := []byte("<!doctype html><html><HEAD><title>İzmir Display</title></HEAD ><body><div class=\"card\">Hi</div></body></html>")
	origCopy := append([]byte(nil), raw...)

	got := applyPluginTheme(raw, theme, false)
	if !bytes.Equal(raw, origCopy) {
		t.Fatalf("input slice was mutated")
	}
	s := string(got)

	headIdx := strings.Index(s, "</HEAD >")
	styleIdx := strings.Index(s, "<style data-whysignage-theme=\"1\">")
	endStyleIdx := strings.Index(s, "</style></HEAD >")
	if headIdx < 0 || styleIdx < 0 || endStyleIdx < 0 || styleIdx >= headIdx {
		t.Fatalf("style not injected directly before closing head: %s", s)
	}
	if !strings.Contains(s, "<title>İzmir Display</title>") {
		t.Fatalf("UTF-8 content before </HEAD> was corrupted: %s", s)
	}
	for _, prop := range []string{
		":root{",
		"--ws-bg:#0f172a;",
		"--ws-surface:#1e293b;",
		"--ws-primary:#38bdf8;",
		"--ws-accent:#f59e0b;",
		"--ws-text:#f8fafc;",
		"--ws-muted:#94a3b8;",
		"--ws-font-family:" + theme.FontFamily + ";",
	} {
		if !strings.Contains(s, prop) {
			t.Errorf("missing %q in %s", prop, s)
		}
	}
	for _, forbidden := range []string{"html,body{", ".card", ".panel", ".muted", ".meta", "<script"} {
		if strings.Contains(strings.ToLower(s), forbidden) {
			t.Errorf("non-official output unexpectedly contains %q: %s", forbidden, s)
		}
	}
}

func TestApplyPluginThemeOfficialRulesAndContrastFallback(t *testing.T) {
	html := []byte("<html><head><meta charset=\"utf-8\"></head><body><h1>Title</h1><div class=\"card\"></div><div class=\"alert\"><h2>Warn</h2><span class=\"meta\">Now</span></div></body></html>")

	readable := sampleDarkTheme()
	got := string(applyPluginTheme(html, readable, true))
	for _, want := range []string{
		":root{",
		"html,body{background:var(--ws-bg);color:var(--ws-text);font-family:var(--ws-font-family);}",
		`.card:not(.alert):not(.status):not([role="alert"]):not([role="status"]),.panel:not(.alert):not(.status):not([role="alert"]):not([role="status"]){background:var(--ws-surface);color:var(--ws-text);}`,
		".muted:not(.alert):not(.status),.meta:not(.alert):not(.status){color:var(--ws-muted);}",
		"h1:not(.alert):not(.status),h2:not(.alert):not(.status),h3:not(.alert):not(.status),h4:not(.alert):not(.status){color:var(--ws-primary);}",
		`.alert :is(h1,h2,h3,h4,.muted,.meta)`,
		`[role="status"] :is(h1,h2,h3,h4,.muted,.meta){color:inherit;}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("official theme missing %q in %s", want, got)
		}
	}
	if strings.Contains(strings.ToLower(got), "<script") {
		t.Errorf("output must never contain script tags: %s", got)
	}

	lowContrastAccents := readable
	lowContrastAccents.Primary = "#1d4ed8"
	lowContrastAccents.Muted = "#334155"
	if !lowContrastAccents.valid() {
		t.Fatalf("theme with readable Text but low-contrast Primary/Muted should remain valid")
	}
	fallback := string(applyPluginTheme(html, lowContrastAccents, true))
	if !strings.Contains(fallback, "--ws-primary:#1d4ed8;") || !strings.Contains(fallback, "--ws-muted:#334155;") {
		t.Errorf("root custom properties should retain configured tokens: %s", fallback)
	}
	if !strings.Contains(fallback, ".muted:not(.alert):not(.status),.meta:not(.alert):not(.status){color:var(--ws-text);}") {
		t.Errorf("low-contrast muted should fall back to var(--ws-text): %s", fallback)
	}
	if !strings.Contains(fallback, "h1:not(.alert):not(.status),h2:not(.alert):not(.status),h3:not(.alert):not(.status),h4:not(.alert):not(.status){color:var(--ws-text);}") {
		t.Errorf("low-contrast primary heading should fall back to var(--ws-text): %s", fallback)
	}
}

func TestApplyPluginThemePassthroughOnInvalidOrMissingHead(t *testing.T) {
	theme := sampleDarkTheme()

	noHead := []byte("<html><body><header>Top</header><p>No head</p></body></html>")
	if got := applyPluginTheme(noHead, theme, true); !bytes.Equal(got, noHead) {
		t.Fatalf("expected unchanged HTML when </head> is absent (ignoring </header>), got %s", string(got))
	}

	invalidTheme := theme
	invalidTheme.Text = "#1e293b"
	withHead := []byte("<html><head></head><body>ok</body></html>")
	if got := applyPluginTheme(withHead, invalidTheme, true); !bytes.Equal(got, withHead) {
		t.Fatalf("expected unchanged HTML for invalid theme, got %s", string(got))
	}
}

func TestScheduledBrandWindow(t *testing.T) {
	a := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	b := a.Add(time.Hour)
	c := widgetSettings{Default: &widgetProfile{Base: sampleDarkTheme()}, Seasonal: &widgetProfile{Base: sampleDarkTheme()}, Start: &a, End: &b}
	if !c.valid() || c.profile(a) != c.Seasonal || c.profile(a.Add(-time.Second)) != c.Default || c.profile(b) != c.Default {
		t.Fatal("incorrect active theme")
	}
	c.Start = &b
	if c.valid() {
		t.Fatal("empty window accepted")
	}
}
