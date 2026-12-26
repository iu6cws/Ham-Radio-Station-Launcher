import Cocoa
import ServiceManagement
import UserNotifications
import WebKit

/// Vista web che accetta app trascinate dal Finder (la pagina da sola non vede i percorsi).
final class VistaPannello: WKWebView {
    var suTrascina: ((NSPoint) -> Void)?
    var suRilascia: ((NSPoint, [URL]) -> Void)?

    private func link(_ s: NSDraggingInfo) -> [URL] {
        (s.draggingPasteboard.readObjects(forClasses: [NSURL.self], options: nil) as? [URL]) ?? []
    }
    private func punto(_ s: NSDraggingInfo) -> NSPoint {
        let p = convert(s.draggingLocation, from: nil)
        return NSPoint(x: p.x, y: isFlipped ? p.y : bounds.height - p.y)
    }
    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation { draggingUpdated(sender) }
    override func draggingUpdated(_ sender: NSDraggingInfo) -> NSDragOperation {
        if link(sender).isEmpty { return [] }
        suTrascina?(punto(sender))
        return sender.draggingSourceOperationMask.contains(.link) ? .link : .copy
    }
    override func draggingExited(_ sender: NSDraggingInfo?) { suTrascina?(NSPoint(x: -1, y: -1)) }
    override func prepareForDragOperation(_ sender: NSDraggingInfo) -> Bool { !link(sender).isEmpty }
    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        let l = link(sender)
        if l.isEmpty { return false }
        suRilascia?(punto(sender), l)
        return true
    }
    override func concludeDragOperation(_ sender: NSDraggingInfo?) {}
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
}

