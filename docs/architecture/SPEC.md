# **WhySignage — Specifica Tecnica e Architettura**

**Versione:** 1.4 (Brand Ufficiale WhySignage, Architettura Store-First, Tunnel Ibrido 3-Tier, Pairing Zero-Trust e Plugin Store)  
**Stato:** Documento di riferimento per design, scelta tecnologica e roadmap di sviluppo  
**Modello di distribuzione:** Open Core (Core self-hosted gratuito e illimitato \+ estensioni commerciali B2B/Reseller)  
**Brand & Dominio Ufficiale:** WhySignage ([https\://whysignage.com](https://whysignage.com) — posizionamento SEO/GEO: *"WhySignage — Open-Source Multi-Zone Digital Signage"*)  
**Identificativi Tecnici Ufficiali:** Organizzazione GitHub `github.com/whysignage`, Container Registry `ghcr.io/whysignage/*`, Package ID Store `com.whysignage.player`, Flatpak ID `com.whysignage.Player`, Schema URI Deeplink `whysignage://`, SDK Client `whysignage-sdk.js`.

# **1\. Visione del Progetto e Strategia Open Core**

L'obiettivo è realizzare una piattaforma di Digital Signage moderna, self-hosted, performante e realmente multipiattaforma (server Linux; client nativi per Linux, Windows, macOS, Android e iOS), capace di competere direttamente con soluzioni SaaS proprietarie a canone per schermo offrendo maggiore controllo, sicurezza crittografica, gestione multizona avanzata e zero lock-in.

## **1.1 Strategia di Licenza e Difesa Commerciale (Open Core)**

Per favorire l'adozione globale da parte di aziende, sysadmin e community senza regalare il software chiavi in mano a concorrenti o rivenditori white-label:

* **Core Gratuito e Illimitato (Licenza AGPLv3 oppure Sustainable Use License / BSL):** include tutte le funzionalità core (server centrale, tutti e 5 i sistemi operativi client, layout multizona, integrità crittografica, sincronizzazione oraria, wayfinder, integrazioni open-source) senza alcun limite artificiale sul numero di schermi per singola organizzazione. Con AGPLv3 chiunque modifichi il codice per offrirlo in SaaS è obbligato a rilasciare il sorgente mantenendo i copyright; con una licenza Sustainable Use (stile n8n) l'uso interno è gratuito mentre la rivendita come servizio gestito a terzi richiede una licenza commerciale.  
* **Livello Commerciale (Enterprise / Agency Add-on):** moduli separati e destinati esclusivamente a chi eroga il servizio a terzi o a grandi organizzazioni:  
  * Multi-tenancy nativa (gestione isolata di decine o centinaia di aziende clienti da un'unica istanza).  
  * White-label completo (rimozione brand da dashboard, domini custom, schermate di boot e app player).  
  * SSO aziendale avanzato (SAML 2.0, OIDC, LDAP/Active Directory) e portale di fatturazione/quote per rivenditori.  
  * **Relay Pro & Servizi Gestiti (Rete ad Alta Velocità):** accesso opzionale a una rete gestita multi-regione di nodi Rendezvous/Relay senza limiti di banda (con SLA e routing a bassa latenza) per flotte commerciali che usano il server self-hosted gratuito ma vogliono evitare la gestione di VPS propri per il traffico video 4K dietro firewall restrittivi. Si affianca alla monetizzazione tramite plugin ufficiali premium sullo Store e all'eventuale piano Cloud gestito.  
* **Compatibilità con Programmi di Sviluppo / Relicensing:** Sviluppare il repository mantenendo il 100% della titolarità del copyright (e richiedendo un CLA agli eventuali contributor futuri) permette di cambiare licenza per tutte le versioni future, fermo restando che le versioni già rilasciate pubblicamente sotto una licenza open-source restano irrevocabilmente utilizzabili sotto quella licenza. Per massimizzare la compatibilità con piattaforme che richiedono licenze approvate OSI (come programmi esterni di sviluppo AI-assisted) senza esporsi a rivenditori parassiti, la scelta più solida è mantenere il repo privato in fase di sviluppo iniziale oppure adottare AGPLv3 sul Core (approvata OSI), verificando sempre eventuali clausole IP nei contratti con terze parti prima di iniziare.

# **2\. Scelta dello Stack Tecnologico e Valutazione di Flutter**

## **2.1 Valutazione di Flutter per il Client Multipiattaforma**

La scelta di **Flutter (Dart)** come motore UI e orchestrazione per il client su Linux, Windows, macOS, Android e iOS è **tecnicamente solida e consigliata**, a patto di adottare un'architettura ibrida che compensi i limiti noti di Flutter in ambito kiosk 24/7.

**Punti di forza di Flutter per il Digital Signage:**

* **Singola codebase UI per tutti e 5 gli OS:** drastica riduzione dei costi di sviluppo e manutenzione rispetto a 5 app native separate, con coerenza visiva identica tra dispositivi eterogenei.  
* **Rendering 60/120fps fluido (Impeller / Skia):** ideale per layout multizona complessi, transizioni fluide, ticker scorrevoli, overlay trasparenti e rendering vettoriale interattivo del modulo Wayfinder.  
* **Riproduzione multimediale hardware-accelerated tramite libmpv (media\_kit):** integrando media\_kit (basato su libmpv/FFmpeg), Flutter ottiene decodifica video hardware nativa su tutte le piattaforme (VA-API/VDPAU/NVDEC su Linux, D3D11/DXVA su Windows, VideoToolbox su macOS/iOS, MediaCodec su Android), supporto simultaneo di più zone video, controllo audio indipendente per ogni singola zona e decodifica nativa di flussi RTSP, HLS, RTMP, WebM e H.264/H.265/AV1.  
* **Estensibilità nativa via dart:ffi:** consente di collegare librerie C/C++/Rust ad alte prestazioni per i futuri moduli interattivi (OpenCV, ONNX Runtime, MediaPipe, sensori audio, GPIO).

**Punti critici di Flutter da indirizzare fin dal Giorno 1:**

1. **WebView integrata su Linux Desktop:** mentre Android, iOS, macOS e Windows dispongono di WebView mature (WebView2 su Windows, WKWebView su Apple, Android WebView), su Linux Desktop il compositing di WebView multiple con z-ordering corretto richiede una strategia esplicita basata su **CEF (Chromium Embedded Framework, es. webview\_cef)** o bridge WebKitGTK/texture offscreen. Va eseguito un Proof of Concept (PoC) dedicato nella prima settimana di sviluppo.  
2. **Modalità Kiosk 24/7, Watchdog e Auto-Update:** un'app Flutter da sola non gestisce il riavvio del processo in caso di freeze del driver grafico, né gli aggiornamenti atomici del sistema o il controllo energetico HDMI-CEC. Per questo il client desktop/Linux va diviso in due componenti: un **Supervisor Daemon nativo** (scritto in Go o Rust) e il **Flutter Player UI**.

## **2.2 Stack Tecnologico Consigliato**

| Livello | Tecnologia Consigliata | Alternative Valutate | Motivazione Tecnica |
| :---- | :---- | :---- | :---- |
| **Backend Server Centrale** | Go (Golang) | Rust, Node.js/NestJS, Python/FastAPI | Singolo binario statico leggerissimo per Linux, gestione nativa di migliaia di WebSocket concorrenti con poca RAM, stesso linguaggio riusabile per il Supervisor Daemon sui client (solo 2 linguaggi nell'intero progetto: Go \+ Dart). |
| **Database** | SQLite (Modalità Rapida / Singolo Server) \+ PostgreSQL (Produzione / Scale) | Solo PostgreSQL | Zero-config immediato per installazioni piccole (Docker singolo senza DB esterno) e scalabilità enterprise su PostgreSQL usando un layer repository astratto (es. SQLc o GORM/Ent). |
| **Comunicazione Real-Time & IoT** | WebSocket su TLS/mTLS \+ Broker MQTT opzionale | gRPC, Server-Sent Events | WebSocket bidirezionale per comandi istantanei, telemetria e heartbeat; MQTT nativo per integrazione immediata con Home Assistant, sensori IoT e automazioni. |
| **Storage Media** | Filesystem locale \+ Astrazione S3-compatibile (MinIO / S3 / R2) | Solo filesystem | Content-Addressable Storage (CAS) indicizzato tramite hash SHA-256 per deduplicazione automatica e verifica di integrità immediata. |
| **Frontend Web Server (Dashboard)** | React \+ TypeScript \+ Tailwind CSS (Vite o Next.js) | Vue 3 / Nuxt, SvelteKit | Ecosistema maturo per editor visuali drag-and-drop ad alte prestazioni (Konva.js / dnd-kit), interfaccia 100% responsive mobile-first e ampia base di contributor open-source. |
| **Editor Grafico Template & Wayfinder** | Konva.js (Canvas HTML5) \+ SVG/GeoJSON | Fabric.js, HTML Grid puro | Manipolazione fluida di zone, snap-to-grid, livelli, zoom/pan per mappe multipiano e posizionamento nodi/percorsi Wayfinder. |
| **Mappa Geografica Flotta** | MapLibre GL JS \+ OpenStreetMap | Leaflet, Google Maps | 100% open-source, accelerazione WebGL per centinaia/migliaia di marker live, zero costi di API key e funzionante anche in reti intranet con tile locali. |
| **Client UI & Media Engine** | Flutter (Dart) \+ media\_kit (libmpv) \+ PDFium (pdfrx) \+ WebView Bridge | Tauri, Electron, App Native | Unica codebase per Linux, Windows, macOS, Android e iOS con decodifica video hardware 4K via libmpv e UI fluida a 60fps. |
| **Client Supervisor Daemon (Desktop/Linux)** | Go (stesso core condiviso col server) | Rust | Servizio di sistema (systemd / Windows Service / launchd) per download media, verifica SHA-256, cache HTTP locale, sync NTP, telemetria OS, watchdog anti-crash e aggiornamenti OTA atomici. |
| **Deploy & Packaging** | Docker / Docker Compose (Server) \+ Pacchetti nativi (.deb/.AppImage, .msi, .dmg, .apk, .ipa) | Kubernetes (opzionale via Helm) | Installazione del server in meno di 2 minuti con un singolo file docker-compose.yml. |

# **3\. Architettura di Sistema**

## **3.1 Architettura Server-Client Store-First, Offline-First e Tunnel Zero-Config (stile Tailscale)**

Il sistema è progettato secondo tre principi cardine: **installazione immediata via Store**, **connessione zero-config senza configurazioni di rete** e funzionamento **Offline-First**.

* **Distribuzione Store-First (App Unica Autonoma):** per azzerare le barriere di installazione, il client è distribuito come singola app autonoma (Package ID: `com.whysignage.player`) sugli store ufficiali — **Apple App Store** (iOS e macOS), **Microsoft Store** (Windows), **Google Play Store** (Android, più APK firmato per box AOSP) e **Linux** tramite pacchetto **Flatpak (Flathub ID:** `com.whysignage.Player`**) / AppImage** o script one-liner di installazione automatica. Tutte le funzioni core (player, cache verificata SHA-256, sync NTP, client tunnel cifrato, SDK plugin) sono integrate nell'app unica, compatibile con le sandbox degli store (aggiornamenti gestiti dagli store ufficiali; un modulo opzionale `whysignage-helper` su Linux/Windows dedicati aggiunge funzioni privileged come HDMI-CEC, watchdog OS e reboot hardware).  
* **Onboarding con solo "Server ID":** all'avvio, l'utente inserisce un **Identificativo del Server** (es. un codice univoco ad alta entropia come `srv-k7x9-m2p4` o un dominio custom) oppure inquadra un QR code generato dalla dashboard. Il Server ID ha esclusivamente funzione di instradamento e non concede alcun accesso ai dati finché l'amministratore non conferma esplicita l'abbinamento lato server (vedi Sezione 3.2). Nessun IP statico, nessuna apertura di porte sul router (port forwarding), nessun DDNS e nessun certificato SSL manuale.  
  1. **Livello 1 — Community Relay (Gratuito di default):** 1–2 nodi pubblici gestiti e preconfigurati nel software per garantire il funzionamento immediato "Server ID" in 10 secondi senza configurazioni di rete. La connessione P2P diretta ha sempre la priorità; quando è necessario passare dal Relay, segnalazione, comandi, telemetria e screenshot viaggiano a banda piena mentre il trasferimento di file multimediali pesanti è protetto da una politica di fair-use (es. cap a 2–5 Mbps per server).

## **3.2 Protocollo di Abbinamento Sicuro (Zero-Trust Pairing con Doppia Conferma)**

**Principio Zero-Trust (Instradamento separato da Autorizzazione):** conoscere il Server ID consente unicamente di raggiungere il server tramite il tunnel, ma non espone alcun dato aziendale (né nome dell'organizzazione, né logo, né playlist o media). Un dispositivo non ancora approvato resta in stato di quarantena (PENDING\_APPROVAL) senza poter scaricare nulla.

**Flusso Standard con Doppia Conferma (4 Fasi):**

* **1\. Generazione Chiavi sul Client:** al primo avvio l'app genera localmente la propria coppia di chiavi asimmetriche (Ed25519 per identità/firma e X25519 per cifratura E2E). L'utente inserisce il Server ID ad alta entropia (es. 12–16 caratteri Base32, 60–80 bit di entropia) o scansiona un QR code.  
* **2\. Richiesta in Quarantena e Codice di Verifica (SAS):** il client invia la propria chiave pubblica e i metadati tecnici (OS, risoluzione, hostname) e mostra sullo schermo fisico un **codice di conferma monouso** (6–8 caratteri alfanumerici con scadenza 10 minuti) o un Short Authentication String (SAS) derivato dall'handshake crittografico.  
* **3\. Conferma Esplicita lato Server:** nella dashboard del server (sezione "Dispositivi in attesa"), l'amministratore vede la richiesta e deve **digitare il codice visualizzato sullo schermo fisico** (o confermare la corrispondenza del fingerprint SAS) prima di cliccare "Approva e Assegna" (scegliendo gruppo, posizione e template). Questo impedisce sia il bruteforce sia gli errori di approvazione accidentale di richieste spurie.  
* **4\. Pinning Mutuo e Revoca Istantanea:** all'approvazione il server registra la chiave pubblica Ed25519 del client ed emette le credenziali del dispositivo; il client esegue il pinning della chiave pubblica del server. Da questo momento ogni sessione è mutuamente autenticata e il dispositivo è revocabile in un click in caso di furto o dismissione.

* **Modalità Deploy Massivo (Enrollment Token via QR):** per installazioni multiple (es. decine di schermi in un centro commerciale), l'amministratore può generare dalla dashboard un **Token di Enrollment crittografico** (128 bit di entropia, incorporato in un QR code) con scadenza breve (es. 30 minuti), numero massimo di utilizzi prefissato e gruppo pre-assegnato, scegliendo se richiedere comunque la conferma manuale finale o abilitare l'auto-approvazione per i soli possessori del token valido.

**Difese Anti-Bruteforce, Anti-Spam e Zero-Information Disclosure:**

* **Interruttore "Finestra di Abbinamento" (Pairing Lock Mode):** il server può tenere gli abbinamenti **chiusi di default** durante la normale operatività e aprirli solo su richiesta per una finestra temporale (es. 15 o 60 minuti). A finestra chiusa, ogni nuova richiesta di pairing viene scartata silenziosamente.  
  * **Rate Limiting e Backoff:** limiti rigidi per IP/subnet sia sui nodi Rendezvous/Relay sia sull'endpoint di pairing del server, con ban temporaneo su tentativi ripetuti.  
  * **Limite Coda Pending:** tetto massimo configurabile (es. max 20 dispositivi in attesa contemporaneamente) per prevenire attacchi di spam/flooding sulla dashboard.  
  * **Zero-Information Disclosure:** per Server ID inesistenti, finestre chiuse o dispositivi non approvati, il sistema restituisce risposte uniformi senza mai rivelare l'esistenza di un'organizzazione o informazioni sulla rete.  
  2. **Livello 2 — Self-Hosted Relay (Gratuito e senza lock-in):** binario/container Docker del Relay (`ghcr.io/whysignage/relay`) rilasciato nel progetto per consentire a utenti tecnici e aziende di ospitare il proprio nodo privato sul proprio VPS senza limiti di velocità e con autonomia totale.  
  3. **Livello 3 — Relay Pro (Commerciale):** abbonamento opzionale per accedere a nodi Relay dedicati multi-regione ad alta banda senza throttling, pensato per flotte commerciali numerose e trasferimenti frequenti di asset 4K.  
* **Funzionamento Offline-First:** una volta ricevuta la configurazione e scaricati gli asset verificati, ogni client continua a riprodurre regolarmente anche in assenza totale di connettività.

# **4\. Specifiche Dettagliate per i 26 Requisiti**

## **4.1 Gestione Remota, Auto-Update e Telemetria Centralizzata (Req. 1, 2, 3\)**

* **Aggiornamento Remoto Software (OTA):** il server gestisce canali di rilascio (Stable, Beta, Canary) e pacchetti firmati crittograficamente (Ed25519). Sui desktop/Linux il Supervisor applica aggiornamenti atomici con meccanismo A/B (se il nuovo binario non completa l'avvio entro 30 secondi, effettua rollback automatico alla versione precedente). Su Android supporta distribuzione APK firmata (ambienti Enterprise/MDM) o Play Store Managed; su iOS distribuzione via App Store/MDM.  
* **Configurazione Remota:** gestione centrale di orientamento schermo (0, 90, 180, 270 gradi), risoluzione, volume master, pianificazione accensione/spegnimento, limiti di banda di download e parametri di rete.  
* **Statistiche e Telemetria Centralizzata:** invio periodico (es. ogni 60s o configurabile) di:  
  * Salute hardware: uso CPU/GPU, RAM libera, spazio disco disponibile e soglia di allarme, temperatura SoC (ove disponibile), uptime, latenza rete, offset orologio NTP.  
  * Stato applicativo: versione client, template attivo, stato download/cache, eventuali errori di decodifica.  
  * **Analytics Interazioni Touch:** log anonimizzati di tocchi per zona, click su contenuti interattivi, deeplink attivati, tempi medi di sessione interattiva, percorsi Wayfinder più cercati e heatmap di utilizzo.

## **4.2 Multiutenza, Ruoli, Zone Assegnabili e Workflow di Approvazione (Req. 4, 6, 7\)**

* **RBAC Granulare (Role-Based Access Control):** ruoli predefiniti (Super Admin, Admin, Editor, Revisore/Approver, Operatore Tecnico, Visualizzatore) più ruoli personalizzabili per combinazione di permessi (dispositivi, media, template, playlist, statistiche, utenti).  
* **Ownership per Singola Zona:** all'interno di uno stesso template (es. schermata di una reception o centro commerciale), la Zona A (banner istituzionale) può essere assegnata al ruolo "Marketing Centrale", la Zona B (avvisi locali) al ruolo "Direttore Filiale" e la Zona C (meteo/news) in sola lettura. Ogni utente vede e può modificare solo le zone di sua competenza.  
* **Workflow di Approvazione Multi-Revisore:** su base per-zona o per-gruppo di dispositivi è possibile attivare una policy di pubblicazione:  
  * Stati del contenuto/playlist: Bozza \-\> In Attesa di Approvazione \-\> Approvato (Programmato/In Onda) oppure Rifiutato (con commento motivato).  
  * Regole configurabili: approvazione singola (1 revisore qualsiasi del gruppo), approvazione unanime (tutti i revisori designati) o quorum (es. almeno 2 su 3 revisori).  
  * Notifiche istantanee via web, email o webhook (Telegram/Slack/Teams) ai revisori, con anteprima visuale della modifica prima dell'approvazione e possibilità di approvare in un click anche da smartphone.

## **4.3 Semplicità d'Uso: Modalità Rapida vs Avanzata e UX Mobile-First (Req. 16, 17, 25\)**

Per evitare che la ricchezza funzionale spaventi chi ha esigenze semplici:

* **Selettore "Modalità Rapida (Easy)" vs "Modalità Avanzata (Pro)":** attivabile per singolo workspace o per utente.  
  * In **Modalità Rapida**: nasconde RBAC complesso, workflow di approvazione, trigger API e configurazioni di rete avanzate. Offre un flusso guidato in 3 passi: 1\) Scegli un layout pronto da libreria template (o 1 zona full-screen), 2\) Trascina foto/video/PDF/link, 3\) Seleziona gli schermi e clicca "Pubblica".  
  * In **Modalità Avanzata**: sblocca l'editor canvas completo, permessi per zona, approvazioni, override orari, trigger, Wayfinder e telemetria dettagliata.  
* **Editor Drag-and-Drop di Nuova Generazione:** snap magnetico alle griglie, allineamento intelligente, anteprima live in tempo reale direttamente nel browser (simulazione fedele del player), libreria di preset pronti (16:9, 9:16 verticale, ultrawide, 2/3/4 zone), undo/redo illimitato e duplicazione rapida.  
* **Dashboard 100% Responsive da Mobile:** progettata fin dall'inizio per operare comodamente da smartphone in mobilità (approvazione rapida di contenuti in attesa, caricamento immediato di una foto dal rullino in una zona, attivazione di un messaggio di emergenza o cambio playlist, verifica dello stato online/offline dei dispositivi su mappa).

## **4.4 Template Multizona, Audio, Playlist, Override Orari e Trigger Esterni (Req. 5, 8, 9, 19, 24\)**

* **Template Grafici Multizona:** canvas con coordinate percentuali/normalizzate (adattamento automatico a risoluzioni diverse con stesso aspect ratio) o pixel-esatti (per videowall). Ogni zona supporta: coordinate X/Y, dimensioni W/H, z-index (sovrapposizione con trasparenze/alpha), rotazione, bordi/sfondi, e **toggle indipendente Audio ON/OFF \+ livello volume dedicato (0-100%)** per evitare sovrapposizioni sonore indesiderate tra più zone video.  
* **Gerarchia di Riproduzione a Priorità (Risolve Req. 8, 9 e 24):** ogni zona e ogni template segue una pila di priorità chiara e deterministica:  
  1. **Priorità 1 — Emergency Override:** interruzione immediata (es. allarme incendio/evacuazione) su tutto lo schermo o su gruppo geografico.  
  2. **Priorità 2 — Trigger Esterno Attivo:** cambio temporaneo di template o contenuto in una zona scatenato da un evento esterno (con durata TTL configurabile o comando di reset).  
  3. **Priorità 3 — Contenuto Programmato ad Orario Specifico per Zona (Timed Slot Override, Req. 24):** uno specifico contenuto programmato per andare in onda in una determinata zona a un'ora esatta (es. "Promo Pranzo" dalle 12:00 alle 12:05 oppure "Annuncio Chiusura" alle 19:45) interrompe o si inserisce con precedenza assoluta rispetto alla normale playlist in loop di quella zona, per poi restituire automaticamente il controllo alla playlist base al termine.  
  4. **Priorità 4 — Playlist Base di Zona / Pianificazione Template (Dayparting):** rotazione ordinaria programmata per fasce orarie, giorni della settimana e intervalli di date.  
  5. **Priorità 5 — Fallback Sicuro:** contenuto di emergenza locale garantito (es. logo aziendale statico) se la playlist è vuota o corrotta.  
* **Motore di Trigger Esterni (Req. 8):**  
  * **Webhook / REST API sicure:** autenticazione tramite API Key con scope limitato (es. autorizzata solo su specifici schermi o zone) \+ firma crittografica HMAC-SHA256 del payload e protezione anti-replay tramite timestamp/nonce.  
  * **Topic MQTT:** ascolto di eventi da broker locali o Home Assistant (es. sensore di presenza, apertura porta, meteo, stato cassa/eliminacode).  
  * **Polling Feed Esterni & Calendari:** cambio automatico basato su eventi iCal/CalDAV (es. sale riunioni occupate/libere), feed JSON/XML/RSS, soglie meteo o flussi CAP (Common Alerting Protocol).  
  * **Trigger Locali sul Client:** input tastiera/HID, lettori barcode/RFID/NFC collegati via USB, porte seriali o pin GPIO (su Raspberry Pi/Linux).

## **4.5 Motore Multimediale, Interattività e Deeplink Web (Req. 10, 11, 12\)**

* **Formati Supportati:**  
  * Video: MP4, WebM, MKV (H.264, H.265/HEVC, VP9, AV1) con pre-caricamento seamless tra clip.  
  * Immagini: PNG, JPEG, WebP, AVIF, SVG, GIF animate (con transizioni configurabili).  
  * Audio: MP3, AAC, OGG, FLAC (anche come sottofondo in zona audio dedicata).  
  * Documenti: PDF multipagina con rendering nativo ad alta risoluzione (PDFium) e avanzamento automatico temporizzato o sfogliabile via touch.  
  * Web: pagine HTML5 locali (pacchetti ZIP offline) o URL remoti.  
  * Streaming Live: RTSP (telecamere/NVR), HLS (.m3u8), MPEG-DASH, RTMP e WebRTC a bassa latenza.  
* **Interattività Granulare (Req. 11):** flag "Interattivo" attivabile sia a livello di **singola zona** (es. zona sinistra touch, zona destra solo visione non cliccabile) sia a livello di **singolo contenuto** (es. solo un PDF catalogo o una pagina web specifica abilita il touch). Include un **Timeout di Inattività** configurabile: dopo N secondi senza tocchi, il dispositivo torna automaticamente al template/playlist principale e ripulisce la sessione WebView (cache/cookie/scroll) per l'utente successivo.  
* **Intercettazione Click e Deeplink in Contenuti Web (Req. 12):** la WebView integra un intercettatore di navigazione e un bridge JavaScript controllato che riconosce uno schema URI dedicato (es. `signage://...`) e messaggi postMessage autenticati:  
  * `whysignage://playlist/switch?zone=main&id=promo_estate`  
  * `whysignage://template/load?id=kiosk_menu&timeout=120`  
  * `whysignage://zone/mute?zone=video_1&muted=false`  
  * `whysignage://wayfinder/open?dest=sala_conferenze`  
  * `whysignage://event/emit?name=button_cta_clicked&meta=offerta_1`  
    Ogni azione permessa è governata da una **allowlist di permessi** definita sul template (così una pagina web esterna non fidata non può mai invocare comandi di sistema o cambiare configurazioni non autorizzate).

## **4.6 Mappa Geografica Centralizzata della Flotta (Req. 13\)**

* Interfaccia basata su **MapLibre GL JS \+ OpenStreetMap** con clustering automatico quando sono presenti molti schermi vicini.  
* Posizionamento dei dispositivi tramite coordinate GPS inserite manualmente, geocoding dell'indirizzo o geolocalizzazione del dispositivo.  
* **Indicatori di stato a colpo d'occhio (color-coded):**  
  * Verde: Online e in riproduzione regolare.  
  * Giallo: Online con avvisi (spazio disco basso, drift orologio NTP oltre soglia, temperatura elevata, download media in ritardo).  
  * Rosso: Offline oltre soglia heartbeat o allarme di sicurezza (manomissione file rilevata).  
* Click su un marker: pannello laterale rapido con anteprima live screenshot, template in onda, statistiche CPU/RAM/disco, log errori recenti e pulsanti di azione rapida (riavvio, refresh playlist, override immediato).

## **4.7 Controllo Crittografico dell'Integrità dei Contenuti (Req. 14\)**

Per impedire che chi ha accesso fisico a un dispositivo sostituisca localmente un video o un'immagine sul disco mandando in onda materiale non approvato:

1. **Manifest Firmato Asimmetricamente:** il server firma ogni manifest di configurazione/playlist con una chiave privata **Ed25519**. Il client possiede solo la chiave pubblica pinnata al momento del pairing (quindi anche avendo accesso root sul client, un attaccante non può forgiare una firma valida).  
2. **Hash SHA-256 per Ogni Asset:** il manifest firmato contiene l'hash SHA-256 esatto di ciascun file multimediale, PDF o pacchetto HTML5.  
3. **Doppia Verifica (Download \+ Pre-Riproduzione):**  
   * Al termine del download il Supervisor verifica l'hash SHA-256 prima di spostare il file nella cache verificata (in sola lettura).  
   * **Subito prima della messa in onda (Pre-Playback Gate):** il motore di riproduzione verifica la firma del manifest e ricontrolla l'integrità del file rispetto allo SHA-256 atteso (per file video molto grandi si combina controllo SHA-256 completo \+ monitoraggio filesystem inotify/FSEvents \+ verifica chunk/mtime+inode+hash incrementale per non introdurre lag nel passaggio tra clip).  
4. **Reazione Automatica alla Manomissione:** se un file fallisce la verifica, **non viene mai mandato in onda**. Il file viene immediatamente spostato in quarantena, il player mostra il contenuto successivo valido (o il fallback sicuro incorporato nel binario), avvia il ri-download pulito dal server e invia un alert critico di tipo `TAMPER_DETECTED` sulla mappa geografica e nell'audit log del server.

## **4.8 Algoritmo di Sincronizzazione Deterministica Multi-Dispositivo Senza Comunicazione P2P (Req. 15\)**

Per sincronizzare più schermi (es. un corridoio di negozi, vetrine affiancate o un videowall distribuito) senza richiedere traffico di rete tra i client:

* **Prerequisito Orologio:** tutti i dispositivi mantengono l'orologio sincronizzato in UTC tramite **NTP / Chrony** (con server NTP configurabile, incluso opzionalmente un server NTP integrato nella stessa macchina Linux centrale). Il Supervisor monitora continuamente lo scostamento (offset): se il drift supera la soglia (es. 50 ms), forza una risincronizzazione graduale (slew) e segnala un warning in dashboard.  
* **Funzionamento dell'Algoritmo Deterministico basato su Epoch:**  
  * Ogni playlist sincronizzata ha una durata totale esatta del ciclo T \= somma delle durate (d1 \+ d2 \+ ... \+ dn) espresse in millisecondi, e un timestamp di ancoraggio globale fisso t0 (es. 2026-01-01T00:00:00.000Z oppure l'orario di inizio schedulazione).  
  * In qualsiasi istante UTC sincronizzato t, ogni dispositivo calcola autonomamente e senza parlare con gli altri:  
    * posizione\_nel\_ciclo \= (t \- t0) mod T  
    * Indice dell'elemento k attivo tale che somma\_{i=1}^{k-1} d\_i \<= posizione\_nel\_ciclo \< somma\_{i=1}^{k} d\_i  
    * Offset di seek esatto all'interno del contenuto k: delta \= posizione\_nel\_ciclo \- somma\_{i=1}^{k-1} d\_i.  
  * **Pre-buffering e Aggancio al Frame:** ogni client pre-decodifica il primo frame dell'elemento \$k+1\$ circa 1-2 secondi prima della scadenza del contenuto corrente e rilascia la riproduzione (unpause) esattamente al tick del clock UTC calcolato. Per video lunghi, il player applica micro-correzioni impercettibili di playback speed (es. 0.995x \- 1.005x) se rileva un drift interno del decoder superiore a 40 ms rispetto al tempo teorico.  
  * **Vantaggio:** funziona su 2 come su 2.000 schermi, attraversa VLAN/firewall diversi e resta sincronizzato anche se internet cade per ore (finché i clock locali mantengono la stabilità quarzata).

## **4.9 Architettura Modulare a Plugin e Plugin Store (stile WordPress)**

Per mantenere il core della piattaforma estremamente snello, sicuro e facile da manutenere, tutte le funzionalità estese sono strutturate tramite un'architettura a plugin e distribuite attraverso un **Plugin Store integrato nella Dashboard**:

* **Catalogo Marketplace 1-Click:** interfaccia in dashboard stile WordPress con ricerca, categorie, changelog, badge "Ufficiale/Verificato", installazione/aggiornamento con un click da registry firmato e supporto per upload ZIP/repository privati.  
* **Struttura del Pacchetto Plugin (Store-Safe anche su iOS):** ogni plugin è un archivio firmato (`plugin.json`) composto opzionalmente da tre livelli:  
  * **1\. Estensione Backend Server (Sandbox WASM / Webhook):** logica lato server isolata eseguita in **WebAssembly (Wazero in Go)** con storage dedicato (`plugin_<id>_*`) o via connettore HTTP/Webhook per servizi esterni.  
  * **2\. UI di Configurazione Dashboard:** pannello admin modulare (Web Component / iframe sandboxato) integrato nella dashboard web (es. editor mappe Wayfinder, pannello credenziali WordPress/Nextcloud).  
* **3\. Widget Client Cross-Platform (HTML5/JS/SVG \+ SDK):** bundle offline eseguito nella WebView del client con permessi espliciti in allowlist (`whysignage-sdk.js`). Questa scelta garantisce la compatibilità al 100% con le policy di Apple App Store e Google Play (nessun download di codice binario nativo a runtime) e l'aggiornamento immediato su tutti e 5 gli OS.  
* **Monetizzazione Ecosystem:** lo Store supporta sia plugin gratuiti/open-source della community sia plugin ufficiali/commerciali premium.

## **4.10 Modulo Wayfinder Multipiano con QR Code Handoff (Plugin Ufficiale)**

Il Wayfinder è sviluppato come **Plugin Ufficiale** installabile dallo Store. Include un editor di planimetrie sul server per disegnare i grafi di percorrenza multipiano (con opzioni di accessibilità disabili), il calcolo del percorso A\* sul client e la generazione dinamica di QR Code per trasferire l'itinerario a una PWA mobile senza installare app.

## **4.11 Moduli Interattivi Futuri e Integrazioni Open-Source (Plugin Store)**

Tutti i connettori verso l'ecosistema open-source e le integrazioni hardware/AI sono realizzati come **Plugin Ufficiali dello Store**:

* **Integrazioni Open-Source (Plugin Ufficiali):** connettori pronti per **Home Assistant** (MQTT Auto-Discovery), **WordPress** (REST API), **Nextcloud** (sync cartelle), **n8n / Node-RED** (automation webhook), **Grafana** (dashboard embed sicura), **CalDAV / Zimbra** (sale riunioni) e endpoint Prometheus.  
* **Moduli AI Edge & Sensori (Plugin Avanzati):** webcam per conteggio anonimo presenze e dwell time GDPR-safe (OpenCV/ONNX Runtime), trigger visuali/facciali e assistenti vocali AI locali (Whisper/Ollama).

## **4.12 Multilingua Completo Server e Client (Req. 22\)**

* Architettura i18n basata su file JSON/ARB standardizzati per tutte le stringhe di interfaccia del server (web dashboard), del client (schermate di pairing, messaggi di sistema, UI del Wayfinder) e della PWA mobile.  
* Supporto per **contenuti multilingua nei POI del Wayfinder** e possibilità per l'utente finale di cambiare lingua direttamente sul totem interattivo (con ritorno automatico alla lingua predefinita al timeout di inattività).  
* Supporto nativo per lingue RTL (Right-to-Left, es. arabo/ebraico) e formati locali di data/ora.

# **5\. Funzionalità Aggiuntive dai Migliori Software di Digital Signage (Req. 26\)**

Per rendere la piattaforma competitiva fin da subito anche contro soluzioni enterprise consolidate, vanno incluse a roadmap queste funzionalità ad alto impatto:

1. **Proof-of-Play (PoP) Verificabile:** registrazione strutturata (con esportazione CSV/JSON/PDF) di ogni singolo passaggio pubblicitario o informativo andato effettivamente in onda (ID dispositivo, ID media, timestamp esatto inizio/fine, durata reale), indispensabile per reti retail media e audit.  
2. **Gestione Energetica Schermi (HDMI-CEC e DDC/CI):** accensione e spegnimento automatico dei monitor collegati in base agli orari di apertura (risparmio energetico fino al 50% e maggiore durata dei pannelli), controllabile anche manualmente da remoto.  
3. **Live Screenshot Remoto su Richiesta:** cattura istantanea (o periodica) di ciò che è effettivamente renderizzato sullo schermo del client, visualizzabile dalla dashboard o dalla mappa per verificare a colpo d'occhio eventuali problemi di layout o cavi.  
4. **Bandwidth Throttling e Finestre di Download:** limitazione configurabile della banda usata per scaricare i media (es. max 5 Mbps durante l'orario lavorativo, illimitata dalle 02:00 alle 06:00) per non saturare la connessione aziendale.  
5. **LAN Edge Cache / Proxy di Sede:** in sedi con decine di schermi (es. un centro commerciale con 40 monitor), un solo nodo locale (o un piccolo container proxy) scarica i file 4K dal server centrale una sola volta e li distribuisce in rete locale Gigabit a tutti gli altri client.  
6. **Data-Bound Widgets Dinamici:** widget integrati collegabili a fonti dati esterne (JSON/REST API, CSV, Google Sheets, RSS, Meteo, Orari Trasporti, Eliminacode) per creare listini prezzi, menù board e bacheche che si aggiornano in tempo reale senza dover rigenerare video o immagini.  
7. **Videowall & Bezel Compensation:** combinazione nativa tra l'algoritmo di sincronizzazione deterministica (Req. 15\) e il ritaglio coordinate con compensazione dello spessore cornice (bezel) per trasformare più monitor standard in un unico videowall sincronizzato.  
8. **Audit Log Completo di Sicurezza:** tracciamento immutabile di chi ha effettuato login, chi ha caricato/approvato/rifiutato un contenuto, chi ha modificato i permessi o attivato un override.

# **6\. Modello Dati Concettuale (Entità Principali)**

| Entità | Campi Chiave | Relazioni e Note |
| :---- | :---- | :---- |
| **Workspace / Organization** | `id`, `name`, `ui_mode` (easy/pro), `default_locale`, `settings_json` | Supporta nativamente istanza singola nel Core e isolamento multi-tenant nell'add-on commerciale. |
| **User & Role** | `id`, `email`, `password_hash`, `role_id`, `locale`, `permissions_json` | RBAC granulare collegabile a gruppi di dispositivi e singole zone. |
| **Device** | `id`, `name`, `os_type`, `app_version`, `pairing_status`, `public_key`, `lat`, `lng`, `group_id`, `power_schedule`, `last_heartbeat`, `status` | Rappresenta ogni client Linux, Windows, macOS, Android o iOS; \`pairing\_status\` gestisce gli stati \`pending / approved / revoked\`. |
| **MediaAsset** | `id`, `filename`, `mime_type`, `size_bytes`, `duration_ms`, `sha256_hash`, `storage_key`, `metadata_json` | File deduplicati tramite SHA-256; immutabili una volta pubblicati. |
| **Template & Zone** | `id`, `name`, `width`, `height`, `zones[]` (`id`, `x`, `y`, `w`, `h`, `z_index`, `audio_enabled`, `volume`, `interactive`, `owner_role_id`, `approval_policy`) | Definisce la struttura grafica e i permessi/approvazioni a livello di singola zona. |
| **Playlist & PlaylistItem** | `id`, `name`, `sync_enabled`, `epoch_anchor`, `items[]` (`media_id`, `duration_ms`, `order`, `interactive_override`, `schedule_rule`) | Gestisce sia le playlist di contenuto per zona sia le playlist di cambio template. |
| **ZoneOverride** | `id`, `zone_id`, `target_devices[]`, `media_id`, `start_time`, `end_time`, `recurrence_rule`, `priority` | Implementa i contenuti programmati ad orari specifici con precedenza (Req. 24). |
| **ApprovalRequest** | `id`, `resource_type`, `resource_id`, `submitted_by`, `status`, `required_approvals`, `reviews[]` (`reviewer_id`, `decision`, `comment`, `timestamp`) | Gestisce il flusso di revisione singolo o multi-revisore (Req. 7). |
| **TriggerRule** | `id`, `type` (webhook/mqtt/ical/emergency), `auth_config`, `action_payload`, `ttl_seconds`, `enabled` | Regole per eventi esterni e interruzioni prioritarie (Req. 8). |
| **WayfinderBuilding / Floor / Graph** | `building_id`, `floors[]` (`svg_asset_id`, `scale`), `nodes[]` (`x`, `y`, `floor_id`, `type`, `poi_i18n`), `edges[]` (`from`, `to`, `weight`, `accessible`) | Struttura completa per editor mappe multipiano, routing A\* e PWA mobile (Req. 23). |
| **Telemetry & ProofOfPlay** | `device_id`, `timestamp_utc`, `metrics_json` / `media_id`, `played_ms`, `interaction_events[]` | Dati ottimizzati in tabelle time-series o partizionate per statistiche rapide senza appesantire il DB operativo. |
| **EnrollmentToken** | `id`, `token_hash`, `target_group_id`, `max_uses`, `used_count`, `expires_at`, `require_manual_approval` | Usata per deploy massivi sicuri via QR code. |

# **7\. Roadmap di Sviluppo a Fasi**

## **Fase 1 — Foundation & MVP Core (Settimane 1–10)**

Obiettivo: avere un sistema funzionante end-to-end, installabile via Docker e con player stabile sui 5 OS.

* **Distribuzione Store-First & Onboarding Zero-Config:** pacchettizzazione client autonomo (Package ID: `com.whysignage.player`, Flatpak: `com.whysignage.Player`) con associazione rapida tramite "Server ID" e connessione sicura via Tunnel Rendezvous/Relay E2E.  
* **PoC Critico (Settimana 1–2):** validazione su Linux Desktop di Flutter \+ media\_kit (libmpv) multivideo simultaneo \+ WebView integrata (CEF/WebKitGTK) con compositing multizona.  
* Server centrale in Go (`ghcr.io/whysignage/server`) con supporto SQLite (zero-config) \+ PostgreSQL, autenticazione base, storage media CAS con SHA-256 e firma manifest Ed25519.  
* Web Dashboard responsive con **Modalità Rapida (Easy Mode)**, gestione dispositivi con Protocollo di abbinamento Zero-Trust con codice monouso sullo schermo, conferma esplicita lato server, chiave Ed25519 pinnata e Pairing Lock Mode anti-bruteforce, editor template multizona base (drag-and-drop) con toggle audio per zona.  
* Client Supervisor (Go) \+ Flutter Player (Linux, Windows, macOS, Android, iOS): riproduzione video/immagini/PDF/streaming, cache offline-first, verifica integrità SHA-256 pre-playback, sincronizzazione deterministica basata su NTP/Epoch (Req. 15).  
* Predisposizione delle interfacce e specifiche base per l'architettura a Plugin (SDK WebAssembly e `whysignage-sdk.js`).

## **Fase 2 — Governance, Interattività e Osservabilità (Settimane 11–18)**

Obiettivo: abilitare i casi d'uso aziendali avanzati e il controllo completo della flotta.

* **Plugin Engine & Plugin Store v1:** pubblicazione dello Store integrato in dashboard con supporto all'installazione/aggiornamento 1-click da registry firmato.  
* **Pubblicazione su Store Ufficiali:** rilascio dell'app autonoma client su Apple App Store, Microsoft Store, Google Play Store e Flathub.

* RBAC completo, assegnazione zone a ruoli differenti e workflow di approvazione singolo/multi-revisore con notifiche.  
* Contenuti programmati ad orario specifico per zona con priorità (Req. 24\) e Modalità Avanzata (Pro Mode).  
* Interattività granulare per zona/contenuto, timeout inattività, intercettazione click/deeplink WebView (`whysignage://`) con allowlist.  
* Mappa geografica interattiva della flotta (MapLibre \+ OpenStreetMap), telemetria hardware/touch, Live Screenshot remoto e Proof-of-Play (PoP).  
* Internazionalizzazione completa (i18n) Server e Client \+ OTA Auto-Update atomico A/B.

## **Fase 3 — Wayfinder, Trigger e Integrazioni Open-Source (Settimane 19–26)**

Obiettivo: arricchire l'ecosistema tramite il Plugin Store e connettori ad alto valore.

* **Rilascio Plugin Ufficiale Wayfinder Multipiano:** editor planimetrie, grafo accessibilità, routing A\* e PWA mobile via QR code handoff.  
* **Rilascio Plugin Ufficiali Ecosistema Open-Source:** connettori pronti per Home Assistant (MQTT Auto-Discovery), WordPress, Nextcloud, n8n, Grafana e CalDAV.  
* Motore Trigger completo: Webhook firmati HMAC, MQTT, Emergency Override (CAP).  
* Controllo HDMI-CEC / DDC-CI, bandwidth throttling e LAN Edge Cache proxy.

## **Fase 4 — Moduli AI Edge & Livello Commerciale Open Core (Settimane 27+)**

Obiettivo: sostenibilità economica e apertura a scenari interattivi avanzati.

* Plugin SDK locale su client per moduli futuri: webcam/computer vision anonima (conteggio presenze, dwell time GDPR-safe), microfoni/AI vocale locale, sensori hardware.  
* Rilascio estensioni commerciali Open Core: Multi-tenancy, White-label, SSO aziendale (OIDC/SAML/LDAP) e portale gestito Cloud opzionale.

# **8\. Decisioni Aperte da Finalizzare Prima dello Sviluppo**

1. **Decisione Chiusa — Brand Ufficiale:** Confermato **WhySignage** (`whysignage.com`, `github.com/whysignage`, `com.whysignage.player`, `whysignage://`).  
2. **1\. Verifica contrattuale Alignerr e scelta licenza Core:** verificare eventuali clausole contrattuali sull'IP prima di iniziare lo sviluppo; confermare la scelta tra AGPLv3 (puro open-source OSI) o repository inizialmente privato con CLA.  
3. **2\. Target hardware Linux headless opzionale:** definire se supportare solo distribuzioni Desktop/Wayland/X11 oppure includere fin dalla Fase 1 anche Raspberry Pi headless senza desktop environment (DRM/KMS via flutter-pi/elinux).

