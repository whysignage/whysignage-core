# WhySignage v2.54.3 — Guida al Deploy in Produzione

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
- **Sicurezza & Proxy:** `PUBLIC_BASE_URL` (URL canonico pubblico, es. `https://signage.example.com`, **obbligatorio in produzione** per i link di reset password, conferma registrazione, approvazioni 1-clic HITL verso Slack/Email/Telegram e metadata OAuth 2.1 / OpenAPI 3.1 senza mai fidarsi dell'header `Host`), `JWT_SECRET`, `CORS_ALLOWED_ORIGINS`, `TRUST_PROXY_HEADERS`, `WHYSIGNAGE_ALLOW_PRIVATE_URLS`, `METRICS_TOKEN`.
- **Player web e widget:** se il Player e Core hanno origini distinte, configura `WHYSIGNAGE_TRUSTED_PLAYER_ORIGIN` con l’origine HTTPS esatta, senza percorso. Per i widget del pannello si usa `PUBLIC_ORIGIN` o `PUBLIC_BASE_URL`.
- **Provisioning gestito:** configura `WORKSPACE_PROVISION_SECRET` (almeno 32 caratteri, distinto dalla chiave delle policy) e lo stesso valore nel provisioner di fatturazione. Gli ambienti non gestiti possono ometterlo.
- **Aggiornamento:** usa un backup del database prima dell'avvio; le configurazioni di integrazione precedenti vengono cifrate con la KEK. Per Quick Remote verifica il target esplicito, soprattutto nei telecomandi esistenti. Web Clipper mostra un’anteprima statica per le pagine HTML.
- **Servizi Opzionali:** `SNTP_LISTEN_ADDR` (es. `:123`), `GOTENBERG_URL`, `EDGECACHE_AUTH_TOKEN`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS` (`true`|`implicit` per TLS implicito su porta 465, `starttls` obbligatorio di default su host non-loopback, `none` solo opt-out esplicito per relay LAN legacy), `SMTP_INSECURE_SKIP_VERIFY`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`.
- **MCP CLI Bridge:** `whysignage-mcp` usa `WHYSIGNAGE_SERVER_URL` (default `http://127.0.0.1:8080`), `WHYSIGNAGE_AGENT_TOKEN` e `WHYSIGNAGE_AGENT_SECRET`.
- **Post-Quantum Hybrid Cryptography (PQC v2 — FIPS 203/204):** `REQUIRE_PQC_HYBRID` (`false`|`true` per bloccare dispositivi `ed25519-v1` legacy), `WHYSIGNAGE_KEY_ENCRYPTION_KEY` (o `WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE`, **obbligatoria in produzione** e distinta da `JWT_SECRET`, `openssl rand -hex 32`), `TLS_CERT_FILE`, `TLS_KEY_FILE`, `ALLOW_LEGACY_TLS12_DASHBOARD`. TLS 1.3 preferisce `X25519MLKEM768` con ripiego automatico su `X25519`/`P-256` per client TLS 1.3 legacy (vedi [`deploy/nginx-pqc.conf`](../deploy/nginx-pqc.conf) e [`docs/PQC_V2_BENCHMARKS.md`](./PQC_V2_BENCHMARKS.md)).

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

## 5. Nota Operativa di Aggiornamento a `v2.54.2+` (Installazioni Self-Hosted esistenti)
Prima di aggiornare un'installazione self-hosted già esistente a **`v2.54.2`** o superiore, verificare che `PUBLIC_BASE_URL` sia impostata al proprio URL esterno canonico (es. `https://signage.example.com`):
- **Helm:** aggiornare al chart `2.54.2` (che auto-deriva `PUBLIC_BASE_URL` da `ingress.host`) oppure impostare `--set config.publicBaseUrl=https://signage.example.com`.
- **Installer Linux (`/opt/whysignage/.env`) / Docker Compose:** `install-linux.sh` non sovrascrive un `.env` già presente; aggiungere `PUBLIC_BASE_URL=https://signage.example.com` al `.env` esistente prima di riavviare lo stack.
- **`systemd` & Appliance (`/etc/whysignage/server.env`):** vedere il template `deploy/systemd/server.env.example`, aggiungere `PUBLIC_BASE_URL=https://signage.example.com` (o `public_base_url` in `whysignage-init.json`) e riavviare `whysignage-server`.

Senza `PUBLIC_BASE_URL` (e senza dominio white-label o `CORS_ALLOWED_ORIGINS` `https://` esplicito), i link di reset password / registrazione punteranno a `http://localhost:8080` e i link esterni di approvazione 1-clic non verranno generati.

### Aggiornamento a `v2.54.3+`: KEK Dedicata (`WHYSIGNAGE_KEY_ENCRYPTION_KEY`)
In produzione, prima di aggiornare a **`v2.54.3+`**, impostare anche una **`WHYSIGNAGE_KEY_ENCRYPTION_KEY`** dedicata (`openssl rand -hex 32`, distinta da `JWT_SECRET`): in sua assenza il server rifiuta l'avvio in produzione. Al primo avvio le chiavi workspace esistenti (Ed25519, X25519 e ML-DSA-65) vengono automaticamente migrate e ri-cifrate con la nuova KEK azzerando i campi plaintext nel DB.

### Updating the local Supervisor and Relay

Keep the Supervisor bound to a literal loopback address. It will refuse to
start if it cannot initialize an authentication token. Restart the helper
before restarting a separately managed player; set the player's
`WHYSIGNAGE_HELPER_TOKEN_FILE` to the helper's private token file, or
configure the same long random `WHYSIGNAGE_HELPER_TOKEN` securely for both
processes. Players launched by Supervisor inherit the token file path.
Do not place the token in command-line arguments. Cache writes and blob
reads require this authentication. For deployments using the helper's cache
API with a private Core, explicitly set `WHYSIGNAGE_HELPER_CACHE_ORIGIN` to the
exact trusted scheme, host, and port. The helper does not forward credentials
to other origins or follow download redirects. Set
`WHYSIGNAGE_ENABLE_REMOTE_SHELL=1` on an explicitly managed device only if
shell/PTY access is required. Leave it unset otherwise.

Relay registration is time- and size-limited; live relay connections now
use standard WebSocket ping/pong for liveness. Existing supported clients
reply to control frames without application changes.

### Trusting the stable official plugin catalog

Core 2.54.13 pins both public keys and the ID of the default official
GitHub registry publisher. The public fingerprint for
`whysignage-sdk-prod-2026-12-r2` is
`a593a26c3621087edbd555e214687a44a46c0fec04eeda19363dc1463d22cdb0`.
The fingerprint is SHA-256 over the UTF-8 compact JSON array of
`[key_id, ed25519_pub_b64u, mldsa65_pub_b64u]`.

The previous built-in publisher remains valid solely for the exact v2.32.1
and v2.32.2 catalog payloads, subject to normal signature and expiry checks.
Roll out Core before moving the default catalog to the new publisher.
Keep the previous signed catalog available for older installations.

Installations with explicit publisher pins are not silently changed. For the
official registry, review the new public fingerprint through a trusted channel
before replacing old registry environment pins or removing those overrides on
Core 2.54.13. A custom registry never uses a key supplied by a response as an
official trust anchor. Do not copy private signing material into Core.

## Offline plugin installation

To install a plugin offline in a private, isolated deployment, submit a `multipart/form-data` request to `POST /api/v1/plugins/upload-zip` containing the plugin ZIP archive in the `file` field and the complete contents of `registry.signed.json` in the `signed_registry` text field. When `signed_registry` is included, the server performs pinned hybrid publisher verification using the configured publisher and validates that the uploaded archive matches the exact digest, plugin ID, and version recorded in the signed registry. Omitting `signed_registry` processes the archive as an ordinary unverified plugin upload. Do not upload signing keys. The archive limit is 32 MiB and the registry limit is 8 MiB. A rejected registry fails the request.