final class Delegato: NSObject, NSApplicationDelegate, NSWindowDelegate, WKScriptMessageHandler, WKNavigationDelegate,
                      UNUserNotificationCenterDelegate {
    var finestra: NSWindow!
    var web: VistaPannello!
    var webRadio: WKWebView!
    var motore: Motore?
    var attivita: NSObjectProtocol?
    var aggiornamento: Aggiornamento?
    var orologio: Timer?
    var riapriDopo = false        // "Installa e riavvia"
    var inTrasmissione = false
    var annunciata = ""           // versione già notificata
    let archivio: Archivio
    var icone: [String: String] = [:]
    var profilo: Profilo
    let fileProfilo: URL

    override init() {
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        archivio = Archivio(file: base.appendingPathComponent("Avvio Stazione IU6CWS/pulsanti.json"))
        fileProfilo = base.appendingPathComponent("Avvio Stazione IU6CWS/profilo.json")
        profilo = Profilo.leggi(fileProfilo)
        super.init()
    }

    /// Testo nella lingua scelta nel Setup.
    func tr(_ it: String, _ en: String, _ ro: String) -> String {
        switch profilo.lingua {
        case "it": return it
        case "ro": return ro
        default: return en
        }
    }
    var titolo: String { tr("Avvio Stazione", "Station Launcher", "Pornire Stație")
        + (profilo.nominativo.isEmpty ? "" : " " + profilo.nominativo) }

    // MARK: avvio

    func applicationDidFinishLaunching(_ n: Notification) {
        creaMenu()
        let conf = WKWebViewConfiguration()
        conf.userContentController.add(self, name: "iu")
        let quadro = NSRect(x: 0, y: 0, width: 1200, height: 800)
        web = VistaPannello(frame: quadro, configuration: conf)
        web.navigationDelegate = self
        web.registerForDraggedTypes([.fileURL, .URL])
        web.suTrascina = { [weak self] p in self?.js("IU.hover(\(p.x),\(p.y))") }
        web.suRilascia = { [weak self] p, u in
            let l = u.map { x -> [String: String] in
                let t = x.isFileURL ? x.path : x.absoluteString
                return ["link": t, "name": Link.nome(t)]
            }
            self?.js("IU.drop(\(p.x),\(p.y),\(Self.json(l)))")
        }

        finestra = NSWindow(contentRect: quadro,
                            styleMask: [.titled, .closable, .miniaturizable, .resizable],
                            backing: .buffered, defer: false)
        finestra.title = titolo
        finestra.titlebarAppearsTransparent = true
        finestra.appearance = NSAppearance(named: .darkAqua)
        finestra.backgroundColor = NSColor(srgbRed: 0.16, green: 0.17, blue: 0.19, alpha: 1)
        finestra.isReleasedWhenClosed = false
        finestra.contentMinSize = NSSize(width: 720, height: 480)
        let doppio = NSView(frame: quadro)
        web.autoresizingMask = [.width, .height]
        doppio.addSubview(web)
        let confRadio = WKWebViewConfiguration()
        confRadio.userContentController.add(self, name: "iu")
        webRadio = WKWebView(frame: quadro, configuration: confRadio)
        webRadio.navigationDelegate = self
        webRadio.autoresizingMask = [.width, .height]
        webRadio.isHidden = true
        doppio.addSubview(webRadio)
        finestra.contentView = doppio
        finestra.delegate = self
        finestra.center()
        finestra.setFrameAutosaveName("Pannello12")
        applicaPin()
        finestra.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)

        let pagina = Bundle.main.url(forResource: "index", withExtension: "html")!
        web.loadFileURL(pagina, allowingReadAccessTo: pagina.deletingLastPathComponent())

        let c = NSWorkspace.shared.notificationCenter
        for nome in [NSWorkspace.didLaunchApplicationNotification, NSWorkspace.didTerminateApplicationNotification] {
            c.addObserver(self, selector: #selector(appCambiata), name: nome, object: nil)
        }
        // Niente App Nap: i programmi collegati alle radio devono avere sempre risposta.
        attivita = ProcessInfo.processInfo.beginActivity(options: .userInitiatedAllowingIdleSystemSleep,
                                                         reason: "Server delle radio attivo")
        paginaRadio(tr("Avvio le radio…", "Starting the radios…", "Pornesc radiourile…"))
        preparaRadio()
        preparaAggiornamento()
    }

    @objc func appCambiata(_ n: Notification) { mandaStato() }
    func applicationDidBecomeActive(_ n: Notification) { if web != nil { mandaStato() } }
    func applicationShouldTerminateAfterLastWindowClosed(_ s: NSApplication) -> Bool { false }

    // Il pulsante rosso nasconde la finestra: i server delle radio restano attivi.
    func windowShouldClose(_ sender: NSWindow) -> Bool {
        sender.orderOut(nil)
        return false
    }
    func applicationShouldHandleReopen(_ s: NSApplication, hasVisibleWindows v: Bool) -> Bool {
        finestra.makeKeyAndOrderFront(nil)
        return true
    }
    func applicationWillTerminate(_ n: Notification) {
        motore?.ferma()
        if let a = aggiornamento, a.daInstallare { a.installa(riapri: riapriDopo) }
    }

    // MARK: aggiornamento

    var versione: String { Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "0" }
    var aggAutomatico: Bool { UserDefaults.standard.object(forKey: "aggiornaDaSola") as? Bool ?? true }

    func preparaAggiornamento() {
        UNUserNotificationCenter.current().delegate = self
        let dati = fileProfilo.deletingLastPathComponent()
        let a = Aggiornamento(Aggiornamento.Impostazioni(app: Bundle.main.bundleURL, identificativo: "it.iu6cws.AvvioStazione",
                                                         versione: versione, cartella: dati))
        a.automatico = aggAutomatico
        a.suCambio = { [weak self] f in self?.aggCambiato(f) }
        aggiornamento = a
        DispatchQueue.main.asyncAfter(deadline: .now() + 8) { a.cerca() }
        orologio = Timer.scheduledTimer(withTimeInterval: 6 * 3600, repeats: true) { _ in a.cerca() }
    }

    func aggCambiato(_ f: Aggiornamento.Fase) {
        mandaAggiornamento()
        switch f {
        case .disponibile(let v):
            notifica(v, tr("Apri Avvio Stazione per scaricarla.", "Open Avvio Stazione to download it.", "Deschide Avvio Stazione pentru a o descărca."))
        case .pronto(let v):
            notifica(v, tr("È già scaricata: si installa quando esci, oppure premi Installa e riavvia.",
                           "Already downloaded: it installs when you quit, or press Install and restart.",
                           "Este descărcată: se instalează la ieșire sau apasă Instalează și repornește."))
        default: break
        }
    }

    func mandaAggiornamento() {
        var o: [String: Any] = ["fase": ""]
        switch aggiornamento?.fase ?? .nessuno {
        case .nessuno: break
        case .disponibile(let v): o = ["fase": "disponibile", "versione": v]
        case .scarico(let v): o = ["fase": "scarico", "versione": v]
        case .pronto(let v): o = ["fase": "pronto", "versione": v]
        case .errore(let e): o = ["fase": "errore", "codice": e]
        }
        js("IU.update(\(Self.json(o)))")
    }

    func notifica(_ v: String, _ testo: String) {
        if annunciata == v { return }
        annunciata = v
        let titolo = tr("Nuova versione", "New version", "Versiune nouă") + " " + v
        let centro = UNUserNotificationCenter.current()
        centro.requestAuthorization(options: [.alert, .sound]) { ok, _ in
            if !ok { return }   // l'avviso resta comunque nel pannello
            let c = UNMutableNotificationContent()
            c.title = titolo
            c.body = testo
            c.sound = .default
            centro.add(UNNotificationRequest(identifier: "aggiornamento", content: c, trigger: nil), withCompletionHandler: nil)
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        completionHandler([.banner, .sound])
    }
    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler completionHandler: @escaping () -> Void) {
        DispatchQueue.main.async { [weak self] in self?.mostra(radio: false) }
        completionHandler()
    }

    func installaOra() {
        guard let a = aggiornamento, a.daInstallare else { return }
        if inTrasmissione {
            avvisa(tr("La radio sta trasmettendo: riprova dopo.", "The radio is transmitting: try again later.", "Radioul emite: încearcă mai târziu."), errore: true)
            return
        }
        riapriDopo = true
        NSApp.terminate(nil)
    }

    @objc func cercaAggiornamenti(_ s: Any?) {
        mostra(radio: false)
        avvisa(tr("Cerco aggiornamenti…", "Checking for updates…", "Caut actualizări…"))
        aggiornamento?.cerca { [weak self] ok in
            guard let s = self else { return }
            if !ok {
                s.avvisa(s.tr("Non riesco a controllare: verifica Internet.", "I can't check: verify the Internet connection.", "Nu pot verifica: controlează Internetul."), errore: true)
            } else if s.aggiornamento?.fase == Aggiornamento.Fase.nessuno {
                s.avvisa(s.tr("Hai già l'ultima versione", "You have the latest version", "Ai deja ultima versiune") + " (" + s.versione + ")")
            }
        }
    }

    /// Dopo un aggiornamento lo dice una volta sola.
    func salutaVersione() {
        let d = UserDefaults.standard, prima = d.string(forKey: "ultimaVersione")
        d.set(versione, forKey: "ultimaVersione")
        if let p = prima, Aggiornamento.piuNuova(versione, di: p) {
            avvisa(tr("Aggiornata alla versione", "Updated to version", "Actualizată la versiunea") + " " + versione)
        }
    }

    // MARK: radio

    /// Il vecchio Rigctl Server userebbe le stesse porte: va chiuso prima di avviare il motore.
    func preparaRadio() {
        let vecchie = NSRunningApplication.runningApplications(withBundleIdentifier: "it.iu6cws.RigctlServer")
        if vecchie.isEmpty { avviaRadio(); return }
        let a = NSAlert()
        a.messageText = tr("Rigctl Server è già aperto", "Rigctl Server is already open", "Rigctl Server este deja deschis")
        a.informativeText = tr("Ora le radio sono qui dentro. Chiudo la vecchia app e continuo?",
                               "The radios are now in here. Shall I close the old app and continue?",
                               "Radiourile sunt acum aici. Închid aplicația veche și continui?")
        a.addButton(withTitle: tr("Chiudi e continua", "Close and continue", "Închide și continuă"))
        a.addButton(withTitle: tr("Non ora", "Not now", "Nu acum"))
        guard a.runModal() == .alertFirstButtonReturn else {
            paginaRadio(tr("Radio non attive. Chiudi Rigctl Server e riapri questa app.", "Radios off. Quit Rigctl Server and reopen this app.",
                           "Radiouri inactive. Închide Rigctl Server și redeschide aplicația."))
            avvisa(tr("Radio non attive: chiudi Rigctl Server e riapri questa app.", "Radios off: quit Rigctl Server and reopen this app.",
                      "Radiouri inactive: închide Rigctl Server și redeschide aplicația."), errore: true)
            return
        }
        vecchie.forEach { $0.terminate() }
        aspettaChiusura(vecchie, giri: 40)
    }

    func aspettaChiusura(_ v: [NSRunningApplication], giri: Int) {
        if v.allSatisfy({ $0.isTerminated }) { avviaRadio(); return }
        if giri == 0 {
            avvisa(tr("Rigctl Server non si chiude: chiudilo a mano e riapri questa app.", "Rigctl Server does not quit: quit it yourself and reopen this app.",
                      "Rigctl Server nu se închide: închide-l manual și redeschide aplicația."), errore: true)
            return
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) { [weak self] in self?.aspettaChiusura(v, giri: giri - 1) }
    }

    func avviaRadio() {
        guard let exe = Bundle.main.executableURL else { return }
        let m = Motore(programma: exe.deletingLastPathComponent().appendingPathComponent("rigctl-motore"))
        m.suPronto = { [weak self] u in
            guard let u = URL(string: u.absoluteString + "&unita=1") else { return }
            self?.webRadio.load(URLRequest(url: u))
        }
        m.suErrore = { [weak self] e in
            guard let s = self else { return }
            s.paginaRadio(s.tr("Le radio non partono. Chiudi e riapri l'app.", "The radios do not start. Quit and reopen the app.",
                               "Radiourile nu pornesc. Închide și redeschide aplicația."))
            s.avvisa(s.tr("Le radio non partono", "The radios do not start", "Radiourile nu pornesc") + ": " + e, errore: true)
        }
        motore = m
        m.avvia()
    }

    /// Testo al posto del pannello delle radio, finché il motore non è pronto.
    func paginaRadio(_ testo: String) {
        webRadio.loadHTMLString("""
        <meta charset="utf-8"><body style="margin:0;height:100vh;display:flex;flex-direction:column;gap:24px;align-items:center;justify-content:center;\
        background:#24272b;color:#ffb23e;font:22px 'DIN Alternate',sans-serif"><div>\(testo)</div>\
        <button style="font:inherit;font-size:17px;padding:8px 20px" onclick="webkit.messageHandlers.iu.postMessage({cmd:'pannello'})">◀ App</button>
        """, baseURL: nil)
    }

    /// Passa dal pannello delle app a quello delle radio e viceversa.
    func mostra(radio: Bool) {
        webRadio.isHidden = !radio
        web.isHidden = radio
        finestra.makeKeyAndOrderFront(nil)
        finestra.makeFirstResponder(radio ? webRadio : web)
    }
    @objc func mostraApp(_ s: Any?) { mostra(radio: false) }
    @objc func mostraRadio(_ s: Any?) { mostra(radio: true) }
    @objc func accendiRadio(_ s: Any?) { jsRadio("$('bT').click()") }
    @objc func spegniRadio(_ s: Any?) { jsRadio("$('bF').click()") }
    func jsRadio(_ s: String) { webRadio.evaluateJavaScript(s, completionHandler: nil) }

    /// Lingua e nominativo si scelgono una volta sola, nel Setup della stazione.
    func mandaProfiloRadio() {
        jsRadio("window.IURadio&&IURadio.profilo(\(Self.json(["lingua": profilo.lingua, "nominativo": profilo.nominativo])))")
    }

    // Il pannello non naviga mai: solo la sua pagina locale.
    func webView(_ w: WKWebView, decidePolicyFor a: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        if w === webRadio {
            decisionHandler(a.request.url?.host == "127.0.0.1" || a.request.url?.scheme == "about" ? .allow : .cancel)
            return
        }
        decisionHandler(a.request.url?.lastPathComponent == "index.html" && a.request.url?.isFileURL == true ? .allow : .cancel)
    }
    func webViewWebContentProcessDidTerminate(_ w: WKWebView) { w.reload() }

    // MARK: messaggi dalla pagina

    func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) {
        guard let o = m.body as? [String: Any], let cmd = o["cmd"] as? String else { return }
        let i = (o["i"] as? NSNumber)?.intValue ?? -1
        switch cmd {
        case "ready": mandaStato(); mandaAggiornamento(); salutaVersione()
        case "launch": avvia(i, davanti: true)
        case "launchAll":
            for k in archivio.slot.indices where archivio.slot[k] != nil && !(aperta(archivio.slot[k]!)) {
                avvia(k, davanti: false)
            }
        case "browse": scegli()
        case "save":
            let a = (o["to"] as? NSNumber)?.intValue ?? i
            let link = (o["link"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            guard let p = crea(link, nome: o["name"] as? String ?? "") else {
                js("IU.saved(\(Self.json(["ok": false, "error": tr("Non trovo questa app. Controlla il link o premi Scegli app.", "I can't find this app. Check the link or press Choose app.", "Nu găsesc aplicația. Verifică linkul sau apasă Alege aplicația.")] as [String: Any])))")
                return
            }
            archivio.metti(p, da: i, a: a)
            mandaStato()
            if let e = archivio.errore {
                js("IU.saved(\(Self.json(["ok": false, "error": nonSalvo(e)] as [String: Any])))")
            } else {
                js("IU.saved(\(Self.json(["ok": true, "i": a] as [String: Any])))")
            }
        case "drop": rilascia(o["links"] as? [String] ?? [], da: i)
        case "remove": archivio.togli(i); mandaStato(); avvisaErrore()
        case "setup":
            let nuovo = Profilo(pagina: o["dati"] as? [String: Any] ?? [:])
            do {
                try nuovo.salva(fileProfilo)
                profilo = nuovo
                finestra.title = titolo
                creaMenu()
                mandaProfiloRadio()
                let daSola = (o["agg"] as? NSNumber)?.boolValue ?? true
                UserDefaults.standard.set(daSola, forKey: "aggiornaDaSola")
                aggiornamento?.automatico = daSola
                if let e = impostaAvvio((o["auto"] as? NSNumber)?.boolValue ?? false) {
                    mandaStato()
                    js("IU.setupSaved(\(Self.json(["ok": false, "error": e] as [String: Any])))")
                } else {
                    mandaStato()
                    js("IU.setupSaved(\(Self.json(["ok": true] as [String: Any])))")
                }
            } catch {
                js("IU.setupSaved(\(Self.json(["ok": false, "error": nonSalvo(error.localizedDescription)] as [String: Any])))")
            }
        case "kofi": apriKofi(nil)
        case "radio": mostra(radio: true)
        case "pannello": mostra(radio: false)
        case "radioPronta": mandaProfiloRadio()
        case "aggScarica": aggiornamento?.scarica()
        case "aggInstalla": installaOra()
        case "aggNovita": if let u = aggiornamento?.pagina, u.scheme == "https", u.host == "github.com" { NSWorkspace.shared.open(u) }
        case "radioStato":
            inTrasmissione = (o["radio"] as? [[String: Any]] ?? []).contains { ($0["tx"] as? NSNumber)?.boolValue ?? false }
            js("IU.radio(\(Self.json(o["radio"] as? [Any] ?? [])))")
        case "pin":
            UserDefaults.standard.set((o["on"] as? NSNumber)?.boolValue ?? false, forKey: "pin")
            applicaPin(); mandaStato()
        default: break
        }
    }

    func rilascia(_ link: [String], da primo: Int) {
        var posti = ([primo] + Array(archivio.slot.indices)).filter { archivio.slot.indices.contains($0) && archivio.slot[$0] == nil }
        var messi = 0
        for l in link {
            guard let k = posti.first else { break }
            guard let p = crea(l, nome: "") else { continue }
            archivio.metti(p, da: k, a: k)
            posti.removeAll { $0 == k }
            messi += 1
        }
        mandaStato()
        if archivio.errore != nil { avvisaErrore(); return }
        if messi < link.count { avvisa(tr("Aggiunte \(messi) app su \(link.count)", "Added \(messi) of \(link.count) apps", "Adăugate \(messi) din \(link.count) aplicații"), errore: true) }
        else { avvisa(messi == 1 ? tr("App aggiunta", "App added", "Aplicație adăugată") : tr("Aggiunte \(messi) app", "Added \(messi) apps", "Adăugate \(messi) aplicații")) }
    }

    func crea(_ link: String, nome: String) -> Pulsante? {
        let n = nome.trimmingCharacters(in: .whitespacesAndNewlines)
        switch Link.risolvi(link) {
        case .niente: return nil
        case .web(let u):
            return Pulsante(name: n.isEmpty ? Link.nome(link) : n, link: u.absoluteString, bundleID: nil)
        case .file(let p):
            guard FileManager.default.fileExists(atPath: p) else { return nil }
            return Pulsante(name: n.isEmpty ? Link.nome(p) : n, link: p, bundleID: Bundle(path: p)?.bundleIdentifier)
        }
    }

    // MARK: app

    /// Indirizzo da aprire; se l'app è stata spostata la ritrova dal suo identificativo.
    func indirizzo(_ p: Pulsante) -> URL? {
        switch Link.risolvi(p.link) {
        case .web(let u): return u
        case .niente: return nil
        case .file(let f):
            if FileManager.default.fileExists(atPath: f) { return URL(fileURLWithPath: f) }
            if let b = p.bundleID { return NSWorkspace.shared.urlForApplication(withBundleIdentifier: b) }
            return nil
        }
    }

    func aperta(_ p: Pulsante) -> Bool {
        guard let u = indirizzo(p), u.isFileURL, u.pathExtension.lowercased() == "app" else { return false }
        let mio = u.resolvingSymlinksInPath().path
        return NSWorkspace.shared.runningApplications.contains {
            !$0.isTerminated && $0.bundleURL?.resolvingSymlinksInPath().path == mio
        }
    }

    func avvia(_ i: Int, davanti: Bool) {
        guard archivio.slot.indices.contains(i), let p = archivio.slot[i] else { return }
        guard let u = indirizzo(p) else {
            avvisa(p.name + ": " + tr("non la trovo, controlla il link", "not found, check the link", "nu o găsesc, verifică linkul"), errore: true)
            mandaStato()
            return
        }
        let conf = NSWorkspace.OpenConfiguration()
        conf.activates = davanti
        let fine: (NSRunningApplication?, Error?) -> Void = { [weak self] _, e in
            DispatchQueue.main.async {
                if let e = e { self?.avvisa("\(p.name): \(e.localizedDescription)", errore: true) }
                self?.mandaStato()
            }
        }
        if u.isFileURL && u.pathExtension.lowercased() == "app" {
            NSWorkspace.shared.openApplication(at: u, configuration: conf, completionHandler: fine)
        } else {
            NSWorkspace.shared.open(u, configuration: conf, completionHandler: fine)
        }
    }

    func scegli() {
        let s = NSOpenPanel()
        s.title = tr("Scegli app", "Choose app", "Alege aplicația")
        s.prompt = tr("Scegli", "Choose", "Alege")
        s.message = tr("Scegli l'app da mettere sul pulsante", "Choose the app for this button", "Alege aplicația pentru acest buton")
        s.directoryURL = URL(fileURLWithPath: "/Applications")
        s.canChooseFiles = true
        s.canChooseDirectories = false
        s.allowsMultipleSelection = false
        s.beginSheetModal(for: finestra) { [weak self] r in
            guard r == .OK, let u = s.url else { return }
            self?.js("IU.picked(\(Self.json(["link": u.path, "name": Link.nome(u.path)])))")
        }
    }

    func icona(_ u: URL) -> String? {
        if let g = icone[u.path] { return g }
        let img = NSWorkspace.shared.icon(forFile: u.path)
        guard let r = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 192, pixelsHigh: 192, bitsPerSample: 8,
                                       samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                       colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else { return nil }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: r)
        NSGraphicsContext.current?.imageInterpolation = .high
        img.draw(in: NSRect(x: 0, y: 0, width: 192, height: 192), from: .zero, operation: .copy, fraction: 1)
        NSGraphicsContext.restoreGraphicsState()
        let b = r.representation(using: .png, properties: [:])?.base64EncodedString()
        icone[u.path] = b
        return b
    }

    // MARK: avvio automatico

    /// Aggiunge o toglie l'app dagli elementi login del Mac. Restituisce l'errore da mostrare, se c'è.
    func impostaAvvio(_ acceso: Bool) -> String? {
        let s = SMAppService.mainApp
        if acceso == (s.status == .enabled) { return nil }
        do {
            if acceso { try s.register() } else { try s.unregister() }
        } catch {
            if s.status != .requiresApproval {
                return tr("Avvio automatico non modificato", "Automatic start not changed", "Pornirea automată nu a fost modificată")
                    + ": " + error.localizedDescription
            }
        }
        if acceso && s.status == .requiresApproval {
            SMAppService.openSystemSettingsLoginItems()
            return tr("Attiva Avvio Stazione IU6CWS negli elementi login che ho aperto.",
                      "Turn on Avvio Stazione IU6CWS in the Login Items I opened.",
                      "Activează Avvio Stazione IU6CWS în elementele de login pe care le-am deschis.")
        }
        return nil
    }

    // MARK: verso la pagina

    func mandaStato() {
        let s: [Any] = archivio.slot.map { p -> Any in
            guard let p = p else { return NSNull() }
            let u = indirizzo(p)
            var d: [String: Any] = ["name": p.name, "link": p.link, "running": aperta(p), "missing": u == nil]
            if let u = u, u.isFileURL, let ic = icona(u) { d["icon"] = ic }
            return d
        }
        let o: [String: Any] = ["slots": s, "pin": UserDefaults.standard.bool(forKey: "pin"),
                                "profilo": profilo.perPagina, "auto": SMAppService.mainApp.status == .enabled,
                                "conRadio": true, "agg": aggAutomatico]
        js("IU.state(\(Self.json(o)))")
    }

    func avvisa(_ t: String, errore: Bool = false) {
        js("IU.say(\(Self.json(["text": t, "err": errore] as [String: Any])))")
    }
    func nonSalvo(_ e: String) -> String {
        tr("Non riesco a salvare", "I can't save", "Nu pot salva") + ": " + e
    }
    /// Pagina "Buy me a Coffee" di IU6CWS (offerta volontaria).
    @objc func apriKofi(_ s: Any?) { NSWorkspace.shared.open(URL(string: "https://ko-fi.com/iu6cws")!) }
    @objc func apriSetup(_ s: Any?) { mostra(radio: false); js("IU.openSetup()") }
    func avvisaErrore() {
        if let e = archivio.errore { avvisa(nonSalvo(e), errore: true) }
    }
    func applicaPin() { finestra.level = UserDefaults.standard.bool(forKey: "pin") ? .floating : .normal }

    func js(_ s: String) { web.evaluateJavaScript("window.IU&&" + s, completionHandler: nil) }

    static func json(_ o: Any) -> String {
        guard let d = try? JSONSerialization.data(withJSONObject: o), let s = String(data: d, encoding: .utf8) else { return "null" }
        return s
    }

    // MARK: menu (serve anche per copia e incolla nei campi)

    func creaMenu() {
        let barra = NSMenu()
        func menu(_ titolo: String, _ voci: [(String, Selector, String)]) {
            let v = NSMenuItem(), m = NSMenu(title: titolo)
            for x in voci { m.addItem(withTitle: x.0, action: x.1, keyEquivalent: x.2) }
            v.submenu = m
            barra.addItem(v)
        }
        menu("Avvio Stazione", [
            (tr("Informazioni su Avvio Stazione", "About Avvio Stazione", "Despre Avvio Stazione"), #selector(NSApplication.orderFrontStandardAboutPanel(_:)), ""),
            (tr("Cerca aggiornamenti…", "Check for updates…", "Caută actualizări…"), #selector(cercaAggiornamenti(_:)), ""),
            ("Setup…", #selector(apriSetup(_:)), ","),
            ("☕ Buy me a Coffee…", #selector(apriKofi(_:)), ""),
            (tr("Nascondi", "Hide", "Ascunde"), #selector(NSApplication.hide(_:)), "h"),
            (tr("Esci", "Quit", "Ieșire"), #selector(NSApplication.terminate(_:)), "q")])
        menu(tr("Composizione", "Edit", "Editare"), [
            (tr("Annulla", "Undo", "Anulează"), Selector(("undo:")), "z"),
            (tr("Taglia", "Cut", "Decupează"), #selector(NSText.cut(_:)), "x"),
            (tr("Copia", "Copy", "Copiază"), #selector(NSText.copy(_:)), "c"),
            (tr("Incolla", "Paste", "Lipește"), #selector(NSText.paste(_:)), "v"),
            (tr("Seleziona tutto", "Select All", "Selectează tot"), #selector(NSText.selectAll(_:)), "a")])
        menu(tr("Pannelli", "Panels", "Panouri"), [
            ("App", #selector(mostraApp(_:)), "1"),
            ("Radio", #selector(mostraRadio(_:)), "2"),
            (tr("Avvia i server delle radio", "Start the radio servers", "Pornește serverele radio"), #selector(accendiRadio(_:)), "r"),
            (tr("Ferma i server delle radio", "Stop the radio servers", "Oprește serverele radio"), #selector(spegniRadio(_:)), ".")])
        menu(tr("Finestra", "Window", "Fereastră"), [
            (tr("Contrai", "Minimize", "Minimizează"), #selector(NSWindow.performMiniaturize(_:)), "m"),
            (tr("Chiudi", "Close", "Închide"), #selector(NSWindow.performClose(_:)), "w")])
        NSApp.mainMenu = barra
    }
}

let app = NSApplication.shared
let delegato = Delegato()
app.delegate = delegato
app.setActivationPolicy(.regular)
app.run()
