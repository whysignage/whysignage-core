# WhySignage Core (`whysignage-core`)

Backend centrale, Relay Rendezvous 3-Tier, Supervisor Daemon desktop, pacchetti Go condivisi e Web Dashboard responsive per **WhySignage — Open-Source Multi-Zone Digital Signage**.

## Architettura del Repository

- [`pkg/`](./pkg): Pacchetti Go condivisi (`crypto`, `protocol`, `storage`, `ntp`, `plugin` Wazero WASM).
- [`server/`](./server): Server centrale (`ghcr.io/whysignage/server`) con supporto SQLite (zero-config) e PostgreSQL, CAS SHA-256, firma manifest Ed25519, Zero-Trust Pairing e WebSocket real-time.
- [`relay/`](./relay): Nodo Rendezvous/Relay E2E (`ghcr.io/whysignage/relay`) con P2P signaling e fair-use bandwidth throttling Tier 1/2.
- [`supervisor/`](./supervisor): Daemon desktop (`whysignage-helper`) con cache HTTP locale, verifica integrità Pre-Playback SHA-256, sync NTP e watchdog anti-crash.
- [`web/`](./web): Dashboard Web React + TypeScript + Tailwind CSS + Konva.js (Easy Mode + Pro Mode), compilata e incorporata direttamente nel binario del server.
- [`deploy/`](./deploy): `Dockerfile.server`, `Dockerfile.relay`, `docker-compose.yml` e unit `systemd`.
- [`docs/`](./docs): Specifica tecnica e Architectural Decision Records (ADR).

## Avvio Rapido (Docker Compose)

```bash
cd deploy
docker compose up --build
```
La dashboard sarà disponibile su `http://localhost:8080`.

## Sviluppo Locale

```bash
# 1. Compila la Web Dashboard incorporata
cd web && npm install && npm run build && cd ..

# 2. Esegui tutti i test Go con race detector
go test -race ./pkg/... ./server/... ./relay/... ./supervisor/...

# 3. Avvia il server centrale (SQLite zero-config)
go run ./server/cmd/whysignage-server
```
