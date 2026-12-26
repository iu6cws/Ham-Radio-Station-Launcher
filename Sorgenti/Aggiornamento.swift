import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// Cerca una nuova versione tra le release su GitHub, la scarica, la controlla e la installa
/// al posto di questa quando l'app è chiusa. La versione sostituita resta in "Versione precedente".
final class Aggiornamento {
    enum Fase: Equatable {
        case nessuno
        case disponibile(String)          // trovata, da scaricare
        case scarico(String)
        case pronto(String)               // scaricata e controllata: si installa alla chiusura
        case errore(String)               // codice: rete, file, posto
    }

    struct Impostazioni {
        var indirizzo = URL(string: "https://api.github.com/repos/iu6cws/Ham-Radio-Station-Launcher/releases/latest")!
        var app: URL                      // il pacchetto .app in uso
        var identificativo: String
        var versione: String
        var cartella: URL                 // dove scaricare e tenere la versione precedente
        var ditto = "/usr/bin/ditto"
        var codesign = "/usr/bin/codesign"
        var shasum = "/usr/bin/shasum"
        var open = "/usr/bin/open"
    }

    private struct Release: Decodable {
        struct File: Decodable {
            let name: String
            let browser_download_url: URL
            let digest: String?
        }
        let tag_name: String
        let html_url: URL
        let assets: [File]
    }

    private let imp: Impostazioni
    private var release: Release?
    private var nuova: URL?               // app scaricata e controllata
    private var occupato = false
    private(set) var pagina: URL?         // novità, da aprire nel browser
    /// Scarica da sola appena trova una versione nuova.
    var automatico = true
    /// Chiamata nella coda principale a ogni cambio.
    var suCambio: ((Fase) -> Void)?
    private(set) var fase = Fase.nessuno {
        didSet { if fase != oldValue { suCambio?(fase) } }
    }

    init(_ i: Impostazioni) { imp = i }

    static func numeri(_ v: String) -> [Int]? {
        let t = v.hasPrefix("v") ? String(v.dropFirst()) : v
        let p = t.split(separator: ".", omittingEmptySubsequences: false).map { Int($0) ?? -1 }
        return p.isEmpty || p.contains(where: { $0 < 0 }) ? nil : p
    }

    /// Vero se a è più recente di b. Le versioni non numeriche non contano mai come nuove.
    static func piuNuova(_ a: String, di b: String) -> Bool {
        guard var x = numeri(a), var y = numeri(b) else { return false }
        while x.count < y.count { x.append(0) }
        while y.count < x.count { y.append(0) }
        return y.lexicographicallyPrecedes(x)
    }

    // MARK: ricerca

    /// `fine` dice se la ricerca è riuscita (serve al comando "Cerca aggiornamenti").
    func cerca(fine: ((Bool) -> Void)? = nil) {
        if occupato || nuova != nil { fine?(true); return }
        occupato = true
        var r = URLRequest(url: imp.indirizzo, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 20)
        r.setValue("application/vnd.github+json", forHTTPHeaderField: "Accept")
        r.setValue("AvvioStazione/" + imp.versione, forHTTPHeaderField: "User-Agent")
        URLSession.shared.dataTask(with: r) { [weak self] dati, risposta, _ in
            let ok = (risposta as? HTTPURLResponse)?.statusCode == 200
            let rel = ok ? dati.flatMap { try? JSONDecoder().decode(Release.self, from: $0) } : nil
            DispatchQueue.main.async {
                guard let s = self else { return }
                s.occupato = false
                guard let rel = rel else { fine?(false); return }
                s.valuta(rel)
                fine?(true)
            }
        }.resume()
    }

    private func pacchetto(_ r: Release) -> Release.File? {
        r.assets.first { $0.name.hasPrefix("AvvioStazione-") && $0.name.hasSuffix("-macOS-arm64.zip") }
    }

    private func nome(_ r: Release) -> String {
        r.tag_name.hasPrefix("v") ? String(r.tag_name.dropFirst()) : r.tag_name
    }

    private func valuta(_ r: Release) {
        guard Self.piuNuova(r.tag_name, di: imp.versione), pacchetto(r) != nil else { fase = .nessuno; return }
        release = r
        pagina = r.html_url
        if automatico { scarica() } else { fase = .disponibile(nome(r)) }
    }

    // MARK: scarico e controlli

    func scarica() {
        guard !occupato, nuova == nil, let r = release, let f = pacchetto(r) else { return }
        // GitHub pubblica l'impronta di ogni file: senza, non si installa niente.
        guard let d = f.digest, d.hasPrefix("sha256:"), d.count == 71 else { fase = .errore("file"); return }
        // Aperta da una posizione temporanea o di sola lettura, l'app non si può sostituire.
        let genitore = imp.app.deletingLastPathComponent().path
        guard imp.app.pathExtension == "app", !imp.app.path.contains("/AppTranslocation/"),
              FileManager.default.isWritableFile(atPath: genitore) else { fase = .errore("posto"); return }
        occupato = true
        let v = nome(r)
        fase = .scarico(v)
        var q = URLRequest(url: f.browser_download_url, timeoutInterval: 60)
        q.setValue("AvvioStazione/" + imp.versione, forHTTPHeaderField: "User-Agent")
        URLSession.shared.downloadTask(with: q) { [weak self] file, risposta, _ in
            guard let s = self else { return }
            var esito = Fase.errore("rete")
            var pronta: URL?
            if let file = file, (risposta as? HTTPURLResponse)?.statusCode == 200 {
                pronta = s.controlla(file, impronta: String(d.dropFirst(7)), versione: v)
                esito = pronta == nil ? .errore("file") : .pronto(v)
            }
            let risultato = pronta, nuovaFase = esito
            DispatchQueue.main.async {
                s.nuova = risultato
                s.occupato = false
                s.fase = nuovaFase
            }
        }.resume()
    }

