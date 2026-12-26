# Avvio Stazione IU6CWS

Pannello 3D per Mac con 12 pulsanti (M1–M12) che avviano le app della stazione.

## Compilare
Doppio clic su `Compila.command`, oppure dal Terminale: `bash Compila.command`.
L'app finita è in `build/`; puoi trascinarla in Applicazioni.

Per le radio serve WSJT-X in Applicazioni: `Compila.command` copia da lì `rigctld` (Hamlib). Poi WSJT-X si può anche togliere.

Per il pacchetto da pubblicare: `bash Compila.command release`. Contiene anche `rigctld` di Hamlib 4.7.2, quindi chi installa l'app non deve aggiungere altro (macOS 14.4 o successivo per le radio).
Hamlib ha una licenza sua (GPL/LGPL): nella release va sempre allegato anche `Hamlib-4.7.2-libusb-1.0.27-sources.tar.gz`. Lo script si ferma se il WSJT-X installato non corrisponde a quei sorgenti.

## I due pannelli
- **App** (⌘1): i 12 pulsanti.
- **Radio** (⌘2, o pulsante "Radio"): fino a 5 radio, con un server `rigctld` per ognuna, con frequenza, modo, S-meter e programmi collegati.
  Il display del pannello App mostra le frequenze delle radio attive, due alla volta.
- Lingua e nominativo si scelgono una volta sola, nel Setup.
- Il pulsante rosso nasconde la finestra e i server restano attivi: clic sull'icona nel Dock per riaprirla. **Esci** (⌘Q) ferma tutto.
- Sostituisce l'app Rigctl Server e usa le sue impostazioni (`~/Library/Application Support/Rigctl Server IU6CWS`). Le due app non vanno usate insieme.
- Per usare le radio da un PC Windows: **PC in rete** sul Mac e il pulsante **Radio** di Avvio Stazione sul PC (programma in `Windows/build`, si crea con `bash Windows/Compila.sh`). Sostituisce Rigctl Client.

## Aggiornamenti
- L'app controlla le release su GitHub all'avvio e ogni 6 ore; a mano: menu Avvio Stazione > Cerca aggiornamenti.
- Se c'è una versione nuova avvisa, la scarica e la installa quando esci, oppure subito con "Installa e riavvia" (mai in trasmissione).
- Prima di installare controlla impronta SHA-256, firma, nome e versione. L'app sostituita resta in
  `~/Library/Application Support/Avvio Stazione IU6CWS/Versione precedente`; il risultato è in `aggiornamento.log` nella stessa cartella.
- Si spegne in Setup: "Scarica e installa da sola le nuove versioni". In quel caso avvisa soltanto.
- Per pubblicare un aggiornamento: tag `v` + versione di `Info.plist`, e il file `AvvioStazione-<versione>-macOS-arm64.zip` creato da `Compila.command release`.

## Usare
- **Aggiungere**: clic su un pulsante vuoto, poi scrivi il link o premi "Scegli app…". Puoi anche trascinare le app dal Finder sul pannello.
- **Link validi**: percorso (`/Applications/MacLoggerDX.app`), nome dell'app (`MacLoggerDX`), file, indirizzo web (`www.qrz.com/db/IU6CWS`, `192.168.1.79:8123`).
- **Avviare**: clic sul pulsante, tasti 1–9 e 0 per M1–M10 e i due tasti dopo lo 0 per M11 e M12, oppure gira la manopola e premila.
- **Modificare, spostare, togliere**: clic destro sul pulsante, oppure "Modifica pulsanti".
- **Avvia tutto**: apre tutte le app non ancora aperte e i link salvati.
- **Setup**: pulsante "Setup" o ⌘, per lingua (italiano, inglese, romeno), nominativo, nome, QTH, locatore, altitudine, radio e antenne.
- **Avvio automatico**: in Setup, "Apri all'accensione del computer". Sul Mac l'app compare in Impostazioni di Sistema > Generali > Elementi login.
- **LED**: verde = app aperta, rosso = app non trovata.

I pulsanti sono salvati in `~/Library/Application Support/Avvio Stazione IU6CWS/pulsanti.json`, i dati del Setup in `profilo.json` nella stessa cartella.

## Sorgenti delle radio
`Radio/motore-go` contiene il motore, il pannello (`web/index.html`) e il client per Windows (`cliente`). Dopo una modifica: `bash Compila.command motore` (serve Go).

## Prova del codice dei link
`swiftc Sorgenti/Link.swift Sorgenti/Profilo.swift Test/main.swift -o /tmp/prova && /tmp/prova`

## Windows
La cartella `Windows` contiene la versione per Windows 10 e 11 (64 bit), con la stessa pagina del Mac.
Per ricrearla serve [Go](https://go.dev/dl/): `bash Windows/Compila.sh`. L'exe finisce in `Windows/build/`.
