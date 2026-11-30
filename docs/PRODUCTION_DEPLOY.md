# WhySignage v2.28.0 — Guida al Deploy in Produzione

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

## 2. Variabili d'Ambiente Principali (`server`, `relay`, `edge-cache`, `whysignage-mcp`)
- **Database & Storage:** `DATABASE_URL` (`sqlite://...` o `postgres://...`), `STORAGE_DRIVER` (`local`|`s3`), `STORAGE_DIR`, `S3_*`.
- **Sicurezza & Proxy:** `JWT_SECRET`, `CORS_ALLOWED_ORIGINS`, `TRUST_PROXY_HEADERS`, `WHYSIGNAGE_ALLOW_PRIVATE_URLS`, `METRICS_TOKEN`, `WHYSIGNAGE_ENFORCE_LICENSE`, `RELAY_LICENSE_PUBKEY_B64`.
- **Servizi Opzionali:** `SNTP_LISTEN_ADDR` (es. `:123`), `GOTENBERG_URL`, `EDGECACHE_AUTH_TOKEN`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS` (`true`|`implicit`), `SMTP_INSECURE_SKIP_VERIFY`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`.
- **MCP CLI Bridge:** `whysignage-mcp` usa `WHYSIGNAGE_SERVER_URL` (default `http://127.0.0.1:8080`), `WHYSIGNAGE_AGENT_TOKEN` e `WHYSIGNAGE_AGENT_SECRET`.

## 3. Hardening Sicurezza Integrato
- **JWT Algorithm Pinning:** accetta solo firme `HMAC-SHA256` valide (`alg=none` e downgrade asimmetrici bloccati).
- **Brute-Force Protection:** rate limiter per-IP su `/api/v1/auth/login` (`429 Too Many Requests` oltre 15 tentativi/minuto).
- **Security Headers:** `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` (o `SAMEORIGIN` per PWA Wayfinder), `Referrer-Policy`, `Permissions-Policy`.
- **CORS Allowlist:** configurabile tramite `CORS_ALLOWED_ORIGINS`.
- **OIDC CSRF & JWKS RS256:** validazione single-use del parametro `state` e verifica crittografica RS256 su `id_token` tramite `jwks_url`.

## 3. Deploy Bare-Metal / Linux `systemd`
Installare i binari statici compilati con `make build-go` in `/usr/local/bin/` e abilitare le unit in `deploy/systemd/`:
- `whysignage-server.service`
- `whysignage-edge-cache.service` (opzionale per sedi LAN con >10 schermi)
- `whysignage-helper.service` (sul nodo client Linux desktop)