    /// Impronta, contenuto, identità, versione e firma: tutto deve tornare.
    private func controlla(_ zip: URL, impronta: String, versione: String) -> URL? {
        let fm = FileManager.default
        let c = imp.cartella.appendingPathComponent("Aggiornamento")
        try? fm.removeItem(at: c)   // solo la cartella di lavoro di questa app
        do { try fm.createDirectory(at: c, withIntermediateDirectories: true) } catch { return nil }
        let copia = c.appendingPathComponent("nuova.zip")
        do { try fm.moveItem(at: zip, to: copia) } catch { return nil }
        defer { try? fm.removeItem(at: copia) }
        let (e1, testo) = Self.esegui(imp.shasum, ["-a", "256", copia.path])
        guard e1 == 0, testo.lowercased().hasPrefix(impronta.lowercased() + " ") else { return nil }
        guard Self.esegui(imp.ditto, ["-x", "-k", copia.path, c.path]).0 == 0 else { return nil }
        let trovate = ((try? fm.contentsOfDirectory(at: c, includingPropertiesForKeys: nil)) ?? []).filter { $0.pathExtension == "app" }
        guard trovate.count == 1, let app = trovate.first,
              let d = try? Data(contentsOf: app.appendingPathComponent("Contents/Info.plist")),
              let p = (try? PropertyListSerialization.propertyList(from: d, options: [], format: nil)) as? [String: Any],
              p["CFBundleIdentifier"] as? String == imp.identificativo,
              p["CFBundleShortVersionString"] as? String == versione,
              Self.esegui(imp.codesign, ["--verify", "--deep", "--strict", app.path]).0 == 0 else { return nil }
        return app
    }

    static func esegui(_ programma: String, _ argomenti: [String]) -> (Int32, String) {
        let p = Process(), u = Pipe()
        p.executableURL = URL(fileURLWithPath: programma)
        p.arguments = argomenti
        p.standardOutput = u
        p.standardError = FileHandle.nullDevice
        do { try p.run() } catch { return (-1, "") }
        let d = u.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        return (p.terminationStatus, String(decoding: d, as: UTF8.self))
    }

    // MARK: installazione

    var daInstallare: Bool { nuova != nil }

    /// Da chiamare mentre l'app si chiude. Uno script separato copia la nuova app accanto a questa,
    /// aspetta la fine del processo e scambia le due. Lo script sposta soltanto, non cancella mai.
    @discardableResult
    func installa(riapri: Bool) -> Bool {
        guard let nuova = nuova else { return false }
        let fm = FileManager.default
        let sostituite = imp.cartella.appendingPathComponent("Versione precedente")
        // Si tiene solo l'ultima versione sostituita.
        try? fm.removeItem(at: sostituite)
        do { try fm.createDirectory(at: sostituite, withIntermediateDirectories: true) } catch { return false }
        let script = imp.cartella.appendingPathComponent("aggiorna.sh")
        let registro = imp.cartella.appendingPathComponent("aggiornamento.log")
        let testo = """
        #!/bin/bash
        # Creato da Avvio Stazione: installa la nuova versione. Sposta soltanto, non cancella niente.
        PID="$1"; NUOVA="$2"; APP="$3"; PREC="$4"; RIAPRI="$5"; DITTO="$6"; CODESIGN="$7"; OPEN="$8"
        case "$NUOVA" in /*.app) ;; *) exit 2;; esac
        case "$APP" in /*.app) ;; *) exit 2;; esac
        [ -d "$PREC" ] || exit 2
        DIR="$(dirname "$APP")"; NOME="$(basename "$APP" .app)"
        PRONTA="$DIR/.$NOME.nuova-$PID.app"
        SCARTO="$(dirname "$NUOVA")/scarto.app"
        fine() { [ "$RIAPRI" = "1" ] && "$OPEN" "$APP"; exit "$1"; }
        date
        BENE=1
        if ! "$DITTO" "$NUOVA" "$PRONTA" || ! "$CODESIGN" --verify --deep --strict "$PRONTA"; then
          echo "copia non riuscita: resta la versione attuale"; BENE=0
          [ -e "$PRONTA" ] && mv "$PRONTA" "$SCARTO"
        fi
        for i in $(seq 1 150); do kill -0 "$PID" 2>/dev/null || break; sleep 0.2; done
        if kill -0 "$PID" 2>/dev/null; then
          echo "l'app non si e' chiusa"; [ -e "$PRONTA" ] && mv "$PRONTA" "$SCARTO"; exit 1
        fi
        [ "$BENE" = "1" ] || fine 1
        if ! mv "$APP" "$PREC/$NOME.app"; then
          echo "non posso sostituire l'app"; mv "$PRONTA" "$SCARTO"; fine 1
        fi
        if mv "$PRONTA" "$APP"; then echo "installata"; fine 0; fi
        echo "scambio non riuscito: rimetto la versione di prima"
        mv "$PREC/$NOME.app" "$APP"; fine 1
        """
        do { try testo.write(to: script, atomically: true, encoding: .utf8) } catch { return false }
        _ = fm.createFile(atPath: registro.path, contents: nil)
        guard let r = try? FileHandle(forWritingTo: registro) else { return false }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/bash")
        p.arguments = [script.path, String(ProcessInfo.processInfo.processIdentifier), nuova.path, imp.app.path,
                       sostituite.path, riapri ? "1" : "0", imp.ditto, imp.codesign, imp.open]
        p.standardInput = FileHandle.nullDevice
        p.standardOutput = r
        p.standardError = r
        do { try p.run() } catch { return false }
        self.nuova = nil
        return true
    }
}
