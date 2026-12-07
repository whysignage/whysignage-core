# Studio Preventivo — WhySignage Dynamic QR Hub (QR Dinamici Immutabili, Form Contatti, Wi-Fi & Analytics)

**Data:** 7 Dicembre 2026  
**Ambito:** `whysignage-core` (`v2.34`) + `whysignage-sdk` (plugin ufficiale `com.whysignage.qr-hub`)  
**Obiettivo:** Permettere di stampare o mostrare sui monitor un singolo QR Code con URL corto permanente `/q/{code}` e cambiarne istantaneamente la destinazione lato backoffice senza dover mai ristampare il QR.

---

## 1. Benchmark Competitivo Mondiale (2025/2026)

| Piattaforma | Piano Base Dinamico | Piani Medi / Pro | Funzioni chiave confrontate |
| :--- | :--- | :--- | :--- |
| **Uniqode (Beaconstac)** | ~$9–15 / mese | ~$49 – $99+ / mese | Form nativi post-scansione, Wi-Fi, vCard, analytics dispositivo/geo |
| **QR TIGER** | ~$7–10 / mese (Free max 3) | ~$20 – $40+ / mese | Redirect dinamici, Wi-Fi, multi-URL, tracking scansioni |
| **Bitly QR** | ~$10–12 / mese | ~$35 – $300+ / mese | Short link unificati + statistiche click/scansioni |
| **Flowcode** | ~$25 / mese | ~$50 – $200+ / mese | Flowpage mobile landing, analytics campagne TV/print |
| **Hovercode** | ~$12 / mese | ~$29+ / mese | SVG/PNG custom, tracking scansioni base |

---

## 2. Architettura: Redirect Immutabile + Easy & Pro Mode

1. **Codice Corto Permanente (`/q/{code}`):**
   - Il QR stampato su vetrine, tavoli o mostrato sui display punta sempre a `/q/{code}` (e opzionalmente può mostrare direttamente uno schermo vetrina tramite `/qr/display/{code}`).
   - Cambiando in backoffice `target_type` (es. da *Wi-Fi* a *Menu del Giorno*, oppure da *Link Sito* a *Form Raccolta Contatti*), lo stesso identico QR stampato continua a funzionare senza alcuna modifica fisica.
2. **Tipi di Destinazione Supportati (14 lingue + RTL `ar`/`he`):**
   - `url`: redirect URL esterno con append automatico dei parametri **UTM (`utm_source`, `utm_medium`, `utm_campaign`)**.
   - `content`: collegamento nativo a contenuti WhySignage (*Menu Digitale*, *Elimina Code*, *Wayfinder*, *Playlist* o *Asset Media*).
   - `form`: pagina mobile con form personalizzabile di raccolta lead/contatti/consensi, salvataggio su DB (`qr_form_submissions`), export CSV e notifica Webhook.
   - `wifi`: portale mobile Wi-Fi Ospiti (WPA2/WPA3/WEP/nopass) con **QR nativo standard `WIFI:T:WPA;S:...;P:...;;`** inquadrabile da iOS/Android + copia rapida password con 1 tap.
   - `vcard`: biglietto da visita digitale interattivo con download diretto `.vcf`.
3. **Analitica Riservata & GDPR-Safe:**
   - Conteggio scansioni totali, scansioni uniche giornaliere tramite hash SHA-256 non reversibile (IP+UA+Sale), breakdown per OS (iOS / Android / Desktop / Other), serie giornaliere, orarie e tasso di conversione form.
4. **Integrazione Doppia Modalità Core (`Easy Mode` & `Pro Mode`):**
   - **Modalità Rapida (Easy Mode):** creazione guidata in 3 passaggi (*Cosa aprire* -> *Titolo e contenuto* -> *QR pronto da scaricare SVG/PNG HD 1024px o inviare su Monitor*).
   - **Modalità Avanzata (Pro Mode):** controllo completo UTM, date di scadenza, slug personalizzato, editor form avanzato, lista lead con export CSV, grafici analytics e Playlist 1-Clic.

---

## 3. Strategia Prezzi Consigliata

- **WhySignage Core Self-Hosted (`AGPLv3`): 100% GRATUITO e ILLIMITATO** (codici dinamici illimitati, scansioni illimitate, form e Wi-Fi inclusi).
- **WhySignage Cloud:** **incluso gratuitamente** nei piani **Business (14 €/schermo/mese)** e **Agency (da 299 €/mese)**.
- **Add-on opzionale su Starter (9 €/schermo/m) / White-Label:** **6 €/mese** (o **5 €/mese** annuale) per pacchetto QR Dinamici & Lead Forms illimitati (~50–75% più economico di Uniqode / Bitly / Flowcode).

*(Nota: nessuno SKU Stripe viene attivato automaticamente in `whysignage-cloud` in questa release.)*
