package pluginstore

import (
	"strings"

	"github.com/whysignage/whysignage-core/pkg/plugin"
)

// CatalogEntry represents an installable plugin in the built-in Plugin Store v1.
type CatalogEntry struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Version          string          `json:"version"`
	Description      string          `json:"description"`
	Author           string          `json:"author"`
	License          string          `json:"license"`
	Categories       []string        `json:"categories"`
	VerifiedOfficial bool            `json:"verified_official"`
	Changelog        string          `json:"changelog"`
	Manifest         plugin.Manifest `json:"manifest"`
}

// OfficialCatalog returns the curated Phase 2 Store v1 plugin catalog.
func OfficialCatalog() []CatalogEntry {
	return []CatalogEntry{
		{
			ID:               "com.whysignage.hello-ticker",
			Name:             "Hello Ticker",
			Version:          "0.2.0",
			Description:      "Ticker scorrevole HTML5 offline-safe con supporto multilingua e SDK v0.2.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets"},
			VerifiedOfficial: true,
			Changelog:        "Aggiornato per SDK v0.2.0 con supporto locale.set e reset inattività.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.hello-ticker",
				Name:           "Hello Ticker",
				Version:        "0.2.0",
				Description:    "Ticker scorrevole HTML5 offline-safe.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.1.0",
				Categories:     []string{"widgets"},
				Permissions:    []string{"events.emit", "storage.kv"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.2.0",
					},
					DashboardUI: &plugin.DashboardUILayer{
						Entrypoint: "dashboard/config.html",
						HeightPX:   280,
					},
				},
			},
		},
		{
			ID:               "com.whysignage.weather-widget",
			Name:             "Meteo Live Widget",
			Version:          "1.0.0",
			Description:      "Previsioni meteo multi-giorno con icone vettoriali e fallback cache locale.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets"},
			VerifiedOfficial: true,
			Changelog:        "Prima release ufficiale Plugin Store v1.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.weather-widget",
				Name:           "Meteo Live Widget",
				Version:        "1.0.0",
				Description:    "Previsioni meteo multi-giorno.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.1.0",
				Categories:     []string{"widgets"},
				Permissions:    []string{"network.http", "storage.kv"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.2.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.rss-board",
			Name:             "RSS & News Board",
			Version:          "1.0.0",
			Description:      "Bacheca feed RSS/Atom aziendali con filtraggio parole chiave.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets", "integrations"},
			VerifiedOfficial: true,
			Changelog:        "Supporto feed JSON/RSS e cache offline.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.rss-board",
				Name:           "RSS & News Board",
				Version:        "1.0.0",
				Description:    "Bacheca feed RSS/Atom aziendali.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.1.0",
				Categories:     []string{"widgets", "integrations"},
				Permissions:    []string{"network.http", "events.emit"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.2.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.qr-feedback",
			Name:             "QR Feedback & Sondaggi",
			Version:          "1.0.0",
			Description:      "Genera QR dinamici su totem interattivi per raccolta feedback immediata.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"utilities"},
			VerifiedOfficial: true,
			Changelog:        "Release v1 con tracking eventi touch.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.qr-feedback",
				Name:           "QR Feedback & Sondaggi",
				Version:        "1.0.0",
				Description:    "QR dinamici per feedback clienti.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.1.0",
				Categories:     []string{"utilities"},
				Permissions:    []string{"events.emit"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.2.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.wayfinder-beta",
			Name:             "Wayfinder Preview",
			Version:          "0.9.0",
			Description:      "Anteprima interattiva mappa punti di interesse per totem e reception.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"wayfinder"},
			VerifiedOfficial: true,
			Changelog:        "Anteprima Fase 2 con cambio lingua integrato.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.wayfinder-beta",
				Name:           "Wayfinder Preview",
				Version:        "0.9.0",
				Description:    "Anteprima mappa POI.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.1.0",
				Categories:     []string{"wayfinder"},
				Permissions:    []string{"wayfinder.open", "locale.set", "events.emit"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.2.0",
					},
				},
			},
		},
	}
}

// Search filters the catalog by query text and optional category.
func Search(query, category string) []CatalogEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	cat := strings.ToLower(strings.TrimSpace(category))
	var out []CatalogEntry
	for _, item := range OfficialCatalog() {
		if cat != "" && cat != "all" {
			matchedCat := false
			for _, c := range item.Categories {
				if strings.EqualFold(c, cat) {
					matchedCat = true
					break
				}
			}
			if !matchedCat {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(item.ID + " " + item.Name + " " + item.Description)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, item)
	}
	if out == nil {
		out = []CatalogEntry{}
	}
	return out
}

// FindByID finds a catalog plugin by ID.
func FindByID(id string) (CatalogEntry, bool) {
	for _, item := range OfficialCatalog() {
		if item.ID == id {
			return item, true
		}
	}
	return CatalogEntry{}, false
}
