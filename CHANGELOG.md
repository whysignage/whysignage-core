# Changelog — WhySignage Core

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
