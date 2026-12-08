<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/whysignage-logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="brand/whysignage-logo-light.svg">
    <img alt="WhySignage Logo" src="brand/whysignage-logo-light.svg" width="420">
  </picture>
</p>

<h3 align="center">Open-Source Multi-Zone Digital Signage for Linux, Windows, macOS, Android &amp; iOS</h3>

<p align="center">
  <a href="https://github.com/whysignage/whysignage-core/actions/workflows/ci.yml"><img src="https://github.com/whysignage/whysignage-core/actions/workflows/ci.yml/badge.svg" alt="CI Status"></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-AGPLv3%20%2B%20Commercial-blue.svg" alt="License: AGPLv3 + Commercial"></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.26%2B-00ADD8.svg" alt="Go 1.26+"></a>
  <a href="./CHANGELOG.md"><img src="https://img.shields.io/badge/Release-v2.30.0-emerald.svg" alt="Release v2.30.0"></a>
</p>

---

**WhySignage** is a self-hosted, zero-trust, multi-zone digital signage platform built for local-network (LAN), air-gapped, and cloud-relayed screen fleets, secured with **Hybrid Post-Quantum Cryptography v2 (FIPS 203/204)** and built-in **In-Store Radio**. `whysignage-core` houses the pure-Go control plane, Web Console (14 languages with RTL), E2E Relay, LAN Edge Cache, Supervisor Daemon, and MCP/A2A agentic automation plane.

<!-- TODO(pre-public): Add real multi-zone player & WYSIWYG dashboard screenshot/GIF here:
<p align="center">
  <img src="docs/assets/whysignage-multizone-demo.gif" alt="WhySignage Multi-Zone Digital Signage Demo" width="840">
</p>
-->

---

## Quick Start (2 Minutes)

Run the server and embedded Web Console locally with SQLite.

```bash
git clone https://github.com/whysignage/whysignage-core.git
cd whysignage-core
cp .env.example .env
docker compose up -d
```

Open **`http://localhost:8080`** in your browser to access the WhySignage Web Console.

For pairing outside your LAN, enter the **Server ID** from the Web Console in the Player. The Quick Start registers that ID with the WhySignage Community Relay by default. Pairing still requires approval in the Web Console. Set `RELAY_URL=` in `.env` for LAN or direct connections only, or set `RELAY_URL` to your own relay URL. Keep the Player's relay URL in sync when using a private node.

> **Optional Docker Compose profiles:**
> - PostgreSQL 16 backend: `docker compose --profile postgres up -d`
> - Private E2E Relay node: `docker compose --profile relay up -d`
> - LAN Edge Cache proxy: `docker compose --profile edge up -d`
> - Gotenberg office document transcoder: `docker compose --profile office up -d`
>
> For TLS reverse proxy (Caddy), MinIO S3 CAS, and production hardening, see [`docs/PRODUCTION_DEPLOY.md`](./docs/PRODUCTION_DEPLOY.md).

---

## Self-Hosted vs WhySignage Cloud

| Capability | Self-Hosted (`AGPLv3`) | WhySignage Cloud (`cloud.whysignage.com`) | Commercial / Enterprise License |
| :--- | :---: | :---: | :---: |
| Unlimited screens for internal use | Yes | Managed tiers | Yes |
| Multi-zone WYSIWYG editor & 14 locales | Yes | Yes | Yes |
| Zero-Trust Ed25519 pairing & offline CAS | Yes | Yes | Yes |
| Infrastructure & TLS/backups managed for you | Self-managed | **Fully managed** | Self-managed or hybrid |
| Closed-source SaaS / White-Label reselling | Not under AGPLv3 | Partner plans | **Included** |
| Dedicated SLA & legal indemnification | Community support | Included | **Included** |

> Don't want to manage a server? Try **[WhySignage Cloud](https://cloud.whysignage.com)**.  
> Need white-label, OEM, or AGPLv3-exempt commercial rights? See [`COMMERCIAL-LICENSE.md`](./COMMERCIAL-LICENSE.md).

---

## Key Capabilities

