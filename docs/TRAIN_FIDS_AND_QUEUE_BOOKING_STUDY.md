# Study & Architecture — v2.39 Train Station FIDS + v2.40 Smart Queue Ultra-Secure Web & App Advance Booking

## 1. Train Station Departures & Arrivals Board (`com.whysignage.train-fids`, v2.39)

### 1.1 Commercial Open-Data Legal Audit & Free Sources
A signage vendor serving hospitality, corporate lobbies, and coworking venues must **only** ship live transport integrations whose license explicitly allows commercial digital signage without scraping or infringing operator terms.

| Provider Key | Network / Coverage | License / Commercial Terms | Cost / Auth | Attribution Requirement |
|---|---|---|---|---|
| `swiss_opendata` | `opentransportdata.swiss` (`transport.opendata.ch`) — **SBB + 250+ Swiss operators + cross-border EuroCity / TGV / ICE / Frecciarossa hubs** (`Milano Centrale`, `Como S. Giovanni`, `Domodossola`, `Chiasso`, `Zürich HB`, `Genève`, `Basel SBB`, `Bern`, `Lugano`, `Frankfurt Hbf`, `Paris Gare de Lyon`) | Swiss Open Government Data (**Free Commercial Use**) | **Free, Zero API Key** (polite server-side TTL cache) | `Open Data Switzerland · opentransportdata.swiss` |
| `digitraffic_fi` | Fintraffic Digitraffic (`rata.digitraffic.fi`) — All Finnish Rail Stations (`HKI` Helsinki, `TPE` Tampere, `TKU` Turku, `OUL` Oulu, `ROI` Rovaniemi) | **CC BY 4.0** (Explicit Commercial Use) | **Free, Zero API Key** | `Fintraffic Digitraffic · CC BY 4.0` |
| `irail_be` | iRail / NMBS-SNCB (`api.irail.be`) — All Belgian Rail Stations (`Brussels-Midi`, `Brussels-Central`, `Antwerpen-Centraal`, `Gent-Sint-Pieters`, `Brugge`, `Liège-Guillemins`) | **CC BY 4.0 / Open PSI** (Explicit Commercial Use) | **Free, Zero API Key** (`User-Agent` + server TTL cache) | `iRail / NMBS-SNCB · CC BY 4.0` |
| `entur_no` | Entur Norway (`api.entur.io/journey-planner/v3/graphql`) — All Norwegian Rail Hubs (`Oslo S`, `Bergen`, `Trondheim S`, `Stavanger`, `Oslo Airport Gardermoen`) | **NLOD** (Norwegian Licence for Open Government Data — Unrestricted Commercial Use) | **Free, Zero API Key** (`ET-Client-Name` header) | `Entur Norway · NLOD` |
| `sncf_byo` | SNCF Navitia (`api.sncf.com`) — France TGV/TER/Intercités | Official SNCF Developer Agreement | Free Dev Tier / BYO Token (encrypted `AES-256-GCM`) | `SNCF Open Data` |
| `db_byo` | Deutsche Bahn Timetables API (`apis.deutschebahn.com`) — Germany ICE/IC/RE | DB API Portal Commercial / Dev Plan | BYO `DB-Client-Id` + `DB-Api-Key` (`AES-256-GCM`) | `Deutsche Bahn` |
| `ns_byo` | NS Reisinformatie (`gateway.apiportal.ns.nl`) — Netherlands | NS API Portal | BYO Subscription Key (`AES-256-GCM`) | `NS Open Data` |
| `custom_feed` | Regional Open Data (`Trenord CC BY 4.0`, Municipal GTFS-RT-JSON, Private Shuttle APIs) | User-configured feed | SSRF-protected via `netguard.ValidateURL` | Custom attribution |
| `demo` | Built-in Deterministic Offline Simulator + Manual Hotel Shuttle Entries | MIT (Built-in) | Works 100% offline | `WhySignage Train Simulator` |

> **Legal Transparency on Legacy Italian Endpoints (ViaggiaTreno):**  
> Legacy `ViaggiaTreno` terms historically restrict commercial reuse without express written consent. WhySignage **intentionally does not scrape** restricted endpoints. Italian hotels near border/international hubs (`Milano Centrale`, `Como`, `Domodossola`, `Torino`, `Venezia`) can use `swiss_opendata` (free commercial EuroCity/international coverage), connect an official **CC BY 4.0** regional open-data portal / GTFS-RT-JSON aggregator via `custom_feed`, or run the **Hotel Shuttle + Manual Entries** mode alongside `demo`.

### 1.2 Offline-First & Display Design
- **Solari Split-Flap 3D**: authentic CSS 3D split-flap animation with character reel stepping (`respects prefers-reduced-motion`), optional Web Audio mechanical click, train category badges (`FR`, `FA`, `IC`, `EC`, `ICE`, `TGV`, `SBB`, `REG`, `SHUTTLE`), track/platform column (`Binario` / `Platform`), delay minutes, and localized status across **14 languages + RTL (`ar`/`he`)**.
- **Themes**: `solari-classic`, `solari-blue`, `dark-modern`, `light-minimal`, `high-contrast`.
- **Signed Manifest Embedding**: cached snapshots are embedded directly inside the Hybrid PQC `SignedEnvelopeV2` device manifest (`DataSources` with `Kind: "train_fids"`, `payload_sha256`), plus browser `localStorage` fallback on the board page.

