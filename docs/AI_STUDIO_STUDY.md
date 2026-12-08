# Studio Preventivo — WhySignage AI Creative Studio (BYO Abbonamenti, OAuth2, API & GPU Locale)

**Data:** 7 Dicembre 2026  
**Ambito:** `whysignage-core` (`v2.37`) + `whysignage-sdk` (`com.whysignage.ai-studio`)  
**Obiettivo:** Permettere alle aziende di collegare **direttamente i propri abbonamenti/account AI già attivi** (tramite OAuth 2.0 ufficiale, Service Account o API Key) o la propria GPU locale, senza rivendere pacchetti di crediti a sovrapprezzo, per generare immagini e grafiche pronte per i monitor (`16:9`, `9:16`, `1:1`, `4:3`, `3:4`, `21:9`, `32:9`), anche partendo da foto/immagini aziendali (*Image-to-Image*), salvarle nella Libreria Media e inserirle nei Palinsesti con un clic.

---

## 1. Benchmark Competitivo Mondiale (2025/2026)

| Piattaforma | Prezzo Base Annuale | Funzionalità AI Immagini Nativa | Modello Economico AI |
| :--- | :--- | :--- | :--- |
| **NoviSign** | $14/schermo/m (*Business*), **$17/schermo/m** (*Business Plus*) | *NoviSign Studio AI* + *AI Digital Signage Image Creator* (richiede tier Business Plus+) | Incluso dal piano $17/m, vincolato al provider unico del CMS |
| **ScreenCloud** | **$20/schermo/m** (*Core*), $30 (*Pro*) | Nessun generatore Text-to-Image / Img2Img nativo (rimanda a Canva esterno) | Esterno / abbonamenti separati |
| **OptiSigns** | **$10–$15/schermo/m** (+ $45 Enterprise) | Template statici; add-on AI orientati ad *Audience Intelligence* (~$5/schermo/m) | Add-on modulare a consumo |
| **Yodeck** | $8–$11/schermo/m (Free 1 schermo) | Assistenza testo/layout nei template, nessuna generazione immagini AI completa | Dipende da integrazioni esterne (Canva) |
| **WhySignage v2.37** | **Free Self-Hosted (`AGPLv3`)** / **Starter 9 € · Business 14 € Cloud** | **AI Creative Studio Multi-Provider (`Text-to-Image` + `Image-to-Image` + ritaglio esatto su tela)** | **BYO Account/API/OAuth2 + GPU Locale — 0 € ricarico crediti** |

---

## 2. Analisi Termini di Servizio (ToS) & Autenticazione per Ogni Fornitore (2025/2026)

Per tutelare pienamente l'utente/azienda ed evitare blocchi account o violazioni contrattuali, il connettore ammette **esclusivamente modalità ufficialmente autorizzate** dai Termini di Servizio di ciascun fornitore:

