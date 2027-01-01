package pluginstore

import (
	"bytes"
	"strings"
	"testing"
)

func TestDashboardLocales(t *testing.T) {
	languages := strings.Fields("it en es fr de pt-PT pt-BR pl ru zh hi ja ar he")
	if len(dashboardLanguages) != len(languages) {
		t.Fatal("unexpected dashboard locale set")
	}
	for _, code := range languages {
		t.Run(code, func(t *testing.T) {
			l := dashboardLanguages[code]
			if l.Saved == "" || l.Invalid == "" || l.Legal == "" || len(l.Labels) != len(dashboardLanguages["en"].Labels) {
				t.Fatal("missing copy")
			}
			for key := range dashboardLanguages["en"].Labels {
				if strings.TrimSpace(l.Labels[key]) == "" {
					t.Errorf("missing label %q", key)
				}
			}
			for _, entry := range OfficialCatalog() {
				slug := strings.TrimPrefix(entry.ID, "com.whysignage.")
				if l.Titles[slug] == "" || l.Details[slug] == "" {
					t.Errorf("missing %s", slug)
				}
				if entry.Manifest.Layers.DashboardUI == nil {
					continue
				}
				original := []byte(buildSpecificDashboardHTML(entry.ID, "id", "name", "description"))
				localized := LocalizeDashboard(original, entry.ID, code)
				if !bytes.Contains(localized, []byte(`"locale":"`+code+`"`)) || !bytes.Contains(localized, bytes.Split(original, []byte("</head>"))[1]) {
					t.Errorf("missing locale or changed controls for %s", slug)
				}
			}
			if l.Titles["matchday"] == "" || l.Labels["Dwell Seconds"] == l.Labels["Dwell Minimo (sec)"] {
				t.Fatal("missing sports or distinct audience/display terminology")
			}
		})
	}
}

func TestDashboardLocaleBoundaries(t *testing.T) {
	src := []byte("<head></head><body>test</body>")
	for _, v := range [][2]string{{"other.menu", "en"}, {"com.whysignage.unknown", "fr"}, {"com.whysignage.menu", ""}, {"com.whysignage.menu", "<script>"}} {
		if !bytes.Equal(src, LocalizeDashboard(src, v[0], v[1])) {
			t.Fatal(v)
		}
	}
}
