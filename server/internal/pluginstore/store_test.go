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
	}
}
