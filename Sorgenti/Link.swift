import Foundation

/// Un pulsante salvato.
struct Pulsante: Codable, Equatable {
    var name: String
    var link: String
    var bundleID: String?
}

/// Dove porta un link scritto dall'utente.
enum Destinazione: Equatable {
    case file(String)   // percorso assoluto di app, file o cartella
    case web(URL)       // indirizzo con schema (http, https, vnc, …)
    case niente
}

enum Link {
    static var cartelleApp: [String] = [
        "/Applications", NSHomeDirectory() + "/Applications",
        "/System/Applications", "/System/Applications/Utilities",
        "/Applications/Utilities",
    ]

    static func risolvi(_ testo: String) -> Destinazione {
        var t = testo.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.count > 1, let f = t.first, f == t.last, f == "\"" || f == "'" {
            t = String(t.dropFirst().dropLast())
        }
        if t.isEmpty { return .niente }

        if t.lowercased().hasPrefix("file://") {
            let u = URL(string: t) ?? URL(string: t.replacingOccurrences(of: " ", with: "%20"))
            guard let p = u?.path, !p.isEmpty else { return .niente }
            return .file(pulito(p))
        }
        if t.hasPrefix("/") || t.hasPrefix("~") {
            let intero = pulito((t as NSString).expandingTildeInPath)
            if FileManager.default.fileExists(atPath: intero) { return .file(intero) }
            // percorso copiato dal Terminale: "Mac\ Logger.app"
            return .file(intero.replacingOccurrences(of: "\\ ", with: " "))
        }
        if t.contains("://") { return web(t) }

        // solo il nome di un'app
        let nome = t.lowercased().hasSuffix(".app") ? t : t + ".app"
        for c in cartelleApp {
            let p = c + "/" + nome
            if FileManager.default.fileExists(atPath: p) { return .file(p) }
        }
        // nome come lo mostra il Finder, per esempio "Calcolatrice" per Calculator.app
        let cercato = String(nome.dropLast(4)).lowercased()
        for c in cartelleApp {
            for f in (try? FileManager.default.contentsOfDirectory(atPath: c)) ?? [] where f.lowercased().hasSuffix(".app") {
                let mostrato = FileManager.default.displayName(atPath: c + "/" + f).lowercased()
                if mostrato == cercato || mostrato == cercato + ".app" { return .file(c + "/" + f) }
            }
        }
        if t.lowercased().hasSuffix(".app") || t.contains(" ") { return .niente }

        // indirizzo senza schema: in rete locale http, fuori https
        let host = String(t.split(whereSeparator: { $0 == "/" || $0 == ":" || $0 == "?" }).first ?? "")
        let locale = host == "localhost" || host.hasSuffix(".local")
            || (host.split(separator: ".").count == 4 && host.allSatisfy { $0.isNumber || $0 == "." })
        if locale { return web("http://" + t) }
        if host.contains(".") { return web("https://" + t) }
        return .niente
    }

    static func nome(_ testo: String) -> String {
        switch risolvi(testo) {
        case .file(let p):
            let u = (p as NSString).lastPathComponent
            return u.lowercased().hasSuffix(".app") ? String(u.dropLast(4)) : u
        case .web(let u):
            let h = u.host ?? u.absoluteString
            return h.hasPrefix("www.") ? String(h.dropFirst(4)) : h
        case .niente: return testo
        }
    }

    private static func web(_ s: String) -> Destinazione {
        guard let u = URL(string: s) ?? URL(string: s.replacingOccurrences(of: " ", with: "%20")),
              u.scheme != nil, !(u.host ?? "").isEmpty else { return .niente }
        return .web(u)
    }

    private static func pulito(_ p: String) -> String {
        p.count > 1 && p.hasSuffix("/") ? String(p.dropLast()) : p
    }
}

/// I dodici pulsanti e il file dove vengono salvati.
final class Archivio {
    static let massimo = 12
    private(set) var slot: [Pulsante?] = Array(repeating: nil, count: massimo)
    let file: URL
    var errore: String?

    init(file: URL) {
        self.file = file
        guard let d = try? Data(contentsOf: file) else { return }
        if let s = try? JSONDecoder().decode([Pulsante?].self, from: d) {
            for (i, p) in s.prefix(Self.massimo).enumerated() { slot[i] = p }
        } else {
            // file rovinato: lo tengo da parte invece di sovrascriverlo
            let copia = file.deletingPathExtension().appendingPathExtension("rovinato.json")
            try? FileManager.default.removeItem(at: copia)
            try? FileManager.default.moveItem(at: file, to: copia)
        }
    }

    /// Mette il pulsante in `a`; se veniva da `da`, i due pulsanti si scambiano.
    func metti(_ p: Pulsante, da: Int, a: Int) {
        guard slot.indices.contains(da), slot.indices.contains(a) else { return }
        slot[da] = p
        if da != a { slot.swapAt(da, a) }
        salva()
    }

    func togli(_ i: Int) {
        guard slot.indices.contains(i) else { return }
        slot[i] = nil
        salva()
    }

    private func salva() {
        do {
            try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            let e = JSONEncoder()
            e.outputFormatting = [.prettyPrinted, .sortedKeys]
            try e.encode(slot).write(to: file, options: .atomic)
            errore = nil
        } catch { errore = error.localizedDescription }
    }
}
