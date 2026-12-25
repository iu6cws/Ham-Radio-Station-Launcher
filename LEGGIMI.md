# Avvio Stazione IU6CWS

Pannello 3D per Mac con 12 pulsanti (M1–M12) che avviano le app della stazione.

## Compilare
Doppio clic su `Compila.command`, oppure dal Terminale: `bash Compila.command`.
L'app finita è in `build/`; puoi trascinarla in Applicazioni.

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

## Prova del codice dei link
`swiftc Sorgenti/Link.swift Sorgenti/Profilo.swift Test/main.swift -o /tmp/prova && /tmp/prova`

## Windows
La cartella `Windows` contiene la versione per Windows 10 e 11 (64 bit), con la stessa pagina del Mac.
Per ricrearla serve [Go](https://go.dev/dl/): `bash Windows/Compila.sh`. L'exe finisce in `Windows/build/`.
