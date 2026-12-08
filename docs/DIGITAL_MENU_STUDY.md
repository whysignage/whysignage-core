# Studio Preventivo — WhySignage Smart Menu (Menu Digitale, Monitor In Evidenza, QR Scaricabili & Ordini al Tavolo)

**Data:** 7 Dicembre 2026  
**Ambito:** `whysignage-core` (motore catalogo, promozioni, ordini al tavolo, stato consegna per singolo piatto, SSE real-time, generatore QR SVG puro Go scaricabile, menu web/embed per sito, tabellone monitor in evidenza, backoffice 14 lingue) + `whysignage-sdk` (plugin ufficiale `com.whysignage.menu`)  
**Stato:** Specifiche tecniche e commerciali approvate per l'implementazione v2.33

---

## 1. Benchmark Competitivo Mondiale (2025/2026)

### 1.1 Piattaforme QR Menu & Table Ordering

| Piattaforma | Modello di Prezzo | Fascia Rilevata | Commissioni / Note |
| :--- | :--- | :--- | :--- |
| **FineDine** | Abbonamento annuo a scaglioni + add-on | ~$27 – $135+ / mese per sede | Menu digitale + tablet; pacchetti AI/CRM/pagamenti solo sui piani superiori |
| **MenuTiger** | Tier mensili per sedi/tavoli/ordini | $0 Free (10 tavoli, 75–200 ordini/m) · $17 Regular · $46 Advanced · $119 Premium | 0% commissione ordini; custom domain / POS spesso come add-on ($20–30/m) |
| **GloriaFood (Oracle)** | Core gratuito + add-on modulari | Free base · Promo ~$19/m · Pagamenti ~$29/m · POS ~$49/m | **End-of-life annunciata per il 30 Aprile 2027** (nuove registrazioni chiuse — forte opportunità di migrazione) |
| **Orderlina** | Abbonamento SaaS per sede | ~$20 – $30+ / mese per sede | Menu QR web-based leggero senza app nativa |
| **me&u** | Ibrido Enterprise (canone + setup + %) | Canone mensile + setup + ~5% per ordine | Pensato per grandi pub/food hall; erosione significativa del margine sugli ordini |

### 1.2 Software Digital Signage per Menu Board su Monitor

| Piattaforma | Prezzo per Schermo / Mese | Limiti rispetto a WhySignage v2.33 |
| :--- | :--- | :--- |
| **Yodeck** | $8 Basic · $12 Premium · $16 Enterprise | Solo menu visivo su monitor; nessun QR scaricabile con catalogo vivo, nessun carrello o tracciamento consegne al tavolo |
| **OptiSigns** | $9–10 Standard · $11,25–15 Pro · $30+ Enterprise | Menu board separato da eventuali strumenti di ordering esterni |
| **AIScreen** | $10 Essential · $17+ Business Plus | Template statici/sync senza motore ordini al tavolo e sconti unificati |
| **NoviSign** | $14 Business · $17–25+ Plus/Premium | Ricco su widget feed, privo di flusso completo ordini tavolo + stato consegna piatti |
| **ScreenCloud** | $20–24 Core · $30–36 Pro | Costo elevato per singolo locale indipendente e focalizzato solo su display |

**Gap di mercato sfruttato da WhySignage:** praticamente tutti gli operatori devono pagare **due abbonamenti separati** (uno per i monitor in sala/vetrina e uno per il menu QR con ordini/promozioni). WhySignage unifica in un solo database e un solo pannello **Monitor Promo/Board + QR Menu Smartphone + Link/Embed Sito Web + Ordini al Tavolo con tracking consegna piatto per piatto**.

---

## 2. Architettura Tecnica: Hybrid Core + Plugin Ufficiale Store (`com.whysignage.menu`)

