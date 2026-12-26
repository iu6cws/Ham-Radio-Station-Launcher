import Foundation

/// Il motore delle radio (programma rigctl-motore, scritto in Go): lo avvia, lo riavvia se cade
/// e lo chiude insieme all'app. Il motore ferma i server e il PTT quando riceve la chiusura.
final class Motore {
    private let programma: URL
    private let argomenti: [String]
    private var processo: Process?
    private var ingresso: Pipe?   // finché resta aperto, il motore lavora
    private var chiuso = false
    private var cadute = 0
    /// Indirizzo del pannello delle radio, a ogni avvio riuscito.
    var suPronto: ((URL) -> Void)?
    var suErrore: ((String) -> Void)?

    init(programma: URL, argomenti: [String] = ["-child"]) {
        self.programma = programma
        self.argomenti = argomenti
    }

    func avvia() {
        if chiuso { return }
        let p = Process(), dentro = Pipe(), fuori = Pipe()
        p.executableURL = programma
        p.arguments = argomenti
        p.standardInput = dentro
        p.standardOutput = fuori
        p.terminationHandler = { [weak self] _ in
            DispatchQueue.main.async { self?.caduto() }
        }
        do {
            try p.run()
        } catch {
            suErrore?(error.localizedDescription)
            return
        }
        processo = p
        ingresso = dentro
        let lettura = fuori.fileHandleForReading
        DispatchQueue.global().async { [weak self] in
            // La prima riga è "READY http://127.0.0.1:porta/?t=chiave".
            var dati = Data()
            while !dati.contains(10) {
                let pezzo = lettura.availableData
                if pezzo.isEmpty { return }
                dati.append(pezzo)
            }
            let riga = String(decoding: dati, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
            guard riga.hasPrefix("READY "), let u = URL(string: String(riga.dropFirst(6))) else { return }
            DispatchQueue.main.async { self?.suPronto?(u) }
        }
    }

    private func caduto() {
        if chiuso { return }
        processo = nil
        cadute += 1
        if cadute > 5 {
            suErrore?("rigctl-motore")
            return
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { [weak self] in self?.avvia() }
    }

    func ferma() {
        chiuso = true
        guard let p = processo, p.isRunning else { return }
        p.terminate()
        p.waitUntilExit()
    }
}