| Area | Highlights |
| :--- | :--- |
| **Zero-Trust & PQC v2 Security** | Hybrid Post-Quantum Cryptography v2 (**TLS 1.3 `X25519MLKEM768` FIPS 203** + dual **`Ed25519 + ML-DSA-65` FIPS 204** signatures), **Passkeys (`WebAuthn` / FIDO2 `ES256`/`EdDSA`/`RS256` passwordless + 2FA)**, **Email OTP (SMTP 2FA with `AES-256-GCM` encrypted SMTP vault & 1-time recovery codes)**, SHA-384 asset integrity, compact Pairing QR v2, `REQUIRE_PQC_HYBRID` anti-downgrade ([benchmarks](./docs/PQC_V2_BENCHMARKS.md)), physical SAS pairing, SHA-256 Pre-Playback Integrity Gate, X25519 + ChaCha20-Poly1305 E2E Relay, SSRF `netguard` |
| **In-Store Radio & Audio** | Dedicated ambient audio channels & schedules (`AudioRadioView`), spot-break ducking/pause/ICY timeshift policies, **Radio Granellìk In-Store** official plugin (`main-free` 1-click stream + Pro genre channels, Track-by-Track Smart Feed & Now Playing widget) |
| **Smart QR Queue ("Elimina Code")** | Native QR check-in queue system ([study](./docs/QUEUE_MANAGEMENT_STUDY.md)) with pure-Go SVG QR generator (`pkg/qrcode`), rotating HMAC anti-abuse tokens, real-time SSE mobile PWA (`/queue/join/{slug}`, `/queue/ticket/{token}`), Waiting Room Display Board (`/queue/board/{slug}` fullscreen/compact with chime & TTS), SLA analytics/CSV export, full 14-locale RTL UI, and official Store plugin (`com.whysignage.queue`) |
| **Smart Digital Menu & Table Ordering** | Complete QR & Web menu system ([study](./docs/DIGITAL_MENU_STUDY.md)) with monitor featured product spotlight boards (`/menu/board/{slug}`), downloadable SVG/HD-PNG general & table QRs (`/api/v1/public/menu/{slug}/qr.svg`), website link & `iframe` embed (`/menu/{slug}?embed=1`), live table orders, per-item table delivery tracking, discount/promo engine, CSV sales export, 14-locale RTL support, and official Store plugin (`com.whysignage.menu`) |
| **Dynamic QR Hub, Wi-Fi & Lead Portals** | Immutable dynamic `/q/{code}` shortlinks ([study](./docs/QR_HUB_STUDY.md)) allowing printed posters to switch destination anytime (`url` + UTM, signage `content`, 14-locale `form` lead capture + CSV export, Guest `wifi` + `WIFI:` QR, `vcard` `.vcf`), Easy/Pro backoffice modes, scan analytics & official Store plugin (`com.whysignage.qr-hub`) |
| **Weather Pro (Free & BYO Commercial)** | Commercial-friendly multi-provider weather boards ([study](./docs/WEATHER_PRO_STUDY.md)) supporting free **MET Norway (CC BY 4.0)**, **DWD Bright Sky**, **NOAA**, plus BYO keys (**OpenWeatherMap**, **WeatherAPI**, **Tomorrow.io**, **Open-Meteo Commercial**, **AccuWeather**, **Visual Crossing**), server-side TTL cache, 5 layouts, crisp SVG icons & 14 locales |
| **Airport FIDS & Solari Split-Flap** | Live flight arrivals/departures for hotels & concierges ([study](./docs/AIRPORT_FIDS_STUDY.md)) featuring authentic **Solari Udine CSS 3D rotating split-flap letters** (`/airport/board/{slug}` + optional Web Audio mechanical click), free **Avinor XML**, **Demo Simulator**, **Custom Feeds**, manual shuttle rows, BYO connectors (**AeroDataBox**, **AviationStack**, **FlightAware**, **AirLabs**, **Schiphol**) & 14-locale RTL support |
| **AI Creative Studio (BYO OAuth & API)** | Generate custom digital signage images (`Text-to-Image` & `Image-to-Image` from existing Media or uploads) in `16:9`, `9:16`, `1:1`, `4:3`, `3:4`, `21:9` & `32:9` ([study](./docs/AI_STUDIO_STUDY.md)) using your company's own **OpenAI** (Platform API / Partner OAuth), **Google Cloud Vertex AI** (OAuth / Service Account), **Google AI Studio** (Gemini/Imagen), **Azure OpenAI**, **FLUX**, **Ideogram v3**, **Recraft v3**, **Stability AI**, **OpenRouter**, or **Local GPU** with Admin-only ChaCha20 credentials vault, daily quotas, pure-Go exact canvas sizing & 1-click Playlist insertion |
| **Operational 8-Plugin Suite & Entitlements** | Unified **Easy/Pro Mode Switcher** + Central Open-Core Entitlements Engine (`pkg/entitlements` + `config/plugin_entitlements.yaml`, 100% unlocked in Self-Hosted, per-feature `starter`/`business`/`enterprise`/add-on badges in Cloud) ([study](./docs/SUITE_8_OPERATIONAL_PLUGINS_STUDY.md)): **`sheets-sync`** (CSV/XLSX/Sheets + anti-SSRF + SHA-256 delta), **`auth-dashboard-proxy`** (`AES-256-GCM` secret vault + HMAC proxy + snapshot fallback), **`room-signage`** (ICS 24h offline timeline + privacy mode + QR 15/30/60m booking), **`emergency-override`** (double-confirm / HMAC / CAP / MQTT Priority 999 + **Radio Granellìk** mute), **`quick-store-remote`** (`/r/{token}` mobile PWA + Argon2id PIN + 5/15m brute-force lockout), **`social-reviews`** (4–5★ filter + moderation + offline review QR), **`sponsor-sov`** (Proof-of-Play SoV + white-label CSV/PDF portal), **`weather-triggers`** (`AND/OR` rules + hysteresis) |
| **Smart TV & Multi-Platform Fleet** | **Smart TV Capability Matrix** (`pkg/protocol/capabilities.go`) with per-device hardware video decoder / codec / RTSP / audio capability negotiation and dashboard warnings for Android TV, Fire TV, Samsung Tizen, LG webOS & Chromium Kiosk |
| **Multi-Zone & Videowall** | WYSIWYG Konva.js layout editor, deterministic NTP/Epoch frame sync (`pkg/ntp`, `pkg/protocol`), bezel compensation (`pkg/videowall`), multi-output display routing |
| **Wayfinder & Kiosk** | Multi-floor A\* graph & PMR accessibility routing (`pkg/wayfinder`), interactive floorplan editor, QR mobile PWA handoff (`/wayfinder/pwa/{id}`) |
| **Triggers & Automation** | OASIS CAP 1.2 emergency overrides, HMAC-SHA256 webhooks, MQTT, CalDAV/iCal, HID barcode/RFID, Data-Bound JSON/CSV/RSS widgets (`pkg/databound`) |
| **Agentic Control Plane** | Native **MCP Streamable HTTP (`2025-03-26`)**, SSE, A2A JSON-RPC, CLI bridge (`whysignage-mcp`), simulate/stage/commit/rollback, workspace kill-switch |
| **Plugin Sandbox** | Pure-Go **Wazero** WebAssembly runtime (`ws_log`, `ws_kv_*`, `ws_emit_event`, `ws_http_fetch_ex`, `ws_mqtt_publish`, `ws_ingest_media`) + Ed25519 & PQC Hybrid v2 signed registry |
| **Fleet Ops & Telemetry** | RBAC with 6 roles + Zone Approver, approval quorum, GeoJSON Fleet Map (MapLibre), Proof-of-Play PDF/CSV, atomic A/B OTA, HDMI-CEC/DDC-CI power, Prometheus `/metrics` |

