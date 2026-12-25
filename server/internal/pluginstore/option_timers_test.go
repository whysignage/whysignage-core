package pluginstore

import (
	"strings"
	"testing"
)

func TestAuroraWidgetSettings(t *testing.T) {
	for _, tc := range []struct {
		id       string
		keys     []string
		obsolete string
	}{
		{"rss-board", []string{"limit", "25"}, "Math.min(20,Number(c.limit||6))"},
		{"caldav", []string{"refresh_sec", "3600", "clearInterval"}, "setInterval(load,60000)"},
		{"auto-localizer", []string{"rotation_sec", "120", "clearInterval"}, "if(!rot){rot=setInterval("},
	} {
		t.Run(tc.id, func(t *testing.T) {
			html := buildSpecificWidgetHTML("com.whysignage."+tc.id, "", "")
			for _, k := range tc.keys {
				if !strings.Contains(html, k) {
					t.Errorf("missing widget setting or timer guard %q", k)
				}
			}
			if strings.Contains(html, tc.obsolete) {
				t.Errorf("obsolete fixed behavior %q", tc.obsolete)
			}
		})
	}
}
