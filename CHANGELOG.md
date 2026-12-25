# Changelog — WhySignage Core

## v2.54.13

- Verifica il registro firmato durante l’importazione offline dei plugin.
- Aggiorna il publisher predefinito e conserva la verifica dei cataloghi SDK v2.32.1 e v2.32.2 fino alla loro scadenza.

## v2.54.8 (2026-12-19)

- Estende Matchday (`v0.2.0`) per tutti i 14 sport con falli specifici per disciplina, ammonizioni ed espulsioni, penalità ed esclusioni a tempo, indicatori di servizio e possesso, callout evento live e avvisi arbitrali (VAR, TMO, Video Check, Instant Replay, Flag, Power Play) nella regia Core e sul tabellone.
- Verifica l'intestazione binaria (magic-byte) di tutti i file caricati o sincronizzati per bloccare spoofing di estensione e payload polyglot, e modernizza la console web (`<dialog>` nativo, `color-scheme`, Passkey Conditional UI, policy Trusted Types).

## v2.54.7

- Aggiunge l’integrazione con Matchday nel Plugin Store: regia per 14 sport e assegnazione del tabellone ai Web Player autorizzati.
- Mantiene la partita in Core, con aggiornamenti in tempo reale, temi e loghi, controllo delle modifiche concorrenti e revoca selettiva degli schermi.

## v2.54.6 (2026-12-13)

- Rafforza i confini tra workspace, la gestione dei ruoli e la consegna di media e snapshot.
- Applica isolamento e limiti ai plugin, alle integrazioni di rete e ai componenti Relay e Supervisor.
- Limita le credenziali della console alle operazioni autorizzate e aggiorna la toolchain Go dei pacchetti.

Prima di aggiornare, fare un backup di database e configurazione e mantenere la KEK esistente. Ricaricare la console dopo l’aggiornamento. Per le installazioni gestite e gli helper, leggere le istruzioni su credenziali, origini affidabili e migrazione in `docs/PRODUCTION_DEPLOY.md`. Non riutilizzare i token completi nelle URL.

## v2.54.5 (2026-12-11)
### Hardening PQC: Binding Crittografico Firmato per Upgrade OTA `ed25519-v1` → `hybrid-v2` & Provisioning Appliance Ibrido

- **Attestazione firmata dal server per l'upgrade da pin Ed25519 a Hybrid v2 (`pkg/pqc/envelope.go`, `pkg/protocol/ota.go`, `supervisor/internal/ota/updater.go`):** introdotti il dominio `whysignage-key-binding-v2` (`SignHybridKeyBindingCert` / `VerifyHybridKeyBindingCert`) e il campo `hybrid_key_binding_cert` in `SignedOTAEnvelope` (generato automaticamente da `SignOTAManifestHybrid`), oltre a `old_public_key` in `KeyRotationCertPayload` (`VerifyKeyRotationCertFromPinnedEd25519`). Quando `ota_state.json` contiene solo una chiave Ed25519 legacy, `ABUpdater.ApplyUpdateHybrid` **non accetta più** la chiave ML-DSA-65 proposta dal chiamante sulla fiducia: richiede un `HybridKeyBindingCert` (o `KeyRotationCert`) firmato dalla chiave Ed25519 già pinnata (e con proof-of-possession ML-DSA-65), rifiutando con `ErrPinnedKeyMismatch` ogni tentativo di sostituzione della firma/chiave ML-DSA.
- **Provisioning appliance zero-touch firmato in modalità ibrida PQC v2 (`pkg/protocol/appliance.go`, `server/internal/api/v223_handlers.go`, `supervisor/internal/daemon/cache_server.go`):** `whysignage-init.json` ora incorpora `server_key_id`, `server_pub_mldsa65_b64u` e `envelope_v2` sul dominio `whysignage-appliance-init-v2` (`SignApplianceInitHybrid`), verificati in `VerifyApplianceInit`; `NewCacheServer` pre-pinna fin dall'avvio l'intero bundle ibrido (`Ed25519` + `ML-DSA-65` + `key_id` + `min_crypto_profile=hybrid-ed25519-mldsa65-v2`).

## v2.54.4 (2026-12-11)
### Chiusura Verifica PQC: Pinning Autorevole OTA Supervisor, Telemetria `pqc_ffi_available` & Propagazione `s.kek`

