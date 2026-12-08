package pluginstore

import (
	"strings"
	"testing"
)

func TestBlock2PluginsInOfficialCatalogAndWidgetAssets(t *testing.T) {
	required := map[string]string{
		"com.whysignage.eco-power-cec":         "total_kwh_saved",
		"com.whysignage.internal-comms-bridge": "theme_preset",
		"com.whysignage.auto-localizer":        "active_override_locale",
		"com.whysignage.transit-departures":    "departure_epoch",
		"com.whysignage.smart-web-clipper":     "snapshot_b64",
		"com.whysignage.scan-and-check":        "related_products",
		"com.whysignage.programmatic-dooh":     "/impression",
		"com.whysignage.smart-hours-duty":      "upcoming_shifts",
	}

	for id, mustContain := range required {
		entry, ok := FindByID(id)
		if !ok {
			t.Fatalf("missing Block-2 plugin %s in OfficialCatalog", id)
		}
		if !entry.VerifiedOfficial {
			t.Fatalf("expected VerifiedOfficial=true for %s", id)
		}
		assets := CatalogPluginAssets(entry)
		var widgetHTML, dashHTML string
		for _, a := range assets {
			if strings.HasSuffix(a.Path, "widget/index.html") {
				widgetHTML = string(a.Content)
			}
			if strings.HasSuffix(a.Path, "dashboard/index.html") {
				dashHTML = string(a.Content)
			}
		}
		if dashHTML == "" {
			t.Fatalf("expected dashboard HTML for %s", id)
		}
		if widgetHTML == "" || !strings.Contains(widgetHTML, "setInterval") || !strings.Contains(widgetHTML, "getConfig") {
			t.Fatalf("expected auto-refreshing widget HTML for %s", id)
		}
		if !strings.Contains(widgetHTML, mustContain) {
			t.Fatalf("expected widget HTML for %s to contain %q", id, mustContain)
		}
		// Ensure all 8 Block-2 widgets & catalog manifests include 14-language i18n, RTL, and locale sync
		hasLocaleField := false
		hasTimezoneField := false
		for _, field := range entry.Manifest.SettingsSchema {
			if field.Key == "locale" {
				hasLocaleField = true
				for _, needOpt := range []string{"it", "en", "ja", "ar", "he"} {
					if !containsStr(field.Options, needOpt) {
						t.Fatalf("plugin %s locale field missing option %q", id, needOpt)
					}
				}
			}
			if field.Key == "timezone" {
				hasTimezoneField = true
			}
		}
		if !hasLocaleField {
			t.Fatalf("expected plugin %s SettingsSchema to include locale selector", id)
		}
		if id == "com.whysignage.eco-power-cec" && !hasTimezoneField {
			t.Fatalf("expected eco-power-cec SettingsSchema to include timezone")
		}
		if !containsStr(entry.Manifest.Permissions, "locale.set") {
			t.Fatalf("expected plugin %s Permissions to include locale.set", id)
		}
		for _, tok := range []string{"locale.changed", "ja:", "ar:", "he:", "applyDir", "T("} {
			if !strings.Contains(widgetHTML, tok) {
				t.Fatalf("expected localized widget HTML for %s to contain %q", id, tok)
			}
		}
		if strings.Contains(widgetHTML, ">OPEN<") || strings.Contains(widgetHTML, ">CLOSED<") || strings.Contains(widgetHTML, ">No approved announcements<") {
			t.Fatalf("widget HTML for %s still contains hardcoded unlocalized English DOM literal", id)
		}
	}
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
