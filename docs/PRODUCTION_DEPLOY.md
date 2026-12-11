# WhySignage v2.30.0 — Guida al Deploy in Produzione

## 1. Stack Docker Compose + TLS Automatico (Caddy + PostgreSQL + MinIO S3 + Relay + EdgeCache)
1. Copiare `deploy/.env.example` in `deploy/.env` e generare segreti robusti (`openssl rand -hex 32` per `JWT_SECRET`, password forti per `POSTGRES_PASSWORD`, `S3_SECRET_KEY`).
2. Creare il bucket MinIO `whysignage-media` al primo avvio (oppure impostare `STORAGE_DRIVER=local` per storage su volume Docker).
3. Avviare lo stack di produzione:
   ```bash
   cd deploy
   docker compose -f docker-compose.prod.yml up -d --build
   ```
4. Verificare lo stato:
   - Dashboard & API: `https://<DOMAIN>/healthz`
   - Prometheus `/metrics`: protetto da `METRICS_TOKEN` Bearer o allowlist LAN privata in `Caddyfile`.

Il nuovo `.env` creato dall'installer Linux e l'esempio in `deploy/.env.example` impostano `RELAY_URL=wss://relay.whysignage.com` per il pairing tramite Server ID anche fuori LAN. Per usare il relay incluso nello stack, impostare `RELAY_URL=wss://relay.<DOMAIN>` e configurare lo stesso endpoint nel Player. Lo stack di produzione usa quell'endpoint privato se `RELAY_URL` è assente. Un `RELAY_URL=` esplicito mantiene solo le connessioni LAN o dirette.

## 2. Variabili d'Ambiente Principali (`server`, `relay`, `edge-cache`, `whysignage-mcp`)
- **Database & Storage:** `DATABASE_URL` (`sqlite://...` o `postgres://...`), `STORAGE_DRIVER` (`local`|`s3`), `STORAGE_DIR`, `S3_*`.
- **Sicurezza & Proxy:** `PUBLIC_BASE_URL` (URL canonico pubblico, es. `https://signage.example.com`, obbligatorio per i link 1-clic HITL verso Slack/Email/Telegram e per i metadata OAuth 2.1 / OpenAPI 3.1 senza fidarsi dell'header `Host`), `JWT_SECRET`, `CORS_ALLOWED_ORIGINS`, `TRUST_PROXY_HEADERS`, `WHYSIGNAGE_ALLOW_PRIVATE_URLS`, `METRICS_TOKEN`.
- **Servizi Opzionali:** `SNTP_LISTEN_ADDR` (es. `:123`), `GOTENBERG_URL`, `EDGECACHE_AUTH_TOKEN`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS` (`true`|`implicit`), `SMTP_INSECURE_SKIP_VERIFY`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`.
- **MCP CLI Bridge:** `whysignage-mcp` usa `WHYSIGNAGE_SERVER_URL` (default `http://127.0.0.1:8080`), `WHYSIGNAGE_AGENT_TOKEN` e `WHYSIGNAGE_AGENT_SECRET`.
- **Post-Quantum Hybrid Cryptography (PQC v2 — FIPS 203/204):** `REQUIRE_PQC_HYBRID` (`false`|`true` per bloccare dispositivi `ed25519-v1` legacy), `WHYSIGNAGE_KEY_ENCRYPTION_KEY`, `TLS_CERT_FILE`, `TLS_KEY_FILE`, `ALLOW_LEGACY_TLS12_DASHBOARD`. Vedi [`deploy/nginx-pqc.conf`](../deploy/nginx-pqc.conf) per TLS 1.3 `X25519MLKEM768` su Nginx e [`docs/PQC_V2_BENCHMARKS.md`](./PQC_V2_BENCHMARKS.md) per i benchmark.

## 3. Hardening Sicurezza Integrato
- **JWT Algorithm Pinning:** accetta solo firme `HMAC-SHA256` valide (`alg=none` e downgrade asimmetrici bloccati).
- **Brute-Force Protection:** rate limiter per-IP su `/api/v1/auth/login` (`429 Too Many Requests` oltre 15 tentativi/minuto).
- **Security Headers:** `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` (o `SAMEORIGIN` per PWA Wayfinder), `Referrer-Policy`, `Permissions-Policy`.
- **CORS Allowlist:** configurabile tramite `CORS_ALLOWED_ORIGINS`.
- **Open-Core Extension Contracts:** moduli commerciali opzionali (`whysignage-enterprise`, `whysignage-plugins-pro`) si innestano tramite `pkg/hooks` e vengono rilevati su `/api/v1/capabilities`.

## 4. Deploy Bare-Metal / Linux `systemd`
Installare i binari statici compilati con `make build-go` in `/usr/local/bin/` e abilitare le unit in `deploy/systemd/`:
- `whysignage-server.service`
- `whysignage-edge-cache.service` (opzionale per sedi LAN con >10 schermi)
- `whysignage-helper.service` (sul nodo client Linux desktop)

Per usare il Community Relay con il server installato come servizio `systemd`, impostare `RELAY_URL=wss://relay.whysignage.com` in `/etc/whysignage/server.env`.