---

## WhySignage Repository Ecosystem

| Repository | Description | License |
| :--- | :--- | :---: |
| [`whysignage/whysignage-core`](https://github.com/whysignage/whysignage-core) | Go server, MCP CLI bridge, E2E relay, LAN edge cache, supervisor daemon & React web console | AGPLv3 (+ Commercial) |
| [`whysignage/whysignage-player`](https://github.com/whysignage/whysignage-player) | Store-First Flutter player (`com.whysignage.player` / Flatpak `com.whysignage.Player`) for Linux, Windows, macOS, Android, Android TV / Fire TV & iOS with Hybrid PQC v2 Rust FFI, In-Store Radio & Offline Demo mode | AGPLv3 (+ Commercial) |
| [`whysignage/whysignage-web-player`](https://github.com/whysignage/whysignage-web-player) | Smart TV (**Samsung Tizen**, **LG webOS**) & Universal Browser/PWA player with Hybrid PQC v2 (`Ed25519 + ML-DSA-65`), bounded `VideoPool` & In-Store Radio audio layer | AGPLv3 (+ Commercial) |
| [`whysignage/whysignage-sdk`](https://github.com/whysignage/whysignage-sdk) | `@whysignage/sdk` JS/TS bridge, JSON Schemas Draft 2020-12 (`features[]` & `settings_schema[]` Easy/Pro), Wazero WASM Guest SDK, Hybrid PQC v2 signing & 24 official free plugins (including **Radio Granellìk In-Store**, **Operational 8-Plugin Suite**, **AI Creative Studio**, **Smart Queue**, **Smart Digital Menu**, **Dynamic QR Hub**, **Weather Pro**, and **Airport FIDS**) | MIT |

---

## Architecture & Modules

- [`pkg/`](./pkg): Pure-Go (`CGO_ENABLED=0`) cryptography, pure-Go W3C WebAuthn Level 2/3 & RFC 8949 CBOR/COSE verifier (`pkg/webauthn`), pure-Go QR SVG generator (`pkg/qrcode`), manifest & epoch sync, local + S3 SigV4 CAS, bandwidth throttling, SNTP v4 server/client, Wazero WASM runtime, Wayfinder A\*, MQTT 3.1.1, Data-Bound engine, Videowall Bezel, Tag Expression, SSRF Netguard, and Open-Core extension contracts (`pkg/hooks`). Commercial modules (Multi-Tenancy, SSO OIDC/SAML/LDAP, White-Label, Licensing, Relay Pro, DOOH SoV/VAST/OpenRTB, Authenticated Dashboards) live in `whysignage-enterprise` and `whysignage-plugins-pro` and mount cleanly via `pkg/hooks`.
- [`server/`](./server): Central server (`whysignage-server`) + stdio MCP bridge (`whysignage-mcp`) supporting SQLite zero-config and PostgreSQL 16.
- [`relay/`](./relay): Non-blocking E2E Rendezvous node (`whysignage-relay`) prioritizing control/emergency frames over throttled media chunks.
- [`edgecache/`](./edgecache): LAN caching proxy (`whysignage-edge-cache`) with verified CAS, HTTP Range pass-through, bearer auth, and `singleflight` deduplication.
- [`supervisor/`](./supervisor): Client helper daemon (`whysignage-helper`) with Pre-Playback Gate, freeze watchdog, remote PTY shell/diagnostics, HDMI-CEC/DDC-CI power control, Windows SCM, and atomic A/B OTA.
- [`web/`](./web): React + TypeScript + Tailwind CSS + Konva.js + MapLibre dashboard embedded directly into the Go binary (`14` locales including RTL `ar` and `he`).
- [`deploy/`](./deploy) & [`docs/`](./docs): Production Docker Compose (Caddy TLS, PostgreSQL, MinIO), Kubernetes Helm chart, A/B Linux appliance scripts, systemd/launchd/Windows units, ADRs, and architecture specifications.

---

## Local Development

```bash
# 1. Build the embedded Web Console
cd web && npm ci && npm run typecheck && npm test && npm run build && cd ..

# 2. Run Go test suite with race detector
go test -race ./pkg/... ./server/... ./relay/... ./supervisor/... ./edgecache/...

# 3. Build static CGO_ENABLED=0 binaries into bin/
make build-go

# 4. Run the server locally
./bin/whysignage-server
```

---

## Contributing, Security & Licensing

- **Contributing & CLA:** See [`CONTRIBUTING.md`](./CONTRIBUTING.md) and [`CLA.md`](./CLA.md). All PRs require signing the CLA via CLA Assistant.
- **Security:** Report vulnerabilities privately per [`SECURITY.md`](./SECURITY.md) (`security@whysignage.com`).
- **Licensing:** Core source code is licensed under **GNU AGPLv3** ([`LICENSE`](./LICENSE)). Commercial / white-label options are described in [`COMMERCIAL-LICENSE.md`](./COMMERCIAL-LICENSE.md). Third-party attributions are listed in [`THIRD_PARTY_LICENSES.md`](./THIRD_PARTY_LICENSES.md).
- **Trademark:** The **WhySignage** name, WhySignage logo, and `/brand/` assets are excluded from open-source licenses — see [`TRADEMARK.md`](./TRADEMARK.md).
