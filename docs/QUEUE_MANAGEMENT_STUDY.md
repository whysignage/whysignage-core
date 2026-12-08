# Studio Preventivo — WhySignage Smart Queue (Elimina Code Professionale con QR Code)

**Data:** 7 Dicembre 2026  
**Ambito:** `whysignage-core` (motore coda, backoffice web, PWA mobile check-in/ticket, tabellone signage, QR generator) + `whysignage-sdk` (plugin ufficiale `com.whysignage.queue`)  
**Stato:** Specifiche tecniche e commerciali approvate per l'implementazione v2.32

---

## 1. Decisione Architetturale: Hybrid Core + Plugin Ufficiale Store

Un elimina code professionale per negozi, farmacie, cliniche, sportelli pubblici e uffici non può vivere come semplice widget HTML isolato in iframe perché richiede:
1. **Stato transazionale atomico e persistente** (numerazione progressiva concorrente senza doppi biglietti, reset giornaliero per fuso orario, gestione sportelli e trasferimenti);
2. **Endpoint pubblici mobile senza login** per la scansione QR da smartphone (`/queue/join/{slug}` e `/queue/ticket/{token}`) + protezione anti-abuso (rate limit + HMAC QR rotante);
3. **Aggiornamenti in tempo reale sub-secondo** verso display signage, backoffice operatori e smartphone in coda (SSE `/api/v1/public/queue/{slug}/stream` + WebSocket workspace `queue_updated`).

Per questo motivo si adotta la **stessa architettura già usata con successo in WhySignage per Wayfinder e Radio In-Store**:
- **Engine transazionale, DB dual-dialect (SQLite + PostgreSQL), RBAC, Console Operatore/Configurazione/Analytics, PWA Mobile cliente, Tabellone TV e Generatore QR SVG puro Go** integrati nativamente in `whysignage-core`.
- **Plugin Ufficiale `com.whysignage.queue`** (MIT) registrato nel **Plugin Store** di `whysignage-core` e distribuito in `whysignage-sdk/plugins/queue/` con widget live configurabile per schermi multizona e scheda di configurazione nel backoffice plugin.

---

## 2. Analisi Funzionale Completa

### 2.1 Lato Cliente (Smartphone via QR Code — Zero App da Installare)
- **Check-in istantaneo (`/queue/join/{slug}`):** apertura tramite QR mostrato sul display o sul cartello d'ingresso, rilevamento automatico della lingua tra **tutte le 14 lingue** supportate (`it`, `en`, `es`, `fr`, `de`, `pt-PT`, `pt-BR`, `pl`, `ru`, `zh`, `hi`, `ja`, `ar` RTL, `he` RTL) con selettore manuale.
- **Scelta servizio:** elenco servizi attivi con colore, stima di attesa in minuti calcolata dinamicamente su media reale e numero persone già in coda, nome opzionale cliente.
- **Protezione anti-abuso remota:** token HMAC opzionale integrato nel QR (`?qt=...`) con rotazione automatica configurabile (es. ogni 60–300 s) sul display in negozio per evitare emissioni di ticket da remoto fuori sede; salvataggio in `localStorage` del ticket attivo per recupero automatico al refresh.
- **Live Ticket PWA (`/queue/ticket/{token}`):** numero ticket in evidenza, posizione live davanti a sé, sportello assegnato, connessione SSE in tempo reale (con fallback polling automatico), banner visivo ad alto contrasto + vibrazione + segnale audio al momento della chiamata, pulsante **Lascia la coda**.

### 2.2 Lato Display / Sala d'Attesa (`/queue/board/{slug}`)
- **Modalità Fullscreen TV** e **Modalità Compact Sidebar (`?layout=compact`)** per layout multizona accanto a promozioni o notizie.
- **Chiamata corrente gigante** con animazione flash a ogni chiamata o richiamo (`recall_count`), elenco ultime chiamate, riepilogo attese per servizio.
- **Audio Chime + Sintesi Vocale (TTS):** doppio tono Web Audio API + annuncio vocale Web Speech nella lingua impostata.
- **QR Code SVG vettoriale nitido generato in puro Go** (zero dipendenze CDN esterne, compatibile LAN/air-gapped) con aggiornamento automatico sincronizzato alla finestra di rotazione HMAC.

