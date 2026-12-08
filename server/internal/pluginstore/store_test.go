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

func TestAllCatalogWidgetsLocalizedAndNoSDKReadyFallback(t *testing.T) {
	catalog := OfficialCatalog()
	if len(catalog) == 0 {
		t.Fatal("OfficialCatalog returned empty list")
	}

	needI18n := map[string]bool{
		"com.whysignage.wayfinder":           true,
		"com.whysignage.wordpress":           true,
		"com.whysignage.grafana":             true,
		"com.whysignage.caldav":              true,
		"com.whysignage.ai-audience-counter": true,
		"com.whysignage.ai-voice-kiosk":      true,
		"com.whysignage.queue":               true,
		"com.whysignage.menu":                true,
		"com.whysignage.room-signage":        true,
		"com.whysignage.sheets-sync":         true,
		"com.whysignage.emergency-override":  true,
		"com.whysignage.ai-studio":           true,
	}

	foundWidgets := 0
	for _, entry := range catalog {
		if entry.Manifest.Layers.ClientWidget == nil {
			continue
		}
		foundWidgets++
		assets := CatalogPluginAssets(entry)
		var widgetHTML string
		for _, a := range assets {
			if a.Path == entry.Manifest.Layers.ClientWidget.Entrypoint {
				widgetHTML = string(a.Content)
				break
			}
		}
		if widgetHTML == "" {
			t.Fatalf("plugin %s has ClientWidget entrypoint %q but no asset content", entry.ID, entry.Manifest.Layers.ClientWidget.Entrypoint)
		}
		if strings.Contains(widgetHTML, "SDK Ready") {
			t.Fatalf("plugin %s widget unexpectedly fell back to generic SDK Ready panel", entry.ID)
		}

		if needI18n[entry.ID] {
			for _, tok := range []string{"locale.changed", "ja:", "ar:", "he:", "applyDir", "T("} {
				if !strings.Contains(widgetHTML, tok) {
					t.Fatalf("plugin %s widget missing 14-language token %q", entry.ID, tok)
				}
			}
			for _, badLit := range []string{">0 waiting<", ">FREE<", ">BUSY<", ">Loading...<", ">Scan QR to join<"} {
				if strings.Contains(widgetHTML, badLit) {
					t.Fatalf("plugin %s widget still contains unlocalized literal %q", entry.ID, badLit)
				}
			}
		}

		switch entry.ID {
		case "com.whysignage.programmatic-dooh":
			for _, tok := range []string{"cached_media_url", "cached_media_sha256", "createObjectURL", "subtle.digest"} {
				if !strings.Contains(widgetHTML, tok) {
					t.Fatalf("programmatic-dooh widget missing pre-download token %q", tok)
				}
			}
		case "com.whysignage.ai-audience-counter":
			if strings.Contains(widgetHTML, "activeZones / 2") {
				t.Fatalf("ai-audience-counter still uses naive activeZones / 2 formula")
			}
			if !strings.Contains(widgetHTML, "getTelemetry") {
				t.Fatalf("ai-audience-counter widget missing getTelemetry sensor polling")
			}
			if !strings.Contains(strings.ToLower(entry.Description), "stima") {
				t.Fatalf("ai-audience-counter description should reflect estimation: %q", entry.Description)
			}
		case "com.whysignage.ai-voice-kiosk":
			for _, tok := range []string{"MediaRecorder", "isLocal", "/api/generate", "voiceRecordStart"} {
				if !strings.Contains(widgetHTML, tok) {
					t.Fatalf("ai-voice-kiosk widget missing voice QA token %q", tok)
				}
			}
		case "com.whysignage.quick-store-remote", "com.whysignage.sponsor-sov", "com.whysignage.weather-triggers":
			if !strings.Contains(widgetHTML, "box-sizing:border-box") {
				t.Fatalf("plugin %s widget missing box-sizing:border-box to avoid horizontal overflow", entry.ID)
			}
		case "com.whysignage.social-reviews":
			for _, tok := range []string{"Nessuna recensione", "No reviews yet", "cnt<=0"} {
				if !strings.Contains(widgetHTML, tok) {
					t.Fatalf("social-reviews widget missing empty-state token %q", tok)
				}
			}
			if strings.Contains(widgetHTML, ":'5.0'") {
				t.Fatalf("social-reviews widget still falls back to hardcoded 5.0 when empty")
			}
		}
	}

	if foundWidgets < len(needI18n) {
		t.Fatalf("expected at least %d widgets in catalog, found %d", len(needI18n), foundWidgets)
	}
}
