# Studio Preventivo — WhySignage Airport FIDS (Tabellone Voli Hotel & Aeroporti con Lettere Rotanti Split-Flap)

**Data:** 7 Dicembre 2026  
**Ambito:** `whysignage-core` (`v2.36`) + `whysignage-sdk` (plugin ufficiale `com.whysignage.airport-fids`)  
**Target principale:** Hotel vicino agli aeroporti, shuttle aeroportuali, lounge, autonoleggi, reception e info point turistici.

---

## 1. Analisi Fonti Dati Voli & Licenze Commerciali (2025/2026)

Nel settore aviazione quasi tutte le API "gratuite" più note (**OpenSky Network**, tier base **AviationStack**, tier trial **FlightAPI**) **vietano l'uso su display commerciali o forniscono solo vettori ADS-B grezzi senza gate/orari**. Progettiamo quindi il modulo in modo trasparente, legale ed estensibile:

| Fonte Dati | Uso Commerciale Gratuito | Chiave API | Utilizzo Consigliato |
| :--- | :--- | :--- | :--- |
| **Avinor Airport Feed (`asrv.avinor.no`)** | **Sì (Dati pubblici ufficiali)** | No (richiede attribuzione *"Flight data from Avinor"*) | Tabelloni live per i 43 aeroporti norvegesi |
| **Feed Pubblico Aeroporto / JSON-XML Custom** | Secondo feed ufficiale dello scalo locale | Opzionale / URL custom protetto SSRF (`netguard`) | Ideale per piccoli/medi aeroporti regionali o feed proprietari |
| **Modalità Navetta / Concierge Manuale + Simulatore Live** | **Sì (100% gratuito, zero dipendenze esterne)** | No | Demo commerciale immediata, hotel shuttle programmati e fallback offline |
| **AeroDataBox (BYO Key / RapidAPI)** | Piani commerciali economici da **~$7,50 – $19/mese** | Sì (BYO API Key) | **Miglior rapporto qualità/prezzo globale** per arrivi/partenze FIDS |
| **AviationStack / AirLabs / FlightAware AeroAPI / Schiphol API** | Con abbonamento commerciale provider ($49–$100+/m) | Sì (BYO API Key) | Clienti già titolari di licenza commerciale dedicata |

---

## 2. Architettura & Effetto Meccanico Solari Split-Flap

1. **Modalità Grafiche Altamente Personalizzabili (14 Lingue + RTL `ar`/`he`):**
   - **`splitflap` (Iconico Tabellone a Palette Rotanti tipo Solari Udine):** celle di caratteri divise in metà superiore e metà inferiore con flip meccanico CSS 3D `rotateX`, tamburo alfabetico/numerico progressivo al caricamento o cambio stato (On Time -> Delayed / Boarding), suono clic meccanico opzionale sintetizzato in Web Audio API e rispetto automatico di `prefers-reduced-motion`.
   - **`modern-fids`:** tabellone aeroportuale LED/LCD moderno ad alto contrasto con badge stato codificati a colori (In Orario, Ritardo +min, Imbarco, Atterrato, Cancellato).
   - **`hotel-concierge`:** pensato per reception d'albergo, include intestazione hotel, **tempo stimato di transfer per l'aeroporto** (es. *"Aeroporto FCO · 12 min in navetta"*), orologio locale, arrivi/partenze e voli navetta manuali integrati.
   - **`compact`:** versione compatta per zone laterali multizona.
2. **Cache Server-Side + Aggiornamento Real-Time SSE:**
   - Caching automatico sul server con TTL configurabile (es. 5 minuti) per minimizzare i consumi di quota API dei provider BYO e garantire continuità di visualizzazione se il provider è temporaneamente lento.
   - Merge automatico con la tabella locale `airport_manual_flights` (per mostrare sia i voli di linea sia la **Navetta Hotel ogni 30 minuti** o eventuali avvisi transfer).

---

## 3. Strategia Prezzi Consigliata

- **WhySignage Core Self-Hosted (`AGPLv3`): 100% GRATUITO** (tutti i layout inclusi Solari Split-Flap, connettori BYO, Avinor, Custom Feed, gestione navette e Playlist 1-Clic).
- **WhySignage Cloud:** **incluso gratuitamente** nei piani **Business (14 €/schermo/mese)** e **Agency (da 299 €/mese)** usando chiavi API BYO / feed gratuiti.
- **Add-on opzionale "FIDS Global Managed Feed" (per chi non vuole aprire un account AeroDataBox/AviationStack proprio):** **19 € / mese per struttura** (o **15 € / mese** con fatturazione annuale), restando il **50–85% più conveniente** rispetto alle soluzioni FIDS dedicate per hotel ($35–$150+/schermo/mese).

*(Nota: nessuno SKU Stripe viene aggiunto automaticamente su `whysignage-cloud` in questa release.)*