- **Pinning autorevole delle chiavi OTA nel Supervisor (`supervisor/internal/ota/updater.go`, `supervisor/internal/daemon/cache_server.go`):** quando `ota_state.json` (o il provisioning verificato dell'appliance all'avvio tramite `PinServerIdentity`) contiene già chiavi server pinnate, `ABUpdater.ApplyUpdateHybrid` considera autorevole il trust store persistito e rifiuta (`ErrPinnedKeyMismatch`, HTTP `403`) qualsiasi richiesta a `/local/v1/ota/apply` con chiavi Ed25519, ML-DSA-65 o `key_id` differenti, a meno che non presenti un `KeyRotationCert` valido firmato dalla chiave ibrida attualmente pinnata. Anche i primi OTA legacy Ed25519 ora pinnano permanentemente la chiave pubblica del server, e il chiamante locale può omettere `pinned_server_pub_b64` una volta eseguito il pin.
- **Gestione lato server e dashboard di `pqc_ffi_available` (`server/internal/pairing/service.go`, `server/internal/db/v230_pqc_repo.go`, `server/internal/api/v230_pqc_handlers.go`, `web/src/components/GovernanceView.tsx`):** il pairing legge ora `capabilities.pqc_ffi_available` inviato dal player Flutter `v2.32.1`, rifiuta richieste contraddittorie (`pqc_ffi_available=false` con profilo `hybrid-v2`) e blocca il pairing quando `REQUIRE_PQC_HYBRID=true`; in modalità permissiva persiste il flag in `devices.capabilities_json`, registra l'evento di audit `DEVICE_PQC_FFI_UNAVAILABLE` (severità `warning`), espone `pqc_ffi_missing_count`, `pqc_ffi_missing_devices` e `warnings` in `GET /api/v1/system/pqc-status` e mostra un banner di avviso nella vista Governance.
- **Propagazione unica della KEK risolta all'avvio (`server/internal/db/repository.go`, `server/internal/api/router.go`, `phase2_handlers.go`, `v230_pqc_handlers.go`, `v252_smart_updates_handlers.go`, `v254_agent_security.go`):** `api.Server` memorizza la KEK risolta all'avvio in `s.kek` (ereditandola da `repo.ActiveKEK()` quando impostata da `pqc.ResolveServerKEK`) eliminando tutte le chiamate runtime a `pqc.DeriveKEK(s.jwtSecret)` dagli handler API, così l'eventuale rimozione o illeggibilità del file KEK a runtime non può più causare ripieghi silenziosi su `JWT_SECRET`.

## v2.54.3 (2026-12-11)
### Hardening Crittografia Post-Quantum (PQC): OTA Supervisor Ibrido, Chiavi Private Cifrate a Riposo & KEK Dedicata Obbligatoria in Produzione

> [!IMPORTANT]
> **Avviso operativo pre-aggiornamento (Produzione)**
>
> A partire da **`v2.54.3`**, il server in modalità di produzione (`WHYSIGNAGE_ENV=production`, `TLS_CERT_FILE`, `REQUIRE_PQC_HYBRID=true`, `WORKSPACE_POLICY_URL` o `PUBLIC_BASE_URL=https://...` non locale) **rifiuta l'avvio se `WHYSIGNAGE_KEY_ENCRYPTION_KEY` (o `WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE`) non è impostata**, è inferiore a 32 caratteri, è un placeholder `CHANGE_ME*`, oppure coincide con `JWT_SECRET`.
>
> **Prima di aggiornare un'installazione di produzione esistente:**
> 1. Generare una KEK dedicata distinta da `JWT_SECRET`: `openssl rand -hex 32`.
> 2. Aggiungere `WHYSIGNAGE_KEY_ENCRYPTION_KEY=<64-hex>` in `.env` (`docker-compose.prod.yml` / `install-linux.sh`), `/etc/whysignage/server.env` (`systemd`), o nei values Helm (`secrets.keyEncryptionKey`; il nuovo chart Helm `2.54.3` la genera e la preserva automaticamente tra upgrade tramite `lookup`).
> 3. **Migrazione automatica trasparente:** al primo avvio di `v2.54.3`, `MigrateWorkspaceKeysAtRest` decifra automaticamente eventuali chiavi workspace precedentemente sigillate con `JWT_SECRET` o salvate in chiaro (`server_priv_ed25519` / `server_priv_x25519`), le ri-cifra con AES-256-GCM sotto la nuova `WHYSIGNAGE_KEY_ENCRYPTION_KEY` e azzera le colonne plaintext nel DB senza rompere i player già accoppiati.

