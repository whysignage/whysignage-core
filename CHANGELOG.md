# Changelog — WhySignage Core

## v2.29.0 (2026-12-04)
### Managed Workspace Policy Hook, Agency White-Label Binding, Brand Identity & Multi-Arch Container Builds
- **Managed Workspace Policy & Agency White-Label Hook (`pkg/hooks/remote_workspace.go`, `server/internal/api/`, `server/internal/db/repository.go`, `server/cmd/whysignage-server/main.go`):** Integrazione opzionale via `WORKSPACE_POLICY_URL` / `WORKSPACE_POLICY_SECRET`, endpoint interno di provisioning workspace admin-only (`POST /internal/workspace-provision`) con registrazione automatica sul relay tunnel e rollback su errore, blocco scritture HTTP `402` quando `billing_active=false` (mantenendo operativi endpoint di lettura e distribuzione manifest/blob firmati Ed25519 ai player) e binding workspace HMAC-SHA256 per domini personalizzati su `/api/v1/branding`, `/api/v1/auth/login` e richieste autenticate.
- **Web Console (`web/src/App.tsx`, `web/src/components/AuthView.tsx`):** Collegamenti opzionali `/cloud/billing` e `/cloud/signup` quando la policy managed workspace è attiva (con `/cloud/signup` nascosto sui domini personalizzati white-label).
- **Brand Identity & Community Relay (`brand/`, `web/public/`, `deploy/`):** Nuovi loghi e icone WhySignage per tema chiaro/scuro (PR #24) e configurazione predefinita Community Relay per l’avvio rapido self-hosted.
- **Multi-Arch Container Builds (`deploy/Dockerfile.*`, `.github/workflows/release.yml`):** Stage di build cross-compilati nativamente (`--platform=$BUILDPLATFORM`) per immagini GHCR `linux/amd64` + `linux/arm64` più veloci e affidabili e generazione automatica delle note di rilascio GitHub.

## v2.28.0 (2026-11-29)
### Spec v1.4 & Addendum Final Closure, Grayscale Dark Identity, PostgreSQL 028 Fix, Relay Non-Blocking QoS, Multi-OS Packaging & Full 14-Locale UI
- **Database & Blob Security (`server/internal/db`, `server/internal/api`):** Allineata migrazione PostgreSQL `028_v227_agentic_palinsesto.sql` a `INTEGER` (`require_signature`, `agents_frozen`), corretto `WorkspaceReferencesSHA256` per `ota_releases.binary_sha256`, `wayfinder_buildings.graph_json`, `installed_plugins.wasm_sha256` e `plugin_assets.sha256`; backfill idempotente dei nuovi permessi RBAC sui ruoli di sistema aggiornati.
- **Worker, AuthWeb, SMTP & SSRF Hardening (`server/internal/workers`, `server/internal/notify`, `server/internal/integrations`):** Riabilitata cattura Headless Chromium CDP su AuthWeb, aggiunto supporto implicito TLS (porta `465`/`SMTP_TLS`) e `STARTTLS` su `SendEmail`, propagato `TargetTagExpr` nei trigger MQTT/CalDAV/CAP/Feed/Edge-AI e `triggerMatchesDevice` su HID, applicata validazione SSRF `netguard` su `SyncTriggerFeedsAll`, `FetchCalDAVEvents` e `checkHTTPHealthEndpoint`, riattivato fast-path `ffprobe` pass-through e progress live in `ProcessTranscodeJobs`.
- **Supervisor & Relay (`supervisor/`, `relay/internal/hub`):** Implementato Windows Service Control Manager (`golang.org/x/sys/windows/svc`), env fallback `HELPER_LISTEN_ADDR`, fix double-counting `virtualSlewMs` su `/api/sync/status`, guard `WHYSIGNAGE_DISABLE_REMOTE_SHELL=1` su PTY `/local/v1/shell/pty/open`, coda media non-bloccante sul Relay affinché i frame di controllo/emergenza non restino in coda dietro chunk media throttled.
- **WASM Runtime & Store Assets (`pkg/plugin/runtime.go`, `server/internal/pluginstore/assets.go`):** Aggiunti host import `ws_mqtt_publish` e `ws_ingest_media`, export `plugin_on_event` su moduli ufficiali e dashboard/widget specializzati per i plugin del catalogo.
- **Web Console & Brand Identity (`web/`):** Icona/logo dark-mode in scala di grigi (`#F2F4F7`/`#9CA3AF` su `#0A0B0D`), favicon multi-risoluzione BMP/DIB + `safari-pinned-tab.svg` per Safari, publishing tag-expression-only senza device espliciti, wiring `edge_cache_token`, POI editor 14 lingue, timezone-safe `OverridesView`, contrasto Light Mode (`orange-300`, `violet-200`, `ws-backdrop`, `ws-keep-white`) e accessibilità `aria-*`/`role="dialog"`.
- **Infra, CI/CD & Docs:** Aggiunto `whysignage-mcp` al `Makefile`/CI/Release, job CI PostgreSQL 16 + `Dockerfile.edge-cache`, corretto port/env `RELAY_PORT: 8443` sull'Helm chart, fissato `install-linux.sh` e allineati slot appliance.

## v2.27.0 (2026-11-29)
- Piano di controllo agentico Zero-Trust (MCP Streamable HTTP `2025-03-26`, SSE, A2A JSON-RPC, bridge CLI `whysignage-mcp`, firme HMAC-SHA256, simulate/stage/commit/rollback, kill-switch workspace) e supporto completo 14 lingue (`it`, `en`, `ar`, `he`, `es`, `fr`, `de`, `pt-PT`, `pt-BR`, `pl`, `ru`, `zh`, `hi`, `ja`).

## v2.18.0 – v2.26.0 (2026-11-27 – 2026-11-29)
- Hardening sicurezza end-to-end, PostgreSQL parity `001`–`027`, shell PTY remota & bundle diagnostico, DOOH SoV + VAST/OpenRTB backfill, Authenticated Dashboards, multi-output display routing, tag expressions & smart playlists, transcoding FFmpeg/Gotenberg, Edge AI & hardware trigger, videowall bezel & sync epoch, USB appliance provisioning.

## v1.6.0 (2026-11-26)
### Server SNTP v4 Integrato, Bridge OTA A/B Atomico e Controllo OTA Remoto
- **Server SNTP v4 Opzionale Integrato (`pkg/ntp/server.go`, `server/cmd/whysignage-server/main.go`):** Attivabile via variabile `SNTP_LISTEN_ADDR` (es. `:123` / `127.0.0.1:18123`) per sincronizzazione orologio NTP locale in flotte LAN/air-gapped senza dipendenza da internet.
- **Bridge HTTP OTA A/B Supervisor (`supervisor/internal/daemon/cache_server.go`):** Nuovi endpoint `GET /local/v1/ota/status` e `POST /api/ota/apply` + `POST /local/v1/ota/apply` con verifica firma Ed25519 rispetto alla chiave pinnata del server e promozione atomica sullo slot inattivo.
- **Dashboard Web (`DevicesView.tsx`):** Pulsante **"Verifica OTA"** (`check_ota`) per attivare da remoto controllo e applicazione OTA su ogni dispositivo approvato.

## v1.5.0 (2026-11-26)
### Chiusura End-to-End Specifica Tecnica: Manifest Power/Bandwidth, Geocoding Flotta, Log Errori, i18n RTL & Installer OS
- **Manifest Esteso & Automazione Client (`pkg/protocol/manifest.go`, `router.go`):** Inclusione automatica di `bandwidth_policy` (finestra/banda) e `power_schedule` (normalizzato `wake_hhmm`/`sleep_hhmm`) nel manifest firmato Ed25519.
- **Geocoding Indirizzi & Event Log Dispositivo (`v15_handlers.go`):** Nuovi endpoint `GET /api/v1/fleet/geocode` (OpenStreetMap Nominatim proxy configurabile) e `GET /api/v1/devices/{id}/events` con filtri per device su `audit_logs` (es. `TAMPER_DETECTED`).
- **Wayfinder Mobile PWA Multilingua RTL (`phase3_handlers.go`):** Supporto `?locale=it|en|ar`, selettore lingua interattivo, layout `dir="rtl"` per arabo e traduzione dinamica dei POI (`i18n_names`).
- **Web Console Completa (`TemplateEditorView.tsx`, `FleetMapView.tsx`, `DevicesView.tsx`, `WayfinderEditorView.tsx`):** Preset layout 1/2/3/4 zone con Undo/Redo, ricerca indirizzo geocoding, comandi manuali `Schermo ON/OFF` HDMI-CEC, pannello **Log Errori & Eventi Recenti** e editor traduzioni `EN`/`AR` sui POI Wayfinder.
- **Servizi OS Nativi Supervisor:** Aggiunti manifesti [com.whysignage.helper.plist](deploy/launchd/com.whysignage.helper.plist) (`launchd` macOS) e [install-helper-service.ps1](deploy/windows/install-helper-service.ps1) (Windows Service).

## v1.4.0 (2026-11-26)
### Completamento Specifiche Tecniche: Template Dayparting, Pacchetti HTML5 Offline, Telemetria SoC & Analytics Wayfinder
- **Template-Switching Dayparting (`007_v14.sql`, `v14_handlers.go`, `OverridesView.tsx`):** Endpoint `GET/POST/DELETE /api/v1/template-schedules`, propagazione di `extra_templates` + `template_schedules` nel manifest firmato, funzione deterministica `ResolveActiveTemplate` in `pkg/protocol` e pannello UI in `OverridesView.tsx`.
- **Pacchetti HTML5 Offline `.ZIP` (`v14_repo.go`, `v14_handlers.go`, `MediaView.tsx`):** Upload con estrazione in CAS su `POST /api/v1/media/html5-zip`, serving isolato CSP/SAMEORIGIN su `/api/v1/media/html5/{id}/{path...}` e `/api/v1/device/html5/{id}/{path...}`.
- **Configurazione Hardware Estesa & Telemetria SoC/Supervisor (`v12_handlers.go`, `supervisor/internal/daemon/cache_server.go`, `FleetMapView.tsx`, `DevicesView.tsx`):** Supporto `device_config.resolution` + `ntp_server`, endpoint supervisor `/local/v1/telemetry` (`soc_temp_c`, `memory_free_mb`, `ntp_offset_ms`) + `PUT /local/v1/ntp-server`, warning `high_temp` nella Fleet Map e pannello telemetria/override rapido.
- **Analytics Wayfinder, Transizioni Playlist & Onboarding:** Logging automatico rotte Wayfinder su `touch_interactions`, Heatmap Zone & Ranking Wayfinder/Deeplink in `AnalyticsOtaView.tsx`, e selettore transizioni (`fade`, `slide`, `none`) in `PlaylistsView.tsx`.

## v1.3.0 (2026-11-26)
### Anteprima Periodica RBAC, Streaming Schermo Real-Time, Dayparting & Bridge Interattivo
- **RBAC Granulare Anteprima & Streaming (`server/internal/rbac`):** Aggiunti i permessi `devices.preview` e `devices.stream` (con `GET /api/v1/rbac/permissions`, `GET /api/v1/auth/me` ed editor permessi interattivo per ruolo in `GovernanceView.tsx`).
- **Anteprima Periodica Schermo Configurabile (`006_v13.sql`, `v12_handlers.go`):** Campo `screenshot_interval_sec` per dispositivo (default `300s`, disabilitabile con `0` o personalizzabile `30–86400s`), propagato nel manifest firmato e selezionabile in `DevicesView.tsx`.
- **Streaming Schermo "In Tempo Reale" On-Demand (`ws/hub.go`, `v13_stream_handlers.go`, `LiveScreenModal.tsx`):** Sessioni stream controllate via `POST /api/v1/devices/{id}/live-stream/{start,stop,status}`, relay `live_frame` via WebSocket con filtro stretto RBAC per ruolo (`BroadcastDashboardPermission` su `devices.stream`) + endpoint HTTP fallback `POST /api/v1/device/live-frame`.
- **Dayparting Playlist & Power Schedule UI:** Filtro `ItemScheduleRule` (`start_date`, `end_date`, `days_of_week`, `start_hhmm`, `end_hhmm`) in `pkg/protocol/playback_priority.go` e pannello Power Schedule HDMI-CEC/DDC in `DevicesView.tsx` + `PlaylistsView.tsx`.

## v1.2.0 (2026-11-26)
### Completamento Operativo, Distribuzione, Quotas & Plugin Registry
- **Telemetria Hardware & Configurazione Remota (`server/internal/api/v12_handlers.go`, `005_v12.sql`):** Endpoint `POST /api/v1/device/telemetry`, `GET/PATCH /api/v1/devices/{id}/config` (`rotation_degrees`, `master_volume`, `bandwidth_kbps`) e propagazione nel manifest firmato Ed25519.
- **Asset Plugin Persistenti, Sandboxed Iframe & Registry Firmato (`pkg/plugin/registry.go`):** Salvataggio in CAS di dashboard/widget HTML5 da `.ZIP`, serving autenticato e isolato CSP su `GET /api/v1/plugins/{id}/assets/{path...}` e `GET /api/v1/device/plugins/{id}/assets/{path...}`, e verifica registry Ed25519 su `POST /api/v1/plugins/registry/verify`.
- **Polling Background iCal/CalDAV & OASIS CAP (`server/internal/workers/scheduler.go`):** Loop periodico automatico per regole trigger `ical`/`caldav` (Priorità 2) e feed XML/JSON `cap` (Priorità 1) con broadcast WebSocket.
- **Portali & Quote Commerciali Rivenditori:** Tabella `tenant_quotas`, enforcement HTTP `402 QUOTA_EXCEEDED` su `max_devices` e `max_storage_mb`, API `/api/v1/enterprise/tenants/{id}/quota` + `/api/v1/enterprise/billing/summary` e pannelli dedicati nella Web Dashboard (`PluginStoreView`, `DevicesView`, `EnterpriseView`).
- **Distribuzione & Release CI/CD:** Helm Chart Kubernetes ([deploy/helm/whysignage/](deploy/helm/whysignage/)), Auto-Installer Linux one-liner ([deploy/install-linux.sh](deploy/install-linux.sh)) e pipeline tag release ([.github/workflows/release.yml](.github/workflows/release.yml)).

## v1.1.0 (2026-11-26)
### Completamento Funzionale Completo (Zero Placeholder)
- **Background Workers (`server/internal/workers`):** Scheduler asincrono integrato nel server per auto-polling dei datasource DataBound (JSON/CSV/RSS) e loop trigger MQTT real-time con broadcast WebSocket.
- **Enterprise Security & Identity (`pkg/enterprise`):** Verifica firma crittografica XML-DSig X.509 (`RSA-SHA256` / `RSA-SHA1`) per SAML 2.0 Assertion e connettore nativo Pure-Go LDAPv3 (`Simple Bind` + LDAPS TLS) per login SSO `/api/v1/auth/sso/ldap/{id}/login`.
- **Notifiche Email SMTP (`server/internal/notify`):** Dispatcher email reale (`STARTTLS`/TLS/Plain) configurabile via env (`SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`) per approvazioni, alert e notifiche.
- **Export Proof-of-Play PDF 1.4 (`server/internal/api/pop_pdf.go`):** Generazione certificati PDF nativi via `GET /api/v1/analytics/proof-of-play?format=pdf`.
- **Plugin Store `.ZIP` Uploader & Wazero Smoke Init (`server/internal/api/plugin_zip.go`):** Endpoint `POST /api/v1/plugins/upload-zip` con validazione manifest, verifica/calcolo SHA-256 WASM e smoke execution reale nel runtime Wazero (`plugin_init`).
- **Web Dashboard v1.1.0 (`web/`):** Editor planimetrie/grafi Wayfinder interattivo basato su **Konva.js** (drag/drop nodi, creazione nodi e archi, upload SVG planimetria), pulsante esportazione PoP PDF, filtro `ai-edge` e uploader Plugin `.ZIP`.
- **Player WebSocket, Dual-Video Sync & Rotazione (`whysignage-player`):** Client WebSocket persistente `/api/v1/ws/device`, pre-buffer video dual-player con micro-correzione rate `0.995x–1.005x`, auto-avanzamento PDF, reset sessione cache WebView e supporto rotazione schermo.

## v1.0.0 (2026-11-26)
### Release Finale di Produzione (Fasi 1–4 + Hardening)
- **Fase 1 (Foundation & Core):** Server Go multi-dialetto (SQLite zero-config / PostgreSQL), CAS SHA-256, manifest firmati Ed25519, Onboarding Zero-Trust con pairing 3-tier via `whysignage-relay` E2E (X25519 + ChaCha20-Poly1305), Web Dashboard Easy Mode + editor Konva.js, Supervisor daemon (`whysignage-helper`) con Pre-Playback Integrity Gate e sync NTP/Epoch (Req. 15).
- **Fase 2 (Governance, Interattività & Osservabilità):** RBAC a 6 ruoli, Ownership zone, Approval Workflow multi-revisore + Webhook notifiche, Contenuti programmati ad orario (Priority 1–5), Fleet Map GeoJSON MapLibre, Live Screenshot remoti, Proof-of-Play JSON/CSV, Touch Analytics, Plugin Store v1 + Wazero WASM, OTA firmato Ed25519 con rollback A/B, i18n RTL (`it`/`en`/`ar`).
- **Fase 3 (Wayfinder, Trigger & Ecosistema Open-Source):** Grafo Wayfinder multi-piano + motore A\* accessibilità PMR + Mobile PWA `/wayfinder/pwa/{id}`, Trigger HMAC-SHA256 anti-replay, OASIS CAP 1.2 XML/JSON Emergency Override, Connettori (Home Assistant MQTT, WordPress REST, Nextcloud WebDAV, CalDAV/ICS, Grafana, n8n), HDMI-CEC / DDC-CI power schedule, Bandwidth throttling & LAN Edge Cache Proxy (`whysignage-edge-cache`), metriche Prometheus `/metrics`.
- **Fase 4 (AI Edge & Enterprise Open Core):** Multi-Tenancy cloud con provisioning e switch contesto JWT, White-Label Branding, Enterprise SSO (OIDC PKCE + SAML 2.0 JIT + LDAP), Licenze firmate Ed25519, Backend S3/MinIO CAS (`AWS4-HMAC-SHA256`), Data-Bound dynamic widgets (JSON/CSV/RSS), Videowall & Bezel Compensation, Telemetria AI Edge GDPR-safe (`400 GDPR_PII_REJECTED`).
- **Hardening v1.0.0:** Verifica JWKS RS256 OIDC + `state` single-use CSRF, JWT `SigningMethodHMAC` pinning, rate limiter brute-force su `/api/v1/auth/login`, HTTP Security Headers, `CORS_ALLOWED_ORIGINS`, stack Docker produzione (`Caddyfile`, `docker-compose.prod.yml`) e unit `systemd`.
