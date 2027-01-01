# Modelli pronti di WhySignage

## Prima pubblicazione

1. Apri **Modelli pronti** in modalità facile, oppure **Editor Layout → Modelli pronti** in modalità avanzata.
2. Scegli una scena. L’anteprima parte con dati dimostrativi, tranne Cambi BCE e le cinque schede pubbliche che richiedono il Core. Non occorre compilare campi per creare una copia.
3. Per un televisore orizzontale scegli **Centrale · 16:9**. Per un totem scegli il lato desiderato. **Scena completa** è la composizione panoramica della homepage e può includere rappresentazioni grafiche di telefoni, console e altoparlanti.
4. **Crea modello** salva una nuova playlist e un layout a una zona. La normale procedura di assegnazione e pubblicazione rimane separata. Il pulsante non attiva dispositivi.
5. Per sviluppare una variante, riapri il layout con la scena nella prima zona e premi **Modelli pronti**. Il primo elemento della playlist fornisce la configurazione iniziale. Il salvataggio crea una copia.

La configurazione del modello web viaggia nel frammento dell’URL. Usa un indirizzo della console raggiungibile dai player e solo dati destinati ad apparire in pubblico. Non inserire chiavi, token o dati riservati. Il pacchetto HTML5 opzionale per i player nativi include gli asset e la configurazione degli esempi autonomi. Il QR può essere mostrato offline, il telefono deve poter raggiungere la pagina collegata.

## Collegare le fonti

In **Collega dati** seleziona per nome una sorgente già configurata oppure specifica il codice pubblico del plugin. Per le fonti personalizzate usa un URL HTTPS che restituisce JSON e consente la lettura CORS senza credenziali, anche in un iframe isolato. Nello stesso pannello trovi un esempio per ogni scena. Il modello prova ad aggiornare i dati ogni 15 secondi. Le fonti esterne possono avere cache più lunghe. In caso di errore il player mostra l’indisponibilità e riprova. Campi editoriali come gli slogan e le promozioni conservano i valori del modello finché non vengono personalizzati.

| Scena | Collegamento e confini operativi |
|---|---|
| Negozio | Personalizza prodotto, prezzo, messaggio e orari. Un feed JSON può aggiornare i testi. La ceramica è un’illustrazione della scena. |
| Radio | I campi track, artist e spot pilotano la grafica. Audio, profilo, jingle e ducking sono gestiti dalla console Radio In-Store. Il disegno del mixer non invia comandi. |
| Menu | Il plugin fornisce voci disponibili e prezzi. Il modello usa fino a otto voci. Il QR predefinito apre il menu pubblico. Imposta il link del tavolo per l’ordine specifico. |
| Code | Il plugin alimenta numero, sportello e ultime chiamate. Il QR apre il ritiro del ticket. Il telefono illustrato non è il telefono del cliente. |
| Stazione | Il tabellone usa le prime quattro partenze del plugin Trasporti. Per un binario esplicito il feed può fornire platform. In sua assenza appare il nome della fermata. |
| Voli | Il plugin aeroportuale fornisce sei righe. Le celle hanno limiti di 5, 7, 6 e 3 caratteri per ora, città, volo e gate. La navetta è un dato distinto. |
| Videowall sagomato | Il modello riproduce il mosaico su una tela. Geometria, compensazione delle cornici e sincronizzazione dei dispositivi si impostano in Videowall. |
| Percorsi | Il disegno contiene quattro destinazioni selezionabili. Scegliendo un edificio reale si usa il motore Wayfinder nativo con la sua grafica e la sua mappa. |
| Fuori porta | La sala collegata espone disponibilità ed eventi. Su un display touch abilitato la prenotazione di 30 minuti usa l’API del Core e i suoi controlli. Nell’anteprima della libreria la scrittura è disattivata. |
| QR e contatti | Scegli una campagna modulo. Per mostrare gli invii imposta l’etichetta pubblica in QR Hub. Il portale Wi-Fi ha un URL distinto. |
| Meteo | Crea o riutilizza una località MET Norway dal modello oppure scegli una configurazione Meteo Pro. La soglia iniziale è 28 °C. Al superamento appare la bevanda fredda. |
| Orari e turni | Il plugin fornisce apertura, ora locale, farmacia e navigazione. La durata a piedi si inserisce o si fornisce nel feed. |
| Energia | Eco-Power fornisce stato obiettivo e stime mensili dai registri. La scena non misura i consumi né sostituisce il controllo hardware. |
| Immagini AI | La scena visualizza un’immagine via URL e lo stato ready. Generazione, costi e salvataggio effettivo restano in AI Creative Studio. |
| Emergenza | Il modello autonomo riporta ESERCITAZIONE. Il feed richiede active, headline e instructions. Per interrompere la programmazione usa la funzione Emergenze. |
| Cambi BCE | Inserisci fino a sei codici valuta. Le quotazioni mostrano la data di riferimento e la fonte. L’endpoint del Core memorizza la risposta per un’ora e in caso di errore attende cinque minuti. |

