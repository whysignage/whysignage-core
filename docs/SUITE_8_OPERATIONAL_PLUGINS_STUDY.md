# WhySignage v2.38 — Competitive Benchmark & Technical Architecture: Suite of 8 Operational Plugins + Central Entitlements + Easy/Pro Mode

## 1. Executive Summary

La Suite degli 8 Plugin Operativi porta in **WhySignage v2.38** i moduli a maggiore ROI operativo e commerciale del mercato Digital Signage & Workplace Experience, mantenendo una rigorosa coerenza architetturale:

1. **Dual-Mode UI (`Easy Mode` & `Pro Mode`):** ogni plugin espone uno switcher istantaneo tra configurazione guidata (3–4 campi, preset pronti, pubblicazione in 3 clic) e controllo granulare (mapping JSON, CSS custom, webhook HMAC, regole condizionali, isteresi, RBAC e telemetria).
2. **Modello Open-Core & Central Entitlements Engine (`pkg/entitlements` + `config/plugin_entitlements.yaml`):**
   - **Self-Hosted / Uso interno aziendale:** **100% sbloccato gratuitamente** senza alcun blocco artificiale (`default_self_hosted: true` per tutte le 16 feature).
   - **Cloud (`cloud.whysignage.com`):** feature-gating flessibile e dichiarativo a livello di singola sotto-funzione (`starter`, `business`, `enterprise`, `addon_auth_proxy`, `addon_dooh_sponsor`), mostrando in UI un badge discreto (`Business` / `Enterprise` / `Add-on`) con CTA di upgrade senza mai nascondere le capacità del software. Nessuno SKU Stripe viene attivato automaticamente su `whysignage-cloud`.
3. **Offline-First & Zero-Trust Post-Quantum:** nessuna API key viene mai esposta al browser o al player. Tutti i feed esterni passano attraverso il backend Go protetto anti-SSRF (`netguard`), vault segreti cifrati (`AES-256-GCM` / ChaCha20-Poly1305), digest **SHA-256** e consegna nel manifest firmato ibrido **Ed25519 + ML-DSA-65** (`SignedEnvelopeV2`).

---

## 2. Benchmark Competitivo Mondiale (Prezzi & Funzionalità)

| Categoria / Plugin | Concorrenti Principali | Prezzi Mercato (2025–2026) | Posizionamento WhySignage (Self-Hosted / Cloud) |
| :--- | :--- | :--- | :--- |
| **1. `sheets-sync`** (Live Sheets / Excel / CSV) | ScreenCloud Dashboards, Yodeck Google Sheets App, OptiSigns | $20–$30 / schermo / mese (tier Pro) | **Self-Hosted:** Gratis illimitato. **Cloud:** Base in `Starter` (fino a 200 righe + filtro esaurito), OAuth/privati + regole condizionali in `Business`. |
| **2. `auth-dashboard-proxy`** (Grafana / Power BI / Intranet Proxy) | Fugo TV Dashboards, TelemetryTV WebAuth, ScreenCloud Dashboards | $20–$35 / schermo / mese (solo Enterprise) | **Self-Hosted:** Gratis con vault `AES-256-GCM`. **Cloud:** Header Token/API Key in `Business`; Snapshotter SSO / Smart TV fallback in `Enterprise` o add-on `addon_auth_proxy`. |
| **3. `room-signage`** (ICS / CalDAV & QR Booking) | Robin, Envoy Rooms, Appspace, Joan | $8–$25 / sala / mese ($96–$300 / anno per sala) | **Self-Hosted:** Gratis (risparmio fino a $3.000/anno su 10 sale). **Cloud:** Timeline ICS 24h in `Starter`; QR Instant Book 15/30/60m + Privacy Mode in `Business`. |
| **4. `emergency-override`** (Webhook / CAP / MQTT + Audio Mute) | Singlewire InformaCast, Alertus, Raydiant Emergency | $15–$40 / endpoint / mese + setup | **Self-Hosted:** Gratis con silenzio **Radio Granellìk** In-Store automatico. **Cloud:** Manuale + Webhook HMAC in `Starter`; feed CAP + MQTT multi-zona in `Business`. |
| **5. `quick-store-remote`** (Mobile PIN Override PWA) | Raydiant Remote, Look Quick Message, Navori Mobile | $15–$29 / schermo / mese | **Self-Hosted:** Gratis multi-PIN. **Cloud:** 3 preset con PIN 4–6 cifre in `Starter`; testo libero + multi-PIN staff + audit in `Business`. |
| **6. `social-reviews`** (Google Places / Feed + QR Recensioni) | Taggbox Display ($29–$99/m), EmbedSocial, Yodeck Reviews | $20–$99 / mese | **Self-Hosted:** Gratis con QR offline SVG. **Cloud:** Feed/manuale 4–5 stelle (max 20) in `Starter`; auto-sync, moderazione & badge media globale in `Business`. |
| **7. `sponsor-sov`** (Slot Sponsor & Report Inserzionisti DOOH) | Broadsign, Vistar, Signagelive PoP Reports | $25–$60 / schermo / mese (moduli DOOH dedicati) | **Self-Hosted:** Gratis su Proof-of-Play reale. **Cloud:** Tagging SoV interno in `Business`; portale inserzionista white-label tokenizzato + export CSV/PDF in `Enterprise` o add-on `addon_dooh_sponsor`. |
| **8. `weather-triggers`** (Regole Meteo-Trigger con Isteresi) | Navori QL Rules, Scala Dynamic Triggers | Tier Enterprise ($30+/schermo/mese) | **Self-Hosted:** Gratis su snapshot `weather_configs`. **Cloud:** Fino a 2 regole per device in `Starter`; matrice `AND/OR` illimitata + isteresi configurabile in `Business`. |