| Provider | Cosa consente il ToS / Abbonamento | Flussi Autenticazione Supportati in WhySignage | Text2Img & Img2Img | Note Legali & Governance |
| :--- | :--- | :--- | :---: | :--- |
| **Google Cloud Vertex AI** (`google_vertex`) | Crediti / fatturazione **Google Cloud / Workspace Enterprise** | **OAuth 2.0 PKCE** oppure **Service Account JSON (`RS256` JWT)** | **Sì + Sì** (Imagen & Gemini Multimodal) | **Zero training sui dati**, data residency EU (`europe-west4`/`europe-west1`) |
| **Google AI Studio** (`google_gemini`) | **API Key (`AIza...`)** su tier gratuito o pay-as-you-go AI Studio | **API Key ufficiale** (`generativelanguage.googleapis.com`) | **Sì + Sì** (`responseModalities: ["TEXT","IMAGE"]`) | *Nota ToS:* Google separa l'abbonamento consumer *Gemini Advanced / AI Pro* dalle API per app terze: per app esterne è richiesta API Key AI Studio o Vertex OAuth |
| **OpenAI** (`openai`) | Piani **OpenAI Platform API** (`gpt-image-1` / `gpt-image-1.5`) e flusso partner **"Sign in with ChatGPT"** | **API Key (`sk-...`)** + **OAuth 2.0 PKCE ufficiale** (`auth.openai.com` / Endpoint Partner OAuth configurabile) | **Sì + Sì** (`/v1/images/generations` & `/v1/images/edits`) | *Nota ToS:* Vietato lo scraping o l'uso di cookie di sessione non ufficiali ChatGPT Plus; supportato solo OAuth ufficiale / API Platform |
| **Microsoft Azure OpenAI** (`azure_openai`) | Contratto Enterprise **Microsoft Azure** già pagato dall'azienda | **API Key Azure** oppure **Entra ID OAuth 2.0 Client Credentials** | **Sì + Sì** | Conformità GDPR/ISO aziendale e budget Azure condiviso |
| **Black Forest Labs FLUX** (`bfl_flux`) | Pay-as-you-go diretto (~$0,008–$0,04/img su `flux-pro-1.1` / `flux-kontext-pro`) | **API Key ufficiale (`x-key`)** | **Sì + Sì** (`input_image` base64) | Altissima qualità fotorealistica per retail & food |
| **Ideogram v3** (`ideogram`) | Piano API diretto (~$0,03–$0,09/img) | **API Key ufficiale (`Api-Key`)** | **Sì + Sì** (`generate-v3` / `remix-v3`) | **Leader mondiale per testo leggibile nei poster promozionali** (prezzi, orari, saldi) |
| **Recraft v3** (`recraft`) | Piano API diretto (~$0,04 raster / $0,08 SVG) | **API Key ufficiale (Bearer)** | **Sì + Sì** (`generations` + `imageToImage`, supporto SVG nativo) | Coerenza stile brand + output vettoriale nitido su schermi 4K/8K |
| **Stability AI** (`stability`) | Crediti API Stability (~$0,025 Flash / $0,03 Core / $0,08 Ultra) | **API Key ufficiale** (`v2beta/stable-image`) | **Sì + Sì** (`control/sketch`, `image-to-image`) | Ideale per re-styling rapido di foto prodotto esistenti |
| **OpenRouter** (`openrouter`) | Portafoglio unificato multi-modello aziendale | **API Key (`Bearer`)** | **Sì + Sì** (`chat/completions` `modalities: ["image","text"]`) | Accesso unificato a Gemini Image, FLUX, GPT Image con una sola fattura |
| **Self-Hosted Local AI** (`local_openai`) | **100% gratuito su hardware proprio** (ComfyUI, Automatic1111/Forge, LiteLLM, LocalAI) | Nessuna / **Bearer Token** su endpoint OpenAI-compatible (`/v1/images/generations` & `edits`) | **Sì + Sì** | Protetto da **`netguard` SSRF**; zero dati inviati al cloud |

---

## 3. Architettura & Sicurezza Enterprise

1. **Separazione Netta Admin vs Editor (RBAC):**
   - Solo `Admin` / `Super Admin` (`ai.manage`) può aggiungere, modificare, testare o collegare via **OAuth 2.0 PKCE / Service Account** i provider AI aziendali e impostare **tetto giornaliero (`daily_limit`) e mensile (`monthly_limit`)** per proteggere la spesa.
   - Gli `Editor` (`ai.use`) possono generare immagini usando esclusivamente i profili approvati dall'amministratore, **senza mai visualizzare API key o token OAuth** (cifrati a riposo con `workers.EncryptVaultSecret` ChaCha20-Poly1305 derivato da `jwtSecret`).
2. **Adattamento Automatico Formati Digital Signage (`v237_ai_image.go`):**
   - Ratio supportati con pixel esatti e anteprima proporzionale + **Safe Zone 5% TV**:
     - `16:9` (`1920×1080` — Orizzontale Full HD)
     - `9:16` (`1080×1920` — Totem Verticale)
     - `1:1` (`1080×1080` — Schermi Quadrati / Kiosk)
     - `4:3` (`1440×1080` — Menu Board / Display Compatti)
     - `3:4` (`1080×1440` — Poster Verticali)
     - `21:9` (`2560×1080` — Ultrawide Shelf / Header)
     - `32:9` (`3840×1080` — Bar LED / Videowall Ribbon)
   - Un motore **Pure-Go (`image`, `image/png`, `image/jpeg`)** effettua center-crop e ridimensionamento bilineare alle dimensioni esatte richieste dal monitor anche quando un provider API (es. OpenAI `1536×1024`) genera un rapporto vicino anziché 16:9 pixel-perfect.
3. **Flusso Studio -> Media Library -> Palinsesto in 1 Clic:**
   - Ogni immagine generata viene salvata nel **CAS (`s.cas`)** e automaticamente indicizzata tra i `media_assets` (con tag `ai-generated`, `aspect:<ratio>`, `style:<preset>`) + audit log `MEDIA_UPLOADED`.
   - Dalla gallery interna di AI Studio, l'utente può inserire l'immagine in un **palinsesto esistente** o crearne uno nuovo in un clic (`POST /api/v1/ai/generations/{id}/add-to-playlist`).

---

## 4. Strategia Prezzi Consigliata

- **100% GRATUITO** in **WhySignage Core (`AGPLv3`)** e **incluso senza costi aggiuntivi o mark-up** in **tutti i piani WhySignage Cloud** (Starter, Business e Agency): l'utente paga solo ciò che eventualmente consuma presso il proprio fornitore AI (o 0 € con Vertex/Gemini free tier o GPU locale).
- Nessuno SKU Stripe o sistema di crediti proprietari viene aggiunto in questa release.