---

## 2. Smart Queue Ultra-Secure Web & App Advance Booking (`com.whysignage.queue`, v2.40)

### 2.1 Functional Scope
- Extends `queue_locations` with an admin-managed appointment calendar:
  - **Modes**:
    - `time_window` (*fascia oraria*, e.g. `09:00–09:30`, `09:30–10:00`)
    - `exact_time` (*orario preciso*, e.g. `09:00`, `09:15`, `09:30`)
  - **Schedule Controls**: Mon–Sun multi-range weekly schedule (supports lunch/midday breaks), specific holiday blackout dates & special opening hours (`queue_calendar_exceptions`), slot duration, turnover buffer, max capacity per slot, minimum advance notice, maximum advance horizon (days), arrival check-in tolerance window, optional email/phone requirements, GDPR privacy notice URL.
  - **Seamless Queue Integration**: Check-in (either self-service via customer QR pass `/queue/appointment/{manage_token}` or 1-click receptionist check-in from Backoffice Desk) converts a confirmed appointment inside an atomic transaction into a live **prioritized `queue_ticket`** (`priority = service.priority_weight + 10`) and broadcasts live SSE updates to the Waiting Room Board (`queueSSEBroker`).

### 2.2 Zero-Trust Security Architecture
1. **Strict Clickjacking & Origin Control**:
   - No wildcard framing: `GET /queue/book/{slug}` dynamically emits `Content-Security-Policy: frame-ancestors 'self' <validated-https-origins>` (or strictly `'self'` + `X-Frame-Options: SAMEORIGIN` when no external embed origins are configured).
   - Wildcard (`*`), non-HTTPS (except local dev `http://localhost` / `http://127.0.0.1`), or malformed origins are rejected at config save time.
   - Cross-origin `POST /api/v1/public/queue/{slug}/appointments` requests whose `Origin` is not in the location's allowlist are rejected with `403 Forbidden` (unless verified by a valid signed app token).
2. **AES-256-GCM Encrypted HMAC App/Portal Widget Tokens (`X-WhySignage-Embed-Token`)**:
   - Each location holds an `AES-256-GCM`-encrypted HMAC-SHA256 secret (`embed_hmac_secret_enc`) rotatable at any time.
   - External mobile apps and customer portals can request or mint short-lived tokens (`v1.<exp>.<nonce>.<hmac>`). When `require_app_signature` is enabled, bookings without a valid constant-time HMAC signature are rejected (`403 Forbidden`).
3. **Stateless Anti-Bot Challenge + Honeypot + Dedicated Rate Limiter**:
   - `GET /api/v1/public/queue/{slug}/booking/calendar` issues a signed, time-bounded stateless challenge token (`c1.<exp>.<nonce>.<hmac>`).
   - Public submission enforces a dedicated `bookingLimiter` (12 req/min per IP), rejects populated honeypot fields (`website_hp`), validates challenge or embed token, and blocks duplicate active bookings for the same email/phone on the same slot.
4. **Transactional Anti-Double-Booking**:
   - `CreateQueueAppointment` and `RescheduleQueueAppointmentByToken` count active bookings (`confirmed`, `pending`, `checked_in`) inside an atomic SQL transaction before inserting/updating, preventing race-condition overbooking.
   - Unguessable `reference_code` (`BK-XXXXXX`) and 128-bit cryptographic `manage_token` protect customer self-service check-in, rescheduling, and cancellation links.

---

## 3. Competitive Pricing & Entitlements Model

Consistent with WhySignage's Self-Hosted vs Cloud model (`default_self_hosted: true` on every capability):

| Capability Key | Plugin | Self-Hosted | Cloud Tier | Market Benchmark & Rationale |
|---|---|---|---|---|
| `train-fids:base` | `com.whysignage.train-fids` | Free Unlimited | `starter` | Free commercial Swiss/FI/BE/NO open-data boards, manual station shuttles, Modern Rail UI |
| `train-fids:pro_connectors_and_solari` | `com.whysignage.train-fids` | Free Unlimited | `business` | Solari Split-Flap 3D + click audio, BYO SNCF/DB/NS/GTFS-RT-JSON vaulted connectors |
| `queue:web_booking_basic` | `com.whysignage.queue` | Free Unlimited | `starter` | Public standalone booking link, calendar day/slot picker, QR pass check-in |
| `queue:secure_app_embed_and_calendar` | `com.whysignage.queue` | Free Unlimited | `business` | Strict CSP `frame-ancestors` website embed, HMAC-signed App API tokens, holiday overrides, CSV export |
