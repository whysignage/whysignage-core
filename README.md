# WhySignage Core (`whysignage-core`) — v2.28.0

Piattaforma backend, MCP/A2A Agentic Control Plane, Relay Rendezvous E2E, LAN Edge Cache, Supervisor Daemon e Web Console (**AGPLv3**) per **WhySignage — Open-Source Multi-Zone Digital Signage**.

## Moduli Principali
- [`pkg/`](./pkg): Librerie Go pure (`CGO_ENABLED=0`) per crittografia Ed25519/X25519, protocollo manifest & Epoch sync, CAS locale & S3 SigV4, throttling banda, NTP/SNTP, Wazero WASM (`ws_log`, `ws_kv_*`, `ws_emit_event`, `ws_http_fetch_ex`, `ws_mqtt_publish`, `ws_ingest_media`), Wayfinder A\* multi-piano, MQTT 3.1.1, Data-Bound parser, DOOH SoV/VAST, Videowall Bezel, Tag Expression, SSRF Netguard e Enterprise SSO/JWKS/License.
- [`server/`](./server): Server centrale (`whysignage-server`) + CLI MCP bridge (`whysignage-mcp`) SQLite/PostgreSQL con Zero-Trust Pairing, RBAC 6 ruoli + Zone Approver, Approval Quorum & Quick-Link, Trigger HMAC/CAP 1.2/MQTT/CalDAV/HID/Edge-AI, Transcoding FFmpeg/Gotenberg, Authenticated Dashboards (Chromium CDP), Multi-Output Display Routing, Smart Playlists, Multi-Tenancy & White-Label, SSO (OIDC/SAML/LDAP), Plugin Store, OTA firmato Ed25519, MCP Streamable HTTP (`2025-03-26`) & A2A Zero-Trust Agent Control Plane, e `/metrics` Prometheus.
- [`relay/`](./relay): Nodo Rendezvous E2E (`whysignage-relay`) con fair-use throttling non bloccante su frame media (controllo/emergenza prioritari).
- [`edgecache/`](./edgecache): Proxy LAN (`whysignage-edge-cache`) con CAS locale verificato, HTTP Range pass-through, bearer auth (`EDGECACHE_AUTH_TOKEN`) e deduplicazione `singleflight`.
- [`supervisor/`](./supervisor): Daemon client (`whysignage-helper`) con Pre-Playback Gate, watchdog, PTY shell remoto & bundle diagnostico, Windows SCM, power HDMI-CEC/DDC-CI e OTA atomico A/B.
- [`web/`](./web): Dashboard React + TypeScript + Tailwind CSS + Konva.js + MapLibre incorporata nel binario Go (`14` lingue con supporto RTL per `ar`/`he`).
- [`deploy/`](./deploy) & [`docs/`](./docs): Stack locale e produzione con TLS Caddy, PostgreSQL, MinIO S3, Helm Chart Kubernetes, Appliance A/B e systemd/launchd/Windows SCM.

## Quickstart Sviluppo
```bash
cd web && npm ci && npm run build && cd ..
make test-go
go run ./server/cmd/whysignage-server
```

## Deploy Produzione (`docker-compose.prod.yml`)
Vedi [`docs/PRODUCTION_DEPLOY.md`](./docs/PRODUCTION_DEPLOY.md).