---

## 3. Matrice Completa Entitlements (`config/plugin_entitlements.yaml`)

| Plugin ID | Feature Key | Self-Hosted | Cloud Min Tier | Add-on Alternativo |
| :--- | :--- | :---: | :---: | :---: |
| `com.whysignage.sheets-sync` | `sheets-sync:base` | Sbloccato | `starter` | — |
| `com.whysignage.sheets-sync` | `sheets-sync:private_oauth_and_rules` | Sbloccato | `business` | — |
| `com.whysignage.auth-dashboard-proxy` | `auth-dashboard-proxy:header_token` | Sbloccato | `business` | — |
| `com.whysignage.auth-dashboard-proxy` | `auth-dashboard-proxy:headless_snapshot_sso` | Sbloccato | `enterprise` | `addon_auth_proxy` |
| `com.whysignage.room-signage` | `room-signage:ics_standard` | Sbloccato | `starter` | — |
| `com.whysignage.room-signage` | `room-signage:qr_instant_book` | Sbloccato | `business` | — |
| `com.whysignage.emergency-override` | `emergency-override:manual_and_webhook` | Sbloccato | `starter` | — |
| `com.whysignage.emergency-override` | `emergency-override:cap_mqtt_multizone` | Sbloccato | `business` | — |
| `com.whysignage.quick-store-remote` | `quick-store-remote:basic_presets` | Sbloccato | `starter` | — |
| `com.whysignage.quick-store-remote` | `quick-store-remote:custom_cards_and_multi_pin` | Sbloccato | `business` | — |
| `com.whysignage.social-reviews` | `social-reviews:manual_and_feed` | Sbloccato | `starter` | — |
| `com.whysignage.social-reviews` | `social-reviews:auto_sync_and_moderation` | Sbloccato | `business` | — |
| `com.whysignage.sponsor-sov` | `sponsor-sov:basic_tagging` | Sbloccato | `business` | — |
| `com.whysignage.sponsor-sov` | `sponsor-sov:client_portal_and_pdf` | Sbloccato | `enterprise` | `addon_dooh_sponsor` |
| `com.whysignage.weather-triggers` | `weather-triggers:single_rule` | Sbloccato | `starter` | — |
| `com.whysignage.weather-triggers` | `weather-triggers:advanced_matrix` | Sbloccato | `business` | — |

---

## 4. Sicurezza & Offline-First

- **Anti-SSRF (`pkg/netguard`):** validazione IP/hostname su ogni URL esterna (`sheets-sync`, `auth-dashboard-proxy`, `room-signage` ICS, `social-reviews`), timeout HTTP 10s, limite payload 5 MB.
- **Cifratura Segreti (`AES-256-GCM` + AAD per workspace/risorsa):** tutte le API key, Bearer token, cookie e webhook secret di `auth-dashboard-proxy` ed `emergency-override` vengono cifrati nel DB con chiave derivata SHA-256 e AAD `<workspace_id>:<resource_id>`. Nessun segreto viene mai serializzato verso dashboard o player.
- **Anti Brute-Force PIN (`quick-store-remote`):** hash Argon2id sui PIN 4–6 cifre e rate limiter dedicato (max **5 tentativi / 15 minuti** per coppia IP + token corto -> HTTP `429 Too Many Requests`).
- **Webhook Autenticati (`emergency-override`):** verifica a tempo costante (`hmac.Equal`) dell'header `X-WhySignage-Signature` HMAC-SHA256.
- **Continuità Offline & Orologio Locale:** i dati di `sheets-sync`, `room-signage` (timeline 24h) e `social-reviews` (recensioni + QR SVG) sono inclusi nei `DataSources` del manifest firmato PQC con `payload_sha256`. I widget SDK memorizzano l'ultimo payload valido in `localStorage` e il widget `room-signage` calcola lo stato *Libera/Occupata* in tempo reale dall'orologio locale anche senza connettività.
- **Audio Layer & Radio Granellìk:** all'attivazione di un'allerta di emergenza (`priority = PriorityEmergency / effective_priority = 999`), il server invia `emergency_alert` + `audio_mute` ai player Flutter e Web/Smart TV, silenziando istantaneamente lo stream in-store fino al comando `emergency_cleared`.
