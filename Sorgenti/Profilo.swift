import Foundation

/// Dati di chi usa l'app, inseriti nella finestra Setup.
struct Profilo: Codable, Equatable {
    static let lingue = ["it", "en", "ro"]

    var lingua = Profilo.linguaDelMac()
    var nominativo = "IU6CWS"
    var nome = "Damian"
    var qth = "Cupello"
    var locatore = "JN72ib"
    var altitudine = "330"
    var radio = ""
    var antenne = ""

    init() {}

    /// I campi che mancano nel file restano ai valori iniziali.
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        func leggi(_ k: CodingKeys, _ v: String) -> String { (try? c.decode(String.self, forKey: k)) ?? v }
        lingua = leggi(.lingua, lingua)
        nominativo = leggi(.nominativo, nominativo)
        nome = leggi(.nome, nome)
        qth = leggi(.qth, qth)
        locatore = leggi(.locatore, locatore)
        altitudine = leggi(.altitudine, altitudine)
        radio = leggi(.radio, radio)
        antenne = leggi(.antenne, antenne)
        self = pulito()
    }

    init(pagina o: [String: Any]) {
        func t(_ k: String) -> String { o[k] as? String ?? "" }
        lingua = t("lingua"); nominativo = t("nominativo"); nome = t("nome"); qth = t("qth")
        locatore = t("locatore"); altitudine = t("altitudine"); radio = t("radio"); antenne = t("antenne")
        self = pulito()
    }

    /// Rimette in ordine maiuscole e lunghezze; scarta quello che non è valido.
    func pulito() -> Profilo {
        var p = self
        func taglia(_ s: String, _ n: Int) -> String {
            String(s.trimmingCharacters(in: .whitespacesAndNewlines).prefix(n))
        }
        if !Self.lingue.contains(p.lingua) { p.lingua = "en" }
        p.nominativo = String(p.nominativo.uppercased().filter { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "/") }.prefix(12))
        if p.nominativo.isEmpty { p.nominativo = "IU6CWS" }
        p.nome = taglia(p.nome, 30)
        p.qth = taglia(p.qth, 40)
        let l = p.locatore.trimmingCharacters(in: .whitespaces)
        let giusto = l.range(of: "^[A-Ra-r]{2}[0-9]{2}([A-Xa-x]{2}([0-9]{2})?)?$", options: .regularExpression) != nil
        p.locatore = giusto ? l.prefix(2).uppercased() + l.dropFirst(2).lowercased() : ""
        if let m = Int(p.altitudine.trimmingCharacters(in: .whitespaces)), (-500...9000).contains(m) {
            p.altitudine = String(m)
        } else { p.altitudine = "" }
        p.radio = taglia(p.radio, 40)
        p.antenne = taglia(p.antenne, 40)
        return p
    }

    var perPagina: [String: Any] {
        ["lingua": lingua, "nominativo": nominativo, "nome": nome, "qth": qth, "locatore": locatore,
         "altitudine": altitudine, "radio": radio, "antenne": antenne]
    }

    static func linguaDelMac() -> String {
        let l = String((Locale.preferredLanguages.first ?? "en").prefix(2))
        return lingue.contains(l) ? l : "en"
    }

    static func leggi(_ f: URL) -> Profilo {
        guard let d = try? Data(contentsOf: f), let p = try? JSONDecoder().decode(Profilo.self, from: d) else { return Profilo() }
        return p
    }

    func salva(_ f: URL) throws {
        try FileManager.default.createDirectory(at: f.deletingLastPathComponent(), withIntermediateDirectories: true)
        let e = JSONEncoder()
        e.outputFormatting = [.prettyPrinted, .sortedKeys]
        try e.encode(self).write(to: f, options: .atomic)
    }
}