1. **Core Engine (`whysignage-core`):**
   - **Database dual-dialect SQLite & PostgreSQL (`033_digital_menu.sql`):** `menu_venues`, `menu_categories`, `menu_items`, `menu_tables`, `menu_promotions`, `menu_orders`, `menu_order_items` con prezzi e totali in centesimi interi (`*_cents`) per evitare errori in virgola mobile.
   - **RBAC dedicato:** `menu.read`, `menu.operate` (stato ordini, consegne al tavolo, sconti operativi), `menu.manage` (catalogo, prezzi, tavoli, promozioni, impostazioni).
   - **API Pubbliche zero-login & Realtime SSE:** `/api/v1/public/menu/{slug}/state`, `/stream` (SSE per monitor e client web), `/qr.svg` (con supporto `?table=T01&download=1` per scaricare file vettoriali pronti per la stampa su tavoli/cavalieri/vetrine), `/media/{mediaID}` (proxy controllato esclusivamente per immagini legate al locale nel CAS con MIME `image/*`), `POST /orders`, `GET /api/v1/public/menu-order/{token}` + `/stream`.
   - **Pagine Web / Mobile / Display senza CDN esterne (tutte le 14 lingue con RTL per `ar` ed `he`):**
     - `/menu/{slug}` (e `/menu/{slug}?embed=1` con header `Content-Security-Policy: frame-ancestors *` per integrazione iframe su qualsiasi sito web aziendale + link diretto condivisibile): catalogo ricercabile, filtri dietetici, esclusione allergeni (tutti i 14 allergeni UE), prezzi promo barrati, selezione tavolo (`?table=...`), carrello interattivo, codice sconto e invio ordine con calcolo **lato server** di sconti e totali.
     - `/menu/order/{token}`: pagina stato ordine live per il cliente con avanzamento in tempo reale e dettaglio **quantità consegnate al tavolo (`delivered_qty / quantity`) per ogni singolo piatto**.
     - `/menu/board/{slug}` (`?mode=featured|board|split` e `?layout=fullscreen|compact`): tabellone TV / totem per sala e vetrina con vetrina cinematica automatica dei prodotti **In Evidenza**, badge offerte, prezzi promozionali e **QR Code integrato** per far consultare/ordinare subito dal telefonino.
   - **Backoffice Web (`MenuView.tsx`, 14 lingue):** 5 aree (*Catalogo & In Evidenza*, *Ordini & Tavoli Live*, *Sconti & Offerte*, *QR Code, Tavoli & Sito Web* con download **SVG vettoriale**, **PNG HD 1024px**, stampa cartelli A4/tavoli, copia Link Sito & snippet `<iframe>` e Playlist Monitor 1-Clic, *Impostazioni & Analytics* con export CSV).
2. **Plugin Ufficiale MIT (`com.whysignage.menu`):**
   - Registrato nel **Plugin Store** di `whysignage-core` e distribuito in `whysignage-sdk/plugins/menu/` con widget live multilingua (14 lingue + RTL, fallback QR inline senza box rotti) e configuratore dashboard (`featured` / `board` / `split`).

---

## 3. Strategia Prezzi Consigliata (0% Commissioni)

1. **WhySignage Core Self-Hosted (`AGPLv3`): 100% GRATUITO e ILLIMITATO**
   - Nessuna commissione sugli ordini (0%), nessun limite su piatti, tavoli, QR scaricabili o sedi.
   - Costo vivo infrastrutturale: **0 €** (immagini servite dal CAS locale/S3 e ordering browser-only senza gateway SMS obbligatori).
2. **WhySignage Cloud (`cloud.whysignage.com`):**
   - **Consultazione Menu QR + Link Sito Web + Tabellone Monitor In Evidenza:** **INCLUSI GRATIS in tutti i piani Cloud** (anche Starter da 9 €/schermo/mese).
   - **Gestione Completa Ordini al Tavolo, Consegne per Piatto & Motore Sconti/Promo:** **INCLUSI GRATIS nei piani Business (14 €/schermo/mese) e Agency (da 299 €/mese)**.
   - **Add-on opzionale su Starter / White-Label Commerciale:** **15 € / mese per sede** (oppure **12 € / mese** con fatturazione annuale — *144 €/anno*), **0% commissioni** su ordini e tavoli illimitati.
   - **Posizionamento competitivo:** 40–85% più conveniente rispetto alla somma MenuTiger ($17–119/m) / FineDine ($27–135+/m) + OptiSigns/NoviSign ($14–25/schermo/m), ed è una naturale alternativa di migrazione per gli utenti GloriaFood in vista dell'EOL del 30 aprile 2027.

*(Nota operativa: nessuno SKU Stripe viene aggiunto automaticamente in `whysignage-cloud` con questo commit; l'eventuale attivazione commerciale sul catalogo Cloud seguirà su conferma separata.)*
