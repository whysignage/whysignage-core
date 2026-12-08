# Studio Preventivo — WhySignage Weather Pro (Meteo Multi-Fonte Commerciale, 14 Lingue & Widget Altamente Configurabile)

**Data:** 7 Dicembre 2026  
**Ambito:** `whysignage-core` (`v2.35`) + `whysignage-sdk` (plugin ufficiale aggiornato `com.whysignage.weather-widget` v2.35.0 & `com.whysignage.weather-pro`)

---

## 1. Analisi Licenze Commerciali Fonti Meteo (2025/2026)

Uno degli errori più comuni nel digital signage è usare l'endpoint pubblico gratuito di **Open-Meteo**, i cui termini **vietano esplicitamente l'uso commerciale gratuito** (richiede piano a pagamento da ~$29/m o self-hosting). Abbiamo quindi selezionato fonti verificate **commercialmente utilizzabili a costo zero** + connettori BYO per i servizi esterni più diffusi:

| Provider | Uso Commerciale Gratuito | Chiave API | Copertura & Note |
| :--- | :--- | :--- | :--- |
| **MET Norway (`api.met.no`)** — **Default** | **Sì (CC BY 4.0 / NLOD 2.0)** | No (richiede `User-Agent` + attribuzione) | Copertura globale ad alta precisione (Locationforecast 2.0) |
| **Bright Sky / DWD (`api.brightsky.dev`)** | **Sì (DWD Open Data / MIT)** | No (attribuzione DWD) | Ottima copertura Germania/Europa con wrapper JSON moderno |
| **NOAA / NWS (`api.weather.gov`)** | **Sì (Public Domain USA)** | No | Copertura ufficiale USA |
| **OpenWeatherMap** | **Sì (ODbL fino a 1.000 call/giorno)** | Sì (BYO API Key) | Supporta Current + One Call 3.0 / Forecast |
| **WeatherAPI.com** | **Sì (Free tier con attribuzione)** | Sì (BYO API Key) | Previsioni multi-giorno + UV / qualità aria |
| **Tomorrow.io** | Tier free limitato (500/gg) / Piani pro | Sì (BYO API Key) | Integrazione completa v4 Realtime + Daily |
| **Open-Meteo Commercial / Self-Hosted** | Con abbonamento o istanza propria | Opzionale / Base URL custom | URL base personalizzabile protetta da `netguard` SSRF |
| **AccuWeather / Visual Crossing** | Con account developer / commerciale | Sì (BYO API Key) | Supporto esteso per clienti enterprise già abbonati |

---

## 2. Architettura & Funzionalità

- **Caching Intelligente lato Server (`weather_configs.cached_snapshot_json` + TTL configurabile 10–60 min):** protegge i rate-limit dei provider (1 sola chiamata upstream condivisa tra centinaia di monitor della stessa città) e mantiene il fallback cache in caso di disconnessione temporanea LAN.
- **Icone Vettoriali Custom Inline + Zero Dipendenze CDN:** SVG nitidi animabili (sole, nuvole, pioggia, temporale, neve, nebbia, vento) adatti a monitor 4K e sidebar compatte.
- **5 Layout Altamente Configurabili in 14 Lingue + RTL (`ar`/`he`):**
  1. `fullscreen` (Hero Meteo + Previsione Oraria + 5 Giorni)
  2. `card` (Scheda compatta per lobby hotel / uffici)
  3. `sidebar` (Colonna verticale multizona)
  4. `ticker` (Fascia orizzontale scorrevole inferiore)
  5. `forecast-wall` (Griglia 7 giorni grande formato)
- **Temi & Metriche Personalizzabili:** `glass-dark`, `broadcast-navy`, `daylight`, `minimal-mono`, colori accent/sfondo custom, unità `metric` (°C, km/h, hPa) o `imperial` (°F, mph), orologio 12h/24h, toggle visibilità umidità/vento/percepita/UV/pressione/alba-tramonto.

---

## 3. Strategia Prezzi Consigliata

- **100% GRATUITO e ILLIMITATO** sia in **WhySignage Core (AGPLv3)** sia **incluso in tutti i piani Cloud** (Starter, Business e Agency).
- **Costo vivo vicino a 0 €:** grazie alla cache lato server condivisa e all'uso di fonti CC BY 4.0 / Public Domain (MET Norway, DWD Bright Sky, NOAA) o delle chiavi BYO dell'utente, il margine resta >99% offrendo un vantaggio immediato rispetto alle piattaforme che limitano i widget meteo ai piani Pro.
