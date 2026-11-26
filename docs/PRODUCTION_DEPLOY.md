# WhySignage v1.0.0 — Guida al Deploy in Produzione

## 1. Stack Docker Compose + TLS Automatico (Caddy + PostgreSQL + MinIO S3 + Relay)
1. Copiare `deploy/.env.example` in `deploy/.env` e generare segreti robusti (`openssl rand -hex 32` per `JWT_SECRET`).
2. Creare il bucket MinIO `whysignage-media` al primo avvio (oppure impostare `STORAGE_DRIVER=local` per storage su volume Docker).
3. Avviare lo stack di produzione:
   ```bash
   cd deploy
   docker compose -f docker-compose.prod.yml up -d --build
   ```
4. Verificare lo stato:
   - Dashboard & API: `https://<DOMAIN>/healthz`
   - Prometheus `/metrics` (consentito solo da LAN/VPN private configurate nel `Caddyfile`).

## 2. Hardening Sicurezza Integrato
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