### 2.3 Lato Backoffice Web (`QueueView` + Easy & Pro Mode)
- **Postazione Operatore (Desk Live):** selettore sede e sportello, stato sportello (`aperto`, `pausa`, `chiuso`), card turno corrente con azioni 1-clic (**Chiama Prossimo**, **Richiama**, **Inizia Servizio**, **Completa**, **Assente**, **Trasferisci** verso altro servizio), filtro per servizio, chiamata diretta dalla lista in attesa, **emissione manuale reception** per utenti sprovvisti di smartphone.
- **Display & QR Code:** anteprima QR dal vivo, link rapidi copiabili (`/queue/join/{slug}`, `/queue/board/{slug}`, `/queue/board/{slug}?layout=compact`), stampa cartello A4 pronta per l'ingresso, creazione **Playlist Tabellone 1-Clic** pronta per gli schermi.
- **Configurazione & Reset:** multi-sede con timezone IANA, lingua default (14 lingue), capienza coda (`max_waiting`), rotazione QR HMAC, colori, messaggi di benvenuto/footer, reset giornaliero automatico + reset manuale, CRUD servizi (prefisso lettera, priorità 0–100, durata stimata, colore) e sportelli (assegnazione filtri per servizio).
- **Analytics & SLA:** KPI (`Emessi`, `In Attesa`, `Serviti`, `Assenti`, `Attesa Media`, `Durata Media Servizio`), dettaglio per servizio e sportello, esportazione **CSV**.
- **Integrazione Webhook & Eventi:** emissione eventi workspace (`queue_ticket_issued`, `queue_ticket_called`, `queue_ticket_completed`, `queue_ticket_noshow`) compatibili con n8n, Home Assistant o gateway SMS/WhatsApp esterni portati dal cliente (**BYO**).

---

## 3. Studio Comparativo Globale & Modello Economico Consigliato

### 3.1 Benchmark Prezzi Mercato Mondiale (2025/2026)

| Piattaforma | Modello di Prezzo | Fascia di Prezzo Rilevata | Limiti / Note |
| :--- | :--- | :--- | :--- |
| **Qminder** | Per utenti / Tier | ~$869 – $1.149 / mese (~800–1.060 €) | Include sedi illimitate ma costo elevato per singola sede |
| **Skiplino** | Per sede / mese | ~$99 – $399 / mese per sede (~92–370 €) | Moduli appuntamenti e queue separati |
| **Waitwhile** | Per visite + sedi + SMS | Free (50 visite/m) · Starter ~$29–31 · Business ~$49–55+ / m | Soprapprezzo SMS e limiti visite mensili |
| **Qmatic** | Enterprise su preventivo | Quote Enterprise + hardware proprietario | Costi elevati di setup e terminali dedicati |

### 3.2 Strategia di Monetizzazione Raccomandata per WhySignage

1. **WhySignage Core Self-Hosted (GNU AGPLv3): GRATUITO e ILLIMITATO**
   - Nessun limite artificiale su sedi, sportelli o ticket per chi ospita in autonomia.
   - **Costo vivo infrastrutturale: 0 €** perché il check-in avviene tramite QR + PWA sul browser del cliente (nessun costo SMS per biglietto).
   - Massimizza l'adozione organica e differenzia WhySignage come unica piattaforma di digital signage open source con elimina code integrato nativo.

2. **WhySignage Cloud (`cloud.whysignage.com`): INCLUSO nei piani Business (14 €/schermo/mese) e Agency (da 299 €/mese)**
   - Includerlo senza costi aggiuntivi in **Business** e **Agency** abbatte il costo totale per il cliente (signage + elimina code allo stesso prezzo del solo signage rispetto ai competitor da 49–399 €/mese).
   - Margine infrastrutturale preservato (>90%) perché SSE/SQLite/PostgreSQL leggero ha overhead trascurabile rispetto allo streaming video.

3. **Add-on opzionale su piano Starter (9 €/schermo/mese) o Licenza Commerciale White-Label:**
   - **Queue Pro Add-on consigliato:** **12 € / mese per sede** (oppure **10 € / mese** con fatturazione annuale — *120 €/anno*).
   - È circa il **60–90% più economico** rispetto a Waitwhile Business / Skiplino / Qminder, restando estremamente redditizio (~95% margine lordo).
   - Eventuali notifiche SMS/WhatsApp restano **BYO (Bring Your Own Webhook / Twilio)** via modulo Webhook di Core per garantire zero costi variabili incontrollati sul Cloud.

*(Nota operativa: nessun nuovo SKU Stripe viene attivato automaticamente su `whysignage-cloud` in questa release; l'eventuale SKU commerciale `whysignage_queue_location_month/year` verrà attivato solo su conferma dedicata.)*