## Riuso commerciale

Il servizio MET Norway consente il riuso commerciale con attribuzione e condizioni di servizio. La grafica è adattata. Per i profili standard MET il Core applica almeno tre ore di cache pubblica. Consultare [FAQ MET Norway](https://docs.api.met.no/doc/FAQ.html), [Locationforecast](https://api.met.no/weatherapi/locationforecast/2.0/documentation) e [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

Il modello dei cambi mantiene i decimali originali e cita la BCE. I valori sono informativi. Consultare la [politica di riuso del SEBC](https://www.ecb.europa.eu/stats/ecb_statistics/governance_and_quality_framework/html/usage_policy.en.html) e i [cambi di riferimento](https://www.ecb.europa.eu/stats/policy_and_exchange_rates/euro_reference_exchange_rates/html/index.en.html).

Queste condizioni non si estendono automaticamente ai dati caricati nei plugin, ad esempio feed ferroviari, aeroportuali o musicali. Verifica le condizioni del singolo fornitore.

## Altre cinque schede pubbliche

Ogni scheda si apre con una selezione predefinita. Puoi cambiare il titolo, il colore e, dove previsto, la località. Il Core interroga solo gli indirizzi previsti dal catalogo e condivide la cache tra schermi. Serve accesso a Internet dal server. Le date di consultazione delle statistiche sono in UTC.

- Alba, mezzogiorno solare e tramonto per 16 città con [MET Norway](https://docs.api.met.no/doc/FAQ.html). Orari convertiti nel fuso locale, CC BY 4.0.
- Prossime festività per Inghilterra e Galles, Scozia o Irlanda del Nord con [GOV.UK](https://www.gov.uk/bank-holidays.json). Nomi originali in inglese. [Open Government Licence 3.0](https://www.nationalarchives.gov.uk/doc/open-government-licence/version/3/).
- Sismi delle ultime 24 ore da magnitudo 4,5, limitati alla rete us del [feed USGS](https://earthquake.usgs.gov/earthquakes/feed/v1.0/geojson.php). Solo informazione, nessun allarme automatico. [Condizioni USGS](https://www.usgs.gov/information-policies-and-instructions/copyrights-and-credits).
- Disoccupazione mensile e popolazione al 1° gennaio, due grafici sui dati [Eurostat](https://ec.europa.eu/eurostat/help/copyright-notice) con periodi disponibili e fonte. I dati possono arrivare con mesi di ritardo.

## Collaudo ripetibile

Core locale basato su 1d7eca2444d2b412b2f69e867b278213f5e6c624 con modifiche di lavoro. Disegni e animazioni provengono dal checkout locale di whysignage-web con base f8d93a2b. La libreria integra una copia degli asset con licenze in web/showroom. La homepage resta indipendente.

Con Node, Go, Playwright Core e Chromium disponibili, eseguire dalla radice di whysignage-core. PLAYWRIGHT_PATH può indicare il file index.mjs di playwright-core e CHROMIUM_PATH l’eseguibile Chromium headless. QA_DIR imposta la cartella degli screenshot.

```sh
(cd web && npm run build && npm test)
BUILT_HTML=server/webui/dist/showroom.html node web/showroom/check.mjs
WHY_OPEN_LIVE=1 WHY_SHOWROOM_BROWSER=1 go test -count=1 ./server/internal/api -run 'TestOpenBoards|TestShowroomEditorBrowser|TestDailyReferenceRates|TestV235WeatherProEndToEnd'
```

La prima prova browser cambia i dati JSON a scena aperta e controlla i riferimenti SVG, le varianti e il recupero meteo. La seconda usa il Core locale con SQLite in memoria e un archivio temporaneo, crea le playlist e i layout e li rilegge. Include una sala di prova, un menu HTML5 e risposte simulate dei fornitori. Non avvia pubblicazioni reali, non usa servizi a pagamento e non verifica i pannelli fisici.

Il test con il Core pubblica ogni modello su un dispositivo fittizio, verifica la firma del palinsesto e controlla che l’URL della scena sia presente.

Su macOS impostare WHY_MAC_PLAYER al percorso assoluto dell’eseguibile dentro il bundle e lanciare `go test -timeout 6m -count=1 -v ./server/internal/api -run ^TestNativeMac$`. Il test apre un profilo temporaneo, associa il player al Core di prova, carica sei fonti online e quindici scene dimostrative e verifica il DOM nella WebView. Richiede rete e sessione grafica.

## Tre schermi e telefoni dei visitatori

Scegli **Schermo → Tre schermi** e premi **Crea tre modelli**. Il Core crea le copie Sinistro (9:16), Centrale (16:9) e Destro (9:16) con la stessa configurazione iniziale. Assegna ogni layout al relativo dispositivo. Puoi ancora creare i singoli pannelli separatamente. I player interrogano separatamente il Core. Le transizioni non sono sincronizzate al fotogramma. Nei modelli Percorsi, Code e Contatti il telefono disegnato a destra è una rappresentazione per il pubblico. Per il servizio sul telefono personale basta il QR dei primi due pannelli.

- **Menu**. Collega il locale e, se necessario, inserisci il codice di un tavolo configurato. Con il link predefinito il modello usa il QR ufficiale del plugin, inclusa la protezione degli ordini. Un URL personalizzato sostituisce questa funzione. La foto può provenire dal piatto o dal campo Foto del piatto del giorno. Modifica lingue, prezzi, allergeni e ordinazioni nel plugin.
- **Code**. Scegli la sede. Il QR ufficiale segue la modalità di accesso del plugin. Il cliente ritira un ticket, vede posizione e attesa, può attivare il suono e riceve la chiamata nella pagina aperta. Suono e vibrazione dipendono dal dispositivo e dalle autorizzazioni.
- **Contatti e Wi-Fi**. Imposta i campi, la privacy e il messaggio finale in QR Hub. La rete ospiti si sceglie separatamente. Il portale è predefinito. Il QR diretto contiene le credenziali della rete e richiede un lettore compatibile.
- **Percorsi**. In Personalizza contenuti scegli Percorso sul telefono per destinazione. Seleziona un edificio e il punto di partenza, quindi genera il collegamento per ciascuna destinazione o inserisci un URL personalizzato. Il QR segue la scelta sul totem. La pagina mobile calcola il percorso sulla mappa configurata. Il visitatore avanza manualmente, può tornare indietro e cambiare piano. Le frecce sono relative al tratto precedente. Non viene rilevata la posizione del telefono. Per mostrare la vera planimetria sul chiosco resta disponibile il collegamento nativo all’edificio.
- **Percorsi coordinati**. In modalità Tre schermi scegli la planimetria, il nodo di partenza e se limitare il calcolo ai percorsi accessibili. Il totem di sinistra comanda la mappa centrale e la guida a destra. Il QR apre sul telefono la singola destinazione, che resta consultabile anche quando il totem cambia. Gli schermi devono raggiungere lo stesso Core e il telefono deve raggiungere il suo indirizzo pubblico. Il cliente non deve configurare un servizio esterno. Le vecchie sorgenti JSON restano opzionali nei modelli singoli.
- **Gruppi**. Il Core crea un gruppo distinto per ogni terna Percorsi. Solo la playlist del totem contiene la facoltà di inviare la scelta. Non condividere l’URL della playlist. Il gruppo conserva la scelta in memoria per due minuti e torna alla prima destinazione alla scadenza o al riavvio del Core. Usa la stessa istanza Core per i tre schermi. Ogni nuova terna è indipendente. Il modello di esempio usa quattro destinazioni illustrative. Un edificio reale usa i punti di interesse e i percorsi definiti in Wayfinder.

Verifiche aggiuntive dopo la build, con PLAYWRIGHT_PATH e CHROMIUM_PATH come sopra. Il primo test richiede Python 3 con OpenCV (cv2) per leggere i QR dai pixel. Il secondo avvia tre processi macOS distinti e usa un menu simulato e un gruppo del Core. TestGroupBuilding crea un gruppo dall’editor. Impostando anche WHY_MAC_PLAYER lo pubblica su tre player di prova. Per ripetere il collaudo con la [pianta di Palladio](https://commons.wikimedia.org/wiki/File:PalladioRotondaPlan.jpg) imposta WHY_GROUP_PLAN al percorso del JPEG originale 356 × 374. Nodi, distanze e accessibilità sono dati di test, non indicazioni per i visitatori della villa.

```sh
WHY_GROUP_BROWSER=1 go test -count=1 -v ./server/internal/api -run '^TestGroupBuilding$'
WHY_MOBILE_QA=1 go test -count=1 -v ./server/internal/api -run '^TestMobileSceneQR$'
WHY_MAC_PLAYER="/percorso/WhySignage Player.app/Contents/MacOS/WhySignage Player" go test -count=1 -v ./server/internal/api -run '^TestThreeMacPlayers$'
```
