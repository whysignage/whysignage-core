# WhySignage Core (`whysignage-core`) — v1.0.0

Piattaforma backend, Relay Rendezvous E2E, LAN Edge Cache, Supervisor Daemon e Web Dashboard (**AGPLv3**) per **WhySignage — Open-Source Multi-Zone Digital Signage**.

## Moduli Principali
- [`pkg/`](./pkg): Librerie Go pure (`CGO_ENABLED=0`) per crittografia Ed25519/X25519, protocollo manifest & Epoch sync, CAS locale & S3 SigV4, throttling banda, NTP, Wazero WASM, Wayfinder A\* multi-piano, MQTT 3.1.1 Home Assistant, Data-Bound parser, Videowall Bezel e Enterprise SSO/JWKS/License.
- [`server/`](./server): Server centrale SQLite/PostgreSQL con Zero-Trust Pairing, RBAC 6 ruoli, Approval Quorum, Trigger HMAC/CAP 1.2, Connettori Open-Source, Multi-Tenancy, White-Label, SSO (OIDC/SAML/LDAP), Plugin Store (14 plugin ufficiali), OTA firmato Ed25519 e `/metrics` Prometheus.
- [`relay/`](./relay): Nodo Rendezvous E2E (`whysignage-relay`) con fair-use throttling Tier 1/2.
- [`edgecache/`](./edgecache): Proxy LAN (`whysignage-edge-cache`) con CAS locale verificato e deduplicazione `singleflight`.
- [`supervisor/`](./supervisor): Daemon client (`whysignage-helper`) con Pre-Playback Gate, watchdog, power HDMI-CEC/DDC-CI e OTA atomico A/B.
- [`web/`](./web): Dashboard React + TypeScript + Tailwind CSS + Konva.js + MapLibre incorporata nel binario Go (`it`/`en`/`ar` RTL).
- [`deploy/`](./deploy) & [`docs/`](./docs): Stack locale e produzione con TLS Caddy, PostgreSQL, MinIO S3, systemd e guida operativa.

## Quickstart Sviluppo
```bash
cd web && npm ci && npm run build && cd ..
go test -race ./pkg/... ./server/... ./relay/... ./supervisor/... ./edgecache/...
go run ./server/cmd/whysignage-server
```

## Deploy Produzione (`docker-compose.prod.yml`)
Vedi [`docs/PRODUCTION_DEPLOY.md`](./docs/PRODUCTION_DEPLOY.md).
