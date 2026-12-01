# WhySignage — Product Specification

## Purpose & Positioning
WhySignage is an open-source, self-hosted, multi-zone digital signage platform built for local-network (LAN), air-gapped, and zero-trust deployments. It pairs a Go control-plane server and embedded React operator console (`whysignage-core`) with offline-first Flutter desktop/embedded players (`whysignage-player`).

## Primary Users & Context
- **Signage Operators / Content Managers**: publish media playlists, schedule dayparting overrides, manage screen layouts, and verify live playback previews from desktop or tablet browsers.
- **IT & Fleet Administrators**: approve zero-trust Ed25519 player pairings, monitor hardware telemetry and fleet map health, push remote window/kiosk policies, and manage RBAC, OTA releases, and optional commercial `pkg/hooks` extensions.
- **Operating Environment**: indoor control rooms, retail/hospitality back-offices, and on-premise LAN servers where zero external CDN dependencies and fast task scanning matter.

## Core Capabilities & Constraints
- **Zero-Trust Ed25519 Pairing**: Zero-config Server ID onboarding with explicit physical SAS verification code approval and signed manifest delivery.
- **Dual Operator Modes**:
  - **Modalità Rapida (Easy Mode)**: 3-step guided publishing workflow (preset layout -> media/URL per zone -> target displays).
  - **Modalità Avanzata (Pro Mode)**: full fleet map, multizone Konva layer editor, playlist sync with cross-content transitions & per-slot audio, chroma key transparency, dayparting overrides, wayfinder, videowall, hardware triggers, plugins, governance, OTA, and Open-Core `pkg/hooks` capability discovery (`/api/v1/capabilities`).
- **Offline-First & Deterministic Sync**: Content-addressed (CAS) SHA-256 media caching, smart LRU storage management, server-wide tombstone purges, tamper self-healing, and SNTP clock-synchronized playlist boundaries.
- **Remote Window & Kiosk Control**: Remote fullscreen, always-on-top, and kiosk mode enforcement with a local safety escape hatch (`ESC` × 10 within 10s on `localhost`/`127.0.0.1`).
- **Localization**: Full 14-locale support (`it`, `en`, `ar` RTL, `he` RTL, `es`, `fr`, `de`, `pt-PT`, `pt-BR`, `pl`, `ru`, `zh`, `hi`, `ja`).
- **Agentic Palinsesto Control**: Zero-Trust MCP (`2025-03-26`) + A2A JSON-RPC with simulate, stage, commit, rollback, HMAC-SHA256 request signing, scoped permissions, and workspace kill-switch.

## Platform
- **Control Plane UI**: `web` (React 18, TypeScript, Vite, Tailwind CSS v4, Lucide icons, MapLibre GL, Konva).
- **Player Clients**: native Flutter apps for macOS, Linux, Windows, Android, and iOS.
