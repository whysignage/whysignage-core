package pluginstore

import (
	"embed"
	"encoding/json"
	"strings"
)

// The presentation layer is added only to the authenticated dashboard response.
// Stored assets, signatures, manifests and offline playback bundles stay unchanged.
//
//go:embed locales/*.json dashboard_locale.js
var dashboardFiles embed.FS

type dashboardLanguage struct {
	Titles  map[string]string `json:"titles"`
	Details map[string]string `json:"details"`
	Labels  map[string]string `json:"labels"`
	Saved   string            `json:"saved"`
	Invalid string            `json:"invalid"`
	Legal   string            `json:"legal"`
}

var dashboardLanguages = func() map[string]dashboardLanguage {
	result := make(map[string]dashboardLanguage)
	files, err := dashboardFiles.ReadDir("locales")
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		data, err := dashboardFiles.ReadFile("locales/" + f.Name())
		if err != nil {
			panic(err)
		}
		var locale dashboardLanguage
		if err = json.Unmarshal(data, &locale); err != nil {
			panic(err)
		}
		result[strings.TrimSuffix(f.Name(), ".json")] = locale
	}
	return result
}()

// LocalizeDashboard expects a verified official dashboard and an explicit
// console locale. Never infer the operator language from the player settings.
func LocalizeDashboard(src []byte, id, locale string) []byte {
	const prefix = "com.whysignage."
	lang, ok := dashboardLanguages[locale]
	if !ok || !strings.HasPrefix(id, prefix) {
		return src
	}
	slug := strings.TrimPrefix(id, prefix)
	title := lang.Titles[slug]
	if title == "" {
		return src
	}
	data, err := json.Marshal(map[string]any{"locale": locale, "title": title, "detail": lang.Details[slug], "labels": lang.Labels, "saved": lang.Saved, "invalid": lang.Invalid, "legal": lang.Legal})
	if err != nil {
		return src
	}
	script, err := dashboardFiles.ReadFile("dashboard_locale.js")
	if err != nil {
		return src
	}
	// json.Marshal escapes HTML delimiters in all translated strings.
	hook := "<script>(" + string(script) + ")(" + string(data) + ");</script>"
	html := string(src)
	if i := strings.Index(html, "</head>"); i >= 0 {
		return []byte(html[:i] + hook + html[i:])
	}
	return src
}
