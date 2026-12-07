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
			Name:             "Weather Pro · Multi-Provider Free & BYO Key",
			Version:          "2.35.0",
			Description:      "Meteo multi-provider ad uso commerciale gratuito (MET Norway CC BY 4.0, DWD Bright Sky, NOAA) + connettori BYO Key (OpenWeatherMap, WeatherAPI, Tomorrow.io, Open-Meteo Commercial, AccuWeather, Visual Crossing), 5 layout e 14 lingue.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets", "utilities"},
			VerifiedOfficial: true,
			Changelog:        "v2.35.0: aggiunti provider commerciali gratuiti MET Norway/Bright Sky/NOAA, BYO API Keys, cache server-side configurabile, 5 layout e 14 lingue con supporto RTL.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.weather-widget",
				Name:           "Weather Pro · Multi-Provider Free & BYO Key",
				Version:        "2.35.0",
				Description:    "Commercial-friendly multi-provider weather widget (MET Norway, Bright Sky, NOAA + BYO keys).",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"widgets", "utilities"},
				Permissions:    []string{"network.http", "storage.kv", "locale.set"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{
						Entrypoint: "dashboard/index.html",
						HeightPX:   540,
					},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "2.28.0",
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
		{
			ID:               "com.whysignage.wayfinder",
			Name:             "Wayfinder Multi-Floor & Mobile QR",
			Version:          "1.0.0",
			Description:      "Mappa interattiva multi-piano con calcolo percorso A*, filtro accessibilita PMR/ascensori e handoff QR verso PWA mobile.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"wayfinder", "widgets"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 3 con motore A* multi-piano e PWA QR.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.wayfinder",
				Name:           "Wayfinder Multi-Floor & Mobile QR",
				Version:        "1.0.0",
				Description:    "Mappa interattiva multi-piano A* con QR PWA.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.3.0",
				Categories:     []string{"wayfinder", "widgets"},
				Permissions:    []string{"wayfinder.open", "locale.set", "events.emit", "storage.kv"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{Entrypoint: "dashboard/index.html", HeightPX: 720},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.3.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.home-assistant",
			Name:             "Home Assistant MQTT Auto-Discovery",
			Version:          "1.0.0",
			Description:      "Espone ogni player WhySignage su MQTT con Auto-Discovery Home Assistant (stato, HDMI e alert).",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"integrations", "utilities"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 3 con client MQTT 3.1.1 puro Go.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.home-assistant",
				Name:           "Home Assistant MQTT Auto-Discovery",
				Version:        "1.0.0",
				Description:    "Bridge MQTT Home Assistant Auto-Discovery.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.3.0",
				Categories:     []string{"integrations", "utilities"},
				Permissions:    []string{"network.http", "events.emit", "playlist.switch", "storage.kv"},
				Layers: plugin.Layers{
					BackendWASM: &plugin.BackendWASMLayer{
						Entrypoint:    "backend/ha_bridge.wasm",
						SHA256:        "4340b93b1c5d35f00db6b6222aa3249818e0de4223638f58a93dde8ef5b89a02",
						MemoryLimitMB: 32,
					},
					DashboardUI: &plugin.DashboardUILayer{Entrypoint: "dashboard/index.html", HeightPX: 480},
				},
			},
		},
		{
			ID:               "com.whysignage.wordpress",
			Name:             "WordPress REST Headlines & Events",
			Version:          "1.0.0",
			Description:      "Importa articoli, avvisi ed eventi da WordPress REST API (/wp-json/wp/v2) con cache locale.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"integrations", "widgets"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 3.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.wordpress",
				Name:           "WordPress REST Headlines & Events",
				Version:        "1.0.0",
				Description:    "Importatore news/eventi WordPress REST.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.3.0",
				Categories:     []string{"integrations", "widgets"},
				Permissions:    []string{"network.http", "storage.kv", "events.emit"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.3.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.nextcloud",
			Name:             "Nextcloud WebDAV Folder Sync",
			Version:          "1.0.0",
			Description:      "Sincronizzazione automatica media da cartelle condivise Nextcloud/WebDAV verso CAS.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"integrations", "utilities"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 3.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.nextcloud",
				Name:           "Nextcloud WebDAV Folder Sync",
				Version:        "1.0.0",
				Description:    "Sync media WebDAV Nextcloud.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.3.0",
				Categories:     []string{"integrations", "utilities"},
				Permissions:    []string{"network.http", "storage.kv", "events.emit"},
				Layers: plugin.Layers{
					BackendWASM: &plugin.BackendWASMLayer{
						Entrypoint:    "backend/nextcloud_sync.wasm",
						SHA256:        "300bda0500f8762c32de28ce70de6d5c100a51f79d151930229db0aa3d8461c2",
						MemoryLimitMB: 32,
					},
					DashboardUI: &plugin.DashboardUILayer{Entrypoint: "dashboard/index.html", HeightPX: 420},
				},
			},
		},
		{
			ID:               "com.whysignage.n8n",
			Name:             "n8n & Node-RED Webhook Triggers",
			Version:          "1.0.0",
			Description:      "Trigger HMAC-SHA256 con protezione replay per workflow n8n e Node-RED.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"integrations", "utilities"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 3.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.n8n",
				Name:           "n8n & Node-RED Webhook Triggers",
				Version:        "1.0.0",
				Description:    "Trigger HMAC replay-safe n8n/Node-RED.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.3.0",
				Categories:     []string{"integrations", "utilities"},
				Permissions:    []string{"events.emit", "playlist.switch", "template.load", "network.http"},
				Layers: plugin.Layers{
					BackendWASM: &plugin.BackendWASMLayer{
						Entrypoint:    "backend/n8n_trigger.wasm",
						SHA256:        "b8e6dfc6fae66c50999a5197cbeb71090c42d3c0cb269eaadd3e4d472bda744e",
						MemoryLimitMB: 24,
					},
				},
			},
		},
		{
			ID:               "com.whysignage.grafana",
			Name:             "Grafana Live KPI Kiosk Embed",
			Version:          "1.0.0",
			Description:      "Incorpora dashboard Grafana kiosk-mode con autenticazione token lato server.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"integrations", "widgets"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 3.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.grafana",
				Name:           "Grafana Live KPI Kiosk Embed",
				Version:        "1.0.0",
				Description:    "Embed Grafana kiosk-mode.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.3.0",
				Categories:     []string{"integrations", "widgets"},
				Permissions:    []string{"network.http", "storage.kv", "locale.set"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.3.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.caldav",
			Name:             "CalDAV / ICS Meeting Room Display",
			Version:          "1.0.0",
			Description:      "Tabellone sale riunioni ed eventi da calendari CalDAV/ICS (Nextcloud, SOGo, Radicale).",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"integrations", "widgets"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 3.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.caldav",
				Name:           "CalDAV / ICS Meeting Room Display",
				Version:        "1.0.0",
				Description:    "Tabellone sale riunioni CalDAV/ICS.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.3.0",
				Categories:     []string{"integrations", "widgets"},
				Permissions:    []string{"network.http", "storage.kv", "locale.set", "events.emit"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.3.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.ai-audience-counter",
			Name:             "AI Edge Anonymous Audience & Dwell Counter",
			Version:          "1.0.0",
			Description:      "Conteggio anonimo presenze e dwell-time GDPR-safe tramite ONNX Runtime / OpenCV locale senza salvataggio biometrico.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"ai-edge"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 4 con privacy-by-design GDPR.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.ai-audience-counter",
				Name:           "AI Edge Anonymous Audience & Dwell Counter",
				Version:        "1.0.0",
				Description:    "Conteggio anonimo presenze e dwell-time GDPR-safe.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"ai-edge"},
				Permissions:    []string{"ai.vision.anonymous", "events.emit", "storage.kv"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{Entrypoint: "dashboard/index.html", HeightPX: 480},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.4.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.ai-voice-kiosk",
			Name:             "Local AI Voice Assistant (Whisper / Ollama)",
			Version:          "1.0.0",
			Description:      "Assistente vocale offline su totem per comandi Wayfinder e cambio lingua senza invio audio in cloud.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"ai-edge", "widgets"},
			VerifiedOfficial: true,
			Changelog:        "Rilascio Fase 4.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.ai-voice-kiosk",
				Name:           "Local AI Voice Assistant (Whisper / Ollama)",
				Version:        "1.0.0",
				Description:    "Assistente vocale offline locale.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"ai-edge", "widgets"},
				Permissions:    []string{"ai.voice.local", "wayfinder.open", "events.emit", "locale.set"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "0.4.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.clock",
			Name:             "Orologio Analogico & Digitale",
			Version:          "1.0.0",
			Description:      "Widget orologio offline personalizzabile (analogico, digitale, ibrido) per zone e playlist.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets", "clock"},
			VerifiedOfficial: true,
			Changelog:        "Quadranti analogico/digitale/ibrido, fuso orario, formato 12h/24h, secondi e data.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.clock",
				Name:           "Orologio Analogico & Digitale",
				Version:        "1.0.0",
				Description:    "Widget orologio ad alta precisione sincronizzato NTP/SNTP assegnabile sia come item di playlist sia come contenuto fisso di zona.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"widgets", "clock"},
				Permissions:    []string{"clock.render", "locale.set"},
				Layers: plugin.Layers{
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/clock.html",
						OfflineBundle: true,
						SDKVersion:    "0.4.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.radio-granellik",
			Name:             "Radio Granellìk In-Store",
			Version:          "2.28.0",
			Description:      "Integrazione gratuita ufficiale Radio In-Store per Radio Granellìk (Canale Negozi Free + canali Pro a tema e Smart Feed Track-by-Track) con widget Now Playing.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"audio", "widgets", "integrations"},
			VerifiedOfficial: true,
			Changelog:        "Canale Negozi Free pronto all'uso, supporto canali Pro tematici, Smart Feed Track-by-Track e widget visivo Now Playing.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.radio-granellik",
				Name:           "Radio Granellìk In-Store",
				Version:        "2.28.0",
				Description:    "Official free In-Store Radio integration for Radio Granellìk (Canale Negozi Free + Pro channels & Smart Feed) with live Now Playing widget.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"audio", "widgets", "integrations"},
				Permissions:    []string{"zone.audio", "events.emit", "storage.kv", "network.http"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{
						Entrypoint: "dashboard/index.html",
						HeightPX:   640,
					},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "2.28.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.queue",
			Name:             "Smart Queue & QR Ticket (Elimina Code)",
			Version:          "2.32.0",
			Description:      "Sistema elimina code professionale con QR Code mobile check-in, postazioni multi-sportello, TTS vocale e supporto 14 lingue.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets", "utilities"},
			VerifiedOfficial: true,
			Changelog:        "Gestione multi-sede, check-in QR anti-abuso HMAC, SSE real-time, tabellone sala d'attesa fullscreen/compact e 14 lingue.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.queue",
				Name:           "Smart Queue & QR Ticket",
				Version:        "2.32.0",
				Description:    "Professional QR Queue Management display widget and dashboard integration.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"widgets", "utilities"},
				Permissions:    []string{"events.emit", "storage.kv", "network.http", "locale.set"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{
						Entrypoint: "dashboard/index.html",
						HeightPX:   520,
					},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "2.28.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.menu",
			Name:             "Smart Digital Menu, Featured Board & Table Ordering",
			Version:          "2.33.0",
			Description:      "Menu digitale professionale con vetrina prodotti in evidenza sui monitor, QR scaricabili (generale + per tavolo), link/embed per sito web, ordini al tavolo con consegna per singolo piatto, sconti/offerte e supporto 14 lingue.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets", "utilities", "hospitality"},
			VerifiedOfficial: true,
			Changelog:        "Menu digitale multilingua (14 lingue + RTL), board monitor Featured/Split, QR SVG/PNG scaricabili, embed sito web, ordini tavolo, tracciamento consegne per piatto e motore promozioni.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.menu",
				Name:           "Smart Digital Menu & Table Ordering",
				Version:        "2.33.0",
				Description:    "Professional QR Digital Menu, Featured Monitor Board, Website Embed & Table Ordering widget.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"widgets", "utilities", "hospitality"},
				Permissions:    []string{"events.emit", "storage.kv", "network.http", "locale.set"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{
						Entrypoint: "dashboard/index.html",
						HeightPX:   560,
					},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "2.28.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.qr-hub",
			Name:             "Dynamic QR Hub, Wi-Fi Portal & Lead Forms",
			Version:          "2.34.0",
			Description:      "QR code dinamici immutabili (/q/{code}): cambia destinazione (URL+UTM, contenuti signage, form contatti, Wi-Fi ospiti, vCard .vcf) senza ristampare i QR cartacei. Statistiche backoffice ed esportazione CSV.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets", "utilities", "marketing"},
			VerifiedOfficial: true,
			Changelog:        "v2.34.0: shortlink immutabili, modali Facile & Avanzato, portale Wi-Fi ospiti, lead form 14 lingue, vCard .vcf e metriche scansioni.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.qr-hub",
				Name:           "Dynamic QR Hub & Portal",
				Version:        "2.34.0",
				Description:    "Dynamic immutable QR codes for URLs, signage content, guest Wi-Fi, lead forms and vCards.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"widgets", "utilities", "marketing"},
				Permissions:    []string{"events.emit", "storage.kv", "network.http", "locale.set"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{
						Entrypoint: "dashboard/index.html",
						HeightPX:   540,
					},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "2.28.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.airport-fids",
			Name:             "Airport FIDS & Solari Split-Flap Board",
			Version:          "2.36.0",
			Description:      "Tabellone arrivi/partenze aeroportuali per hotel, lounge e reception con animazione autentica Solari a lettere rotanti (Split-Flap + suono meccanico opzionale), feed gratuito Avinor XML, simulatore locale, navette hotel manuali e connettori BYO.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets", "utilities", "hospitality"},
			VerifiedOfficial: true,
			Changelog:        "v2.36.0: animazione Split-Flap 3D stile Solari Udine, directory 80+ aeroporti, feed Avinor open data + connettori BYO Key, voli/navette manuali, SSE live e 14 lingue + RTL.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.airport-fids",
				Name:           "Airport FIDS & Solari Split-Flap Board",
				Version:        "2.36.0",
				Description:    "Airport arrivals/departures board with Solari Split-Flap animation, Avinor free feed, hotel shuttle rows and 14 locales.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"widgets", "utilities", "hospitality"},
				Permissions:    []string{"events.emit", "storage.kv", "network.http", "locale.set"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{
						Entrypoint: "dashboard/index.html",
						HeightPX:   560,
					},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "2.28.0",
					},
				},
			},
		},
		{
			ID:               "com.whysignage.ai-studio",
			Name:             "AI Creative Studio (BYO Account / OAuth / API)",
			Version:          "2.37.0",
			Description:      "Genera immagini Text-to-Image & Image-to-Image (16:9, 9:16, 1:1, 4:3, 3:4, 21:9, 32:9) usando gli account/API AI aziendali già pagati (OpenAI OAuth/API, Google Vertex AI OAuth/SA, Gemini API, Azure OpenAI, FLUX, Ideogram v3, Recraft v3, Stability, OpenRouter o GPU Locale) con ingest diretto in Media Library e Palinsesti.",
			Author:           "WhySignage Team",
			License:          "MIT",
			Categories:       []string{"widgets", "utilities", "ai"},
			VerifiedOfficial: true,
			Changelog:        "v2.37.0: BYO Google/OpenAI/Azure/FLUX/Ideogram/Recraft/Stability/Local-GPU con OAuth 2.0 PKCE, ritaglio Pure-Go sui formati monitor, Img2Img da media esistenti, quote Admin->Editor e 14 lingue.",
			Manifest: plugin.Manifest{
				ID:             "com.whysignage.ai-studio",
				Name:           "AI Creative Studio (BYO API & OAuth)",
				Version:        "2.37.0",
				Description:    "BYO subscription/API AI image studio for digital signage formats with direct Media & Playlist publishing.",
				Author:         "WhySignage Team",
				License:        "MIT",
				MinCoreVersion: "0.4.0",
				Categories:     []string{"widgets", "utilities", "ai"},
				Permissions:    []string{"events.emit", "storage.kv", "network.http", "locale.set"},
				Layers: plugin.Layers{
					DashboardUI: &plugin.DashboardUILayer{
						Entrypoint: "dashboard/index.html",
						HeightPX:   560,
					},
					ClientWidget: &plugin.ClientWidgetLayer{
						Entrypoint:    "widget/index.html",
						OfflineBundle: true,
						SDKVersion:    "2.28.0",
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