- **Supervisor OTA ibrido PQC v2 (`supervisor/internal/ota/updater.go`, `supervisor/internal/daemon/cache_server.go`):** `ABUpdater` e `/local/v1/ota/apply` usano ora `VerifyOTAManifestHybrid` (`Ed25519 AND ML-DSA-65` su contesto `whysignage-ota-v2`), con persistenza del ratchet anti-downgrade (`min_crypto_profile`) e del contatore monotono anti-replay (`last_accepted_ota_seq`) in `ota_state.json`, oltre alla verifica di `KeyRotationCert` per rotazioni zero-downtime.
- **Cifratura completa a riposo delle chiavi private workspace (`049_v2543_pqc_keys_at_rest.sql`, `server/internal/db/repository.go`, `v230_pqc_repo.go`):** cifrate con AES-256-GCM anche `server_priv_ed25519_enc` e `server_priv_x25519_enc` (oltre a `server_priv_mldsa65_enc`), azzerate (`''`) le vecchie colonne plaintext `server_priv_ed25519` e `server_priv_x25519` alla creazione workspace, in migrazione e a ogni rotazione delle chiavi.
- **KEK dedicata obbligatoria in produzione (`pkg/pqc/keystore.go`, `server/cmd/whysignage-server/main.go`, `deploy/`):** eliminato l'uso della costante `DeriveKEK(nil)` alla creazione dei workspace; aggiunto `pqc.ResolveServerKEK` / `pqc.IsProductionEnv()` con fallback `JWT_SECRET` limitato alla sola modalità sviluppo; generata `WHYSIGNAGE_KEY_ENCRYPTION_KEY` in `install-linux.sh`, Helm chart, `docker-compose.prod.yml`, `systemd` e appliance (`/var/lib/whysignage/kek.key`).
- **Verifica `KeyID` & `OldKeyID` e chiarimento TLS (`pkg/pqc/envelope.go`, `pkg/pqc/tls.go`):** `VerifyEnvelopeV2` verifica `env.KeyID == pub.KeyID` (`ErrKeyIDMismatch`), `VerifyKeyRotationCert` verifica `payload.OldKeyID == oldPub.KeyID == cert.KeyID`, e la documentazione TLS chiarisce la preferenza `X25519MLKEM768` con ripiego su `X25519`/`P-256` per client TLS 1.3 legacy.

## v2.54.2 (2026-12-11)
### Hardening Sicurezza Piattaforma: Origine Portale, Approvazioni 4-Eyes, OTP Atomico & SMTP STARTTLS Obbligatorio

> [!IMPORTANT]
> **Avviso operativo pre-aggiornamento (Installazioni Self-Hosted esistenti)**
>
> Chi ha già un'installazione self-hosted attiva con **Helm**, **installer Linux (`install-linux.sh` / `.env` esistente)**, **`systemd` (`/etc/whysignage/server.env`)**, **appliance (`/etc/whysignage/server.env`)** o **Docker Compose** personalizzato **deve impostare `PUBLIC_BASE_URL` prima di aggiornare a `v2.54.2`**. *(Le nuove installazioni e `deploy/docker-compose.prod.yml` lo configurano già automaticamente.)*
>
> Per impedire attacchi di `Host` header poisoning, a partire da `v2.54.2` il server **non deriva più l'URL pubblico dall'header `Host`** della richiesta HTTP. Se `PUBLIC_BASE_URL` non è impostata (e non è configurato un dominio white-label o `CORS_ALLOWED_ORIGINS` `https://` esplicito):
> - i link nelle email di **reset password** e **conferma registrazione** punteranno a `http://localhost:8080`;
> - i link esterni di **approvazione rapida 1-clic** nelle notifiche (Slack, Teams, Telegram, email) **non verranno generati**.
>
> **Cosa fare prima dell'aggiornamento:**
> - **Helm:** aggiornare il chart `2.54.2` (che auto-deriva `PUBLIC_BASE_URL` da `ingress.host` quando `ingress.enabled=true`) oppure passare esplicitamente `--set config.publicBaseUrl=https://signage.example.com`.
> - **Installer Linux (`/opt/whysignage/.env`) / Docker Compose:** aggiungere `PUBLIC_BASE_URL=https://signage.example.com` nel file `.env` esistente prima di `docker compose up -d`.
> - **`systemd` & Appliance (`/etc/whysignage/server.env`):** aggiungere `PUBLIC_BASE_URL=https://signage.example.com` (o includere `public_base_url` nel bundle firmato `whysignage-init.json`) e riavviare `systemctl restart whysignage-server`.
> - **Relay SMTP LAN legacy senza TLS:** `STARTTLS` è ora obbligatorio di default verso tutti gli host SMTP non-loopback; solo chi usa un relay interno in chiaro privo di TLS deve impostare esplicitamente `SMTP_TLS=none`.

- **Protezione reset password e registrazione da `Host` header poisoning (`server/internal/api/v250_auth_recovery_handlers.go`):** rimosso il fallback su `r.Host` non verificato in `resolvePortalOrigin` (reset password, conferma registrazione, notifiche admin e approvazione utenti). L'origine è risolta esclusivamente da dominio firmato HMAC dal reverse proxy (`bound`), dominio branding del workspace, `PUBLIC_BASE_URL` / `PUBLIC_ORIGIN` / `CORS_ALLOWED_ORIGINS` `https://` espliciti oppure loopback locale (`http://localhost:8080`).
- **Propagazione `PUBLIC_BASE_URL` nei manifesti di deploy (`deploy/helm/`, `deploy/install-linux.sh`, `deploy/systemd/`, `deploy/appliance/`, `deploy/docker-compose.yml`, `.env.example`):** aggiunta configurazione e documentazione di `PUBLIC_BASE_URL` (e `SMTP_TLS=starttls`) su tutti i target di distribuzione, incluso il nuovo template `deploy/systemd/server.env.example`.
- **Hardening approvazioni "4 occhi" (`server/internal/api/phase2_handlers.go`, `router.go`):** introdotto `buildTrustedNotificationApprovalURL` (che non legge mai l'header `Host`) su tutti i flussi di notifica approvazione (`handleCreateApproval`, `respondPendingGroupApproval`, `handleUpdateTemplate`, `handleUpdatePlaylist`, `handlePublish`); bloccata l'auto-approvazione e la generazione di quick-link da parte del submitter non-admin (`403 Forbidden`) e verificati i ruoli approver di zona anche su `GET /api/v1/approvals/{id}/quick-link`.
- **OTP email atomico & privacy lock-screen (`server/internal/db/v249_auth_mfa_repo.go`, `server/internal/api/v249_auth_mfa_handlers.go`):** introdotti `ReserveOTPChallengeAttempt` (prenotazione atomica dello slot di tentativo in DB prima del confronto HMAC, eliminando la race condition su richieste parallele) e `BurnOTPChallenge`; rimosso il codice OTP a 6 cifre dall'oggetto (`Subject:`) delle email in tutte le lingue.
- **SMTP STARTTLS anti-downgrade (`server/internal/notify/dispatcher.go`, `smtp_tls_test.go`):** `STARTTLS` reso obbligatorio di default verso tutti gli host non-loopback (e su qualsiasi host con `SMTP_TLS=starttls`/`required`), rifiutando la trasmissione prima di `AUTH`/`MAIL FROM`/`DATA` se un MITM rimuove `250-STARTTLS`.
- **Regressioni sicurezza (`server/internal/api/v2542_general_security_test.go`):** test end-to-end `-race` per `Host` header poisoning su reset/registrazione, 4-eyes approvazioni, 25 tentativi OTP concorrenti da IP distinti, redazione `Subject:` e rifiuto downgrade `STARTTLS`.

## v2.54.0 – v2.54.1 (2026-12-11)
### Architettura Sicurezza Agenti AI Zero-Trust (MCP, A2A, OAuth 2.1, OpenAPI 3.1, CLI) & Hardening Audit
- **Controllo Agenti AI Zero-Trust (`047`–`048`, `server/internal/api/v254_*`, `web/src/components/AgentsView.tsx`):** Denylist hard-coded via middleware (`403` su emergenze, PQC, RBAC, billing, cancellazione dispositivi), OAuth 2.1 con PKCE `S256` obbligatorio + `redirect_uri` allowlist + `client_secret_post` + RFC 8707 `resource` audience binding + intersezione live degli scope dell'agente, Visual Dry-Run PNG pure-Go e approvazione HITL con `draft_only` applicato anche a `stage+commit` e A2A, rollback delimitato ai soli changeset dell'agente con preservazione modifiche umane e ri-firma manifest PQC `Ed25519 + ML-DSA-65`, contatori di quarantena/rate-limit persistenti su DB, letture filtrate per tag/gruppi, troncamento UTF-8 rune-safe e CLI dedicata `whysignage-cli`.

## v2.30.0 (2026-12-07)
### Hybrid Post-Quantum Cryptography v2 (FIPS 203/204), In-Store Radio & Radio Granellìk, Smart TV Capability Matrix
- **Hybrid Post-Quantum Cryptography v2 (`pkg/pqc/`, `pkg/protocol/`, `server/internal/api/v230_pqc_*`, `server/internal/db/migrations/*/030_pqc_hybrid_v2.sql`, `deploy/nginx-pqc.conf`, `docs/PQC_V2_BENCHMARKS.md`):** Negoziazione TLS 1.3 `X25519MLKEM768` (FIPS 203) su server, relay, tunnel e `netguard`; busta firmata `SignedEnvelopeV2` a verifica congiunta `Ed25519 + ML-DSA-65` (FIPS 204) per manifest, OTA, registry plugin e pairing compatto (`whysignage://pair/v2`); integrità dual-hash SHA-256 + SHA-384, cifratura chiavi a riposo (`WHYSIGNAGE_KEY_ENCRYPTION_KEY`) e flag anti-downgrade `REQUIRE_PQC_HYBRID`.
- **In-Store Radio & Plugin Store Radio Granellìk (`server/internal/api/v229_audio_*`, `server/internal/db/migrations/*/029_in_store_radio.sql`, `server/internal/pluginstore/`, `web/src/components/AudioRadioView.tsx`):** Gestione canali audio/radio in-store con policy spot-break (`ducking`, `pause`, `icy_boundary_timeshift`), integrazione ufficiale gratuita **Radio Granellìk In-Store** (`com.whysignage.radio-granellik`: canale gratuito `main-free` 1-click, canali Pro a tema, Smart Feed Track-by-Track e widget `Now Playing`) e traduzioni UI in 14 lingue.
- **Smart TV Capability Matrix (`pkg/protocol/capabilities.go`, `server/internal/api/v231_capabilities_*`, `server/internal/db/migrations/*/031_device_capabilities.sql`, `web/src/components/DevicesView.tsx`, `AssignmentConfirmModal.tsx`):** Negoziazione e validazione per dispositivo di codec hardware, decoder video simultanei, RTSP, ICY timeshift e audio per Android TV, Fire TV, Samsung Tizen, LG webOS e browser universali con avvisi preventivi in dashboard.

## v2.29.0 (2026-12-04)
### Managed Workspace Policy Hook, Agency White-Label Binding, Brand Identity & Multi-Arch Container Builds
- **Managed Workspace Policy & Agency White-Label Hook (`pkg/hooks/remote_workspace.go`, `server/internal/api/`, `server/internal/db/repository.go`, `server/cmd/whysignage-server/main.go`):** Integrazione opzionale via `WORKSPACE_POLICY_URL` / `WORKSPACE_POLICY_SECRET`, endpoint interno di provisioning workspace admin-only (`POST /internal/workspace-provision`) con registrazione automatica sul relay tunnel e rollback su errore, blocco scritture HTTP `402` quando `billing_active=false` (mantenendo operativi endpoint di lettura e distribuzione manifest/blob firmati Ed25519 ai player) e binding workspace HMAC-SHA256 per domini personalizzati su `/api/v1/branding`, `/api/v1/auth/login` e richieste autenticate.
- **Web Console (`web/src/App.tsx`, `web/src/components/AuthView.tsx`):** Collegamenti opzionali `/cloud/billing` e `/cloud/signup` quando la policy managed workspace è attiva (con `/cloud/signup` nascosto sui domini personalizzati white-label).
- **Brand Identity & Community Relay (`brand/`, `web/public/`, `deploy/`):** Nuovi loghi e icone WhySignage per tema chiaro/scuro (PR #24) e configurazione predefinita Community Relay per l’avvio rapido self-hosted.
- **Multi-Arch Container Builds (`deploy/Dockerfile.*`, `.github/workflows/release.yml`):** Stage di build cross-compilati nativamente (`--platform=$BUILDPLATFORM`) per immagini GHCR `linux/amd64` + `linux/arm64` più veloci e affidabili e generazione automatica delle note di rilascio GitHub.

## v2.28.0 (2026-11-29)
### Spec v1.4 & Addendum Final Closure, Grayscale Dark Identity, PostgreSQL 028 Fix, Relay Non-Blocking QoS, Multi-OS Packaging & Full 14-Locale UI
- **Database & Blob Security (`server/internal/db`, `server/internal/api`):** Allineata migrazione PostgreSQL `028_v227_agentic_palinsesto.sql` a `INTEGER` (`require_signature`, `agents_frozen`), corretto `WorkspaceReferencesSHA256` per `ota_releases.binary_sha256`, `wayfinder_buildings.graph_json`, `installed_plugins.wasm_sha256` e `plugin_assets.sha256`; backfill idempotente dei nuovi permessi RBAC sui ruoli di sistema aggiornati.
- **Worker, AuthWeb, SMTP & SSRF Hardening (`server/internal/workers`, `server/internal/notify`, `server/internal/integrations`):** Riabilitata cattura Headless Chromium CDP su AuthWeb, aggiunto supporto implicito TLS (porta `465`/`SMTP_TLS`) e `STARTTLS` su `SendEmail`, propagato `TargetTagExpr` nei trigger MQTT/CalDAV/CAP/Feed/Edge-AI e `triggerMatchesDevice` su HID, applicata validazione SSRF `netguard` su `SyncTriggerFeedsAll`, `FetchCalDAVEvents` e `checkHTTPHealthEndpoint`, riattivato fast-path `ffprobe` pass-through e progress live in `ProcessTranscodeJobs`.
- **Supervisor & Relay (`supervisor/`, `relay/internal/hub`):** Implementato Windows Service Control Manager (`golang.org/x/sys/windows/svc`), env fallback `HELPER_LISTEN_ADDR`, fix double-counting `virtualSlewMs` su `/api/sync/status`, guard `WHYSIGNAGE_DISABLE_REMOTE_SHELL=1` su PTY `/local/v1/shell/pty/open`, coda media non-bloccante sul Relay affinché i frame di controllo/emergenza non restino in coda dietro chunk media throttled.
- **WASM Runtime & Store Assets (`pkg/plugin/runtime.go`, `server/internal/pluginstore/assets.go`):** Aggiunti host import `ws_mqtt_publish` e `ws_ingest_media`, export `plugin_on_event` su moduli ufficiali e dashboard/widget specializzati per i plugin del catalogo.
- **Web Console & Brand Identity (`web/`):** Icona/logo dark-mode in scala di grigi (`#F2F4F7`/`#9CA3AF` su `#0A0B0D`), favicon multi-risoluzione BMP/DIB + `safari-pinned-tab.svg` per Safari, publishing tag-expression-only senza device espliciti, wiring `edge_cache_token`, POI editor 14 lingue, timezone-safe `OverridesView`, contrasto Light Mode (`orange-300`, `violet-200`, `ws-backdrop`, `ws-keep-white`) e accessibilità `aria-*`/`role="dialog"`.
- **Infra, CI/CD & Docs:** Aggiunto `whysignage-mcp` al `Makefile`/CI/Release, job CI PostgreSQL 16 + `Dockerfile.edge-cache`, corretto port/env `RELAY_PORT: 8443` sull'Helm chart, fissato `install-linux.sh` e allineati slot appliance.

## v2.27.0 (2026-11-29)
- Piano di controllo agentico Zero-Trust (MCP Streamable HTTP `2025-03-26`, SSE, A2A JSON-RPC, bridge CLI `whysignage-mcp`, firme HMAC-SHA256, simulate/stage/commit/rollback, kill-switch workspace) e supporto completo 14 lingue (`it`, `en`, `ar`, `he`, `es`, `fr`, `de`, `pt-PT`, `pt-BR`, `pl`, `ru`, `zh`, `hi`, `ja`).

## v2.18.0 – v2.26.0 (2026-11-27 – 2026-11-29)
- Hardening sicurezza end-to-end, PostgreSQL parity `001`–`027`, shell PTY remota & bundle diagnostico, DOOH SoV + VAST/OpenRTB backfill, Authenticated Dashboards, multi-output display routing, tag expressions & smart playlists, transcoding FFmpeg/Gotenberg, Edge AI & hardware trigger, videowall bezel & sync epoch, USB appliance provisioning.

## v1.6.0 (2026-11-26)
### Server SNTP v4 Integrato, Bridge OTA A/B Atomico e Controllo OTA Remoto
- **Server SNTP v4 Opzionale Integrato (`pkg/ntp/server.go`, `server/cmd/whysignage-server/main.go`):** Attivabile via variabile `SNTP_LISTEN_ADDR` (es. `:123` / `127.0.0.1:18123`) per sincronizzazione orologio NTP locale in flotte LAN/air-gapped senza dipendenza da internet.
- **Bridge HTTP OTA A/B Supervisor (`supervisor/internal/daemon/cache_server.go`):** Nuovi endpoint `GET /local/v1/ota/status` e `POST /api/ota/apply` + `POST /local/v1/ota/apply` con verifica firma Ed25519 rispetto alla chiave pinnata del server e promozione atomica sullo slot inattivo.
- **Dashboard Web (`DevicesView.tsx`):** Pulsante **"Verifica OTA"** (`check_ota`) per attivare da remoto controllo e applicazione OTA su ogni dispositivo approvato.

## v1.5.0 (2026-11-26)
### Chiusura End-to-End Specifica Tecnica: Manifest Power/Bandwidth, Geocoding Flotta, Log Errori, i18n RTL & Installer OS
- **Manifest Esteso & Automazione Client (`pkg/protocol/manifest.go`, `router.go`):** Inclusione automatica di `bandwidth_policy` (finestra/banda) e `power_schedule` (normalizzato `wake_hhmm`/`sleep_hhmm`) nel manifest firmato Ed25519.
- **Geocoding Indirizzi & Event Log Dispositivo (`v15_handlers.go`):** Nuovi endpoint `GET /api/v1/fleet/geocode` (OpenStreetMap Nominatim proxy configurabile) e `GET /api/v1/devices/{id}/events` con filtri per device su `audit_logs` (es. `TAMPER_DETECTED`).
- **Wayfinder Mobile PWA Multilingua RTL (`phase3_handlers.go`):** Supporto `?locale=it|en|ar`, selettore lingua interattivo, layout `dir="rtl"` per arabo e traduzione dinamica dei POI (`i18n_names`).
- **Web Console Completa (`TemplateEditorView.tsx`, `FleetMapView.tsx`, `DevicesView.tsx`, `WayfinderEditorView.tsx`):** Preset layout 1/2/3/4 zone con Undo/Redo, ricerca indirizzo geocoding, comandi manuali `Schermo ON/OFF` HDMI-CEC, pannello **Log Errori & Eventi Recenti** e editor traduzioni `EN`/`AR` sui POI Wayfinder.
- **Servizi OS Nativi Supervisor:** Aggiunti manifesti [com.whysignage.helper.plist](deploy/launchd/com.whysignage.helper.plist) (`launchd` macOS) e [install-helper-service.ps1](deploy/windows/install-helper-service.ps1) (Windows Service).

## v1.4.0 (2026-11-26)
### Completamento Specifiche Tecniche: Template Dayparting, Pacchetti HTML5 Offline, Telemetria SoC & Analytics Wayfinder
- **Template-Switching Dayparting (`007_v14.sql`, `v14_handlers.go`, `OverridesView.tsx`):** Endpoint `GET/POST/DELETE /api/v1/template-schedules`, propagazione di `extra_templates` + `template_schedules` nel manifest firmato, funzione deterministica `ResolveActiveTemplate` in `pkg/protocol` e pannello UI in `OverridesView.tsx`.
- **Pacchetti HTML5 Offline `.ZIP` (`v14_repo.go`, `v14_handlers.go`, `MediaView.tsx`):** Upload con estrazione in CAS su `POST /api/v1/media/html5-zip`, serving isolato CSP/SAMEORIGIN su `/api/v1/media/html5/{id}/{path...}` e `/api/v1/device/html5/{id}/{path...}`.
- **Configurazione Hardware Estesa & Telemetria SoC/Supervisor (`v12_handlers.go`, `supervisor/internal/daemon/cache_server.go`, `FleetMapView.tsx`, `DevicesView.tsx`):** Supporto `device_config.resolution` + `ntp_server`, endpoint supervisor `/local/v1/telemetry` (`soc_temp_c`, `memory_free_mb`, `ntp_offset_ms`) + `PUT /local/v1/ntp-server`, warning `high_temp` nella Fleet Map e pannello telemetria/override rapido.
- **Analytics Wayfinder, Transizioni Playlist & Onboarding:** Logging automatico rotte Wayfinder su `touch_interactions`, Heatmap Zone & Ranking Wayfinder/Deeplink in `AnalyticsOtaView.tsx`, e selettore transizioni (`fade`, `slide`, `none`) in `PlaylistsView.tsx`.

## v1.3.0 (2026-11-26)
### Anteprima Periodica RBAC, Streaming Schermo Real-Time, Dayparting & Bridge Interattivo
- **RBAC Granulare Anteprima & Streaming (`server/internal/rbac`):** Aggiunti i permessi `devices.preview` e `devices.stream` (con `GET /api/v1/rbac/permissions`, `GET /api/v1/auth/me` ed editor permessi interattivo per ruolo in `GovernanceView.tsx`).
- **Anteprima Periodica Schermo Configurabile (`006_v13.sql`, `v12_handlers.go`):** Campo `screenshot_interval_sec` per dispositivo (default `300s`, disabilitabile con `0` o personalizzabile `30–86400s`), propagato nel manifest firmato e selezionabile in `DevicesView.tsx`.
- **Streaming Schermo "In Tempo Reale" On-Demand (`ws/hub.go`, `v13_stream_handlers.go`, `LiveScreenModal.tsx`):** Sessioni stream controllate via `POST /api/v1/devices/{id}/live-stream/{start,stop,status}`, relay `live_frame` via WebSocket con filtro stretto RBAC per ruolo (`BroadcastDashboardPermission` su `devices.stream`) + endpoint HTTP fallback `POST /api/v1/device/live-frame`.
- **Dayparting Playlist & Power Schedule UI:** Filtro `ItemScheduleRule` (`start_date`, `end_date`, `days_of_week`, `start_hhmm`, `end_hhmm`) in `pkg/protocol/playback_priority.go` e pannello Power Schedule HDMI-CEC/DDC in `DevicesView.tsx` + `PlaylistsView.tsx`.

## v1.2.0 (2026-11-26)
### Completamento Operativo, Distribuzione, Quotas & Plugin Registry
- **Telemetria Hardware & Configurazione Remota (`server/internal/api/v12_handlers.go`, `005_v12.sql`):** Endpoint `POST /api/v1/device/telemetry`, `GET/PATCH /api/v1/devices/{id}/config` (`rotation_degrees`, `master_volume`, `bandwidth_kbps`) e propagazione nel manifest firmato Ed25519.
- **Asset Plugin Persistenti, Sandboxed Iframe & Registry Firmato (`pkg/plugin/registry.go`):** Salvataggio in CAS di dashboard/widget HTML5 da `.ZIP`, serving autenticato e isolato CSP su `GET /api/v1/plugins/{id}/assets/{path...}` e `GET /api/v1/device/plugins/{id}/assets/{path...}`, e verifica registry Ed25519 su `POST /api/v1/plugins/registry/verify`.
- **Polling Background iCal/CalDAV & OASIS CAP (`server/internal/workers/scheduler.go`):** Loop periodico automatico per regole trigger `ical`/`caldav` (Priorità 2) e feed XML/JSON `cap` (Priorità 1) con broadcast WebSocket.
- **Portali & Quote Commerciali Rivenditori:** Tabella `tenant_quotas`, enforcement HTTP `402 QUOTA_EXCEEDED` su `max_devices` e `max_storage_mb`, API `/api/v1/enterprise/tenants/{id}/quota` + `/api/v1/enterprise/billing/summary` e pannelli dedicati nella Web Dashboard (`PluginStoreView`, `DevicesView`, `EnterpriseView`).
- **Distribuzione & Release CI/CD:** Helm Chart Kubernetes ([deploy/helm/whysignage/](deploy/helm/whysignage/)), Auto-Installer Linux one-liner ([deploy/install-linux.sh](deploy/install-linux.sh)) e pipeline tag release ([.github/workflows/release.yml](.github/workflows/release.yml)).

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
