package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"iu6cws/rigctlserver/cliente"
)

// App riceve i messaggi della pagina e le risponde, come main.swift sul Mac.
type App struct {
	ctx      context.Context
	mu       sync.Mutex
	arch     *Archivio
	prof     Profilo
	fin      Finestra
	cartella string
	icone    map[string]string
	ultimo   string
	radio    *cliente.Cliente
}

// Finestra: grandezza e "sempre in primo piano" ricordate tra un avvio e l'altro.
type Finestra struct {
	Larga int  `json:"larga"`
	Alta  int  `json:"alta"`
	Pin   bool `json:"pin"`
}

type messaggio struct {
	Cmd   string   `json:"cmd"`
	I     *int     `json:"i"`
	To    *int     `json:"to"`
	Link  string   `json:"link"`
	Name  string   `json:"name"`
	Links []string `json:"links"`
	On    bool     `json:"on"`
	X     float64  `json:"x"`
	Y     float64  `json:"y"`
	Dati  Profilo  `json:"dati"`
	Auto  bool     `json:"auto"`
}

func nuovaApp() *App {
	base, err := os.UserConfigDir() // %APPDATA%
	if err != nil {
		base = "."
	}
	c := filepath.Join(base, "Avvio Stazione IU6CWS")
	a := &App{cartella: c, icone: map[string]string{}, fin: Finestra{Larga: 1200, Alta: 830}}
	a.arch = apriArchivio(filepath.Join(c, "pulsanti.json"))
	a.prof = leggiProfilo(filepath.Join(c, "profilo.json"))
	a.radio = cliente.Apri(filepath.Join(c, "radio-rete.json"), filepath.Join(base, "Rigctl Client IU6CWS", "config.json"))
	a.radio.Profilo(a.prof.Lingua, a.prof.Nominativo)
	if d, err := os.ReadFile(filepath.Join(c, "finestra.json")); err == nil {
		f := a.fin
		if json.Unmarshal(d, &f) == nil && f.Larga >= 720 && f.Alta >= 480 {
			a.fin = f
		}
	}
	return a
}

func (a *App) avvio(ctx context.Context) {
	a.ctx = ctx
	if autoAttivo() {
		impostaAuto(true) // aggiorna il percorso se l'exe è stato spostato
	}
	if sc, err := runtime.ScreenGetAll(ctx); err == nil {
		for _, s := range sc {
			if s.IsCurrent && s.Size.Width > 0 {
				l, h := min(a.fin.Larga, s.Size.Width-20), min(a.fin.Alta, s.Size.Height-70)
				if l != a.fin.Larga || h != a.fin.Alta {
					runtime.WindowSetSize(ctx, l, h)
				}
			}
		}
	}
	runtime.WindowCenter(ctx)
	go a.guardaRadio()
	go func() { // LED: controlla ogni due secondi quali programmi sono aperti
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				a.stato(false)
			}
		}
	}()
}

// guardaRadio tiene aggiornata sul display del pannello App la frequenza della radio in rete.
func (a *App) guardaRadio() {
	prima := "[]"
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(700 * time.Millisecond):
		}
		l := []m{}
		if nome, f, tx, on := a.radio.Radio(); on {
			l = append(l, m{"nome": nome, "freq": f, "tx": tx, "on": true})
		}
		if s := js(l); s != prima {
			prima = s
			a.esegui("radio", l)
		}
	}
}

func (a *App) spegni(context.Context) { a.radio.Chiudi() }

func (a *App) chiusura(ctx context.Context) bool {
	if runtime.WindowIsNormal(ctx) {
		a.fin.Larga, a.fin.Alta = runtime.WindowGetSize(ctx)
	}
	scriviJSON(filepath.Join(a.cartella, "finestra.json"), a.fin)
	return false
}

func (a *App) tr(it, en, ro string) string {
	switch a.prof.Lingua {
	case "it":
		return it
	case "ro":
		return ro
	}
	return en
}

func (a *App) titolo() string {
	return strings.TrimSpace(a.tr("Avvio Stazione", "Station Launcher", "Pornire Stație") + " " + a.prof.Nominativo)
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func (a *App) esegui(f string, v ...any) {
	s := make([]string, len(v))
	for i, x := range v {
		s[i] = js(x)
	}
	runtime.WindowExecJS(a.ctx, "window.IU&&IU."+f+"("+strings.Join(s, ",")+")")
}

type m = map[string]any

func (a *App) avvisa(t string, err bool) { a.esegui("say", m{"text": t, "err": err}) }
func (a *App) nonSalvo(e error) string {
	return a.tr("Non riesco a salvare", "I can't save", "Nu pot salva") + ": " + e.Error()
}
func (a *App) nonTrovo() string {
	return a.tr("non la trovo, controlla il link", "not found, check the link", "nu o găsesc, verifică linkul")
}

// Invia è chiamata dalla pagina.
func (a *App) Invia(testo string) {
	var o messaggio
	if json.Unmarshal([]byte(testo), &o) != nil {
		return
	}
	i := -1
	if o.I != nil {
		i = *o.I
	}
	switch o.Cmd {
	case "ready":
		runtime.WindowSetTitle(a.ctx, a.titolo())
		a.stato(true)
	case "launch":
		a.apri(i, true)
	case "launchAll":
		pr := processi()
		for k := range massimo {
			a.mu.Lock()
			p := a.arch.slot[k]
			a.mu.Unlock()
			if p != nil && len(pr.di(risolvi(p.Link).File)) == 0 {
				a.apri(k, false)
			}
		}
	case "browse":
		f, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
			Title:            a.tr("Scegli l'app da mettere sul pulsante", "Choose the app for this button", "Alege aplicația pentru acest buton"),
			DefaultDirectory: cartellaProgrammi(),
			Filters: []runtime.FileFilter{
				{DisplayName: a.tr("Programmi", "Programs", "Programe"), Pattern: "*.exe;*.lnk;*.bat;*.cmd"},
				{DisplayName: a.tr("Tutti i file", "All files", "Toate fișierele"), Pattern: "*.*"}},
		})
		if err == nil && f != "" {
			a.esegui("picked", m{"link": f, "name": nomeDi(f)})
		}
	case "save":
		in := i
		if o.To != nil {
			in = *o.To
		}
		p := crea(o.Link, o.Name)
		if p == nil {
			a.esegui("saved", m{"ok": false, "error": a.tr("Non trovo questa app. Controlla il link o premi Scegli app.", "I can't find this app. Check the link or press Choose app.", "Nu găsesc aplicația. Verifică linkul sau apasă Alege aplicația.")})
			return
		}
		a.mu.Lock()
		err := a.arch.metti(*p, i, in)
		a.mu.Unlock()
		a.stato(true)
		if err != nil {
			a.esegui("saved", m{"ok": false, "error": a.nonSalvo(err)})
		} else {
			a.esegui("saved", m{"ok": true, "i": in})
		}
	case "files": // percorsi trascinati sul pannello
		l := []m{}
		for _, f := range o.Links {
			l = append(l, m{"link": f, "name": nomeDi(f)})
		}
		if len(l) > 0 {
			a.esegui("drop", o.X, o.Y, l)
		}
	case "drop":
		a.rilascia(o.Links, i)
	case "remove":
		a.mu.Lock()
		err := a.arch.togli(i)
		a.mu.Unlock()
		a.stato(true)
		if err != nil {
			a.avvisa(a.nonSalvo(err), true)
		}
	case "setup":
		n := o.Dati.pulito()
		if err := scriviJSON(filepath.Join(a.cartella, "profilo.json"), n); err != nil {
			a.esegui("setupSaved", m{"ok": false, "error": a.nonSalvo(err)})
			return
		}
		a.mu.Lock()
		a.prof = n
		a.mu.Unlock()
		a.radio.Profilo(n.Lingua, n.Nominativo)
		runtime.WindowSetTitle(a.ctx, a.titolo())
		var errAuto error
		if o.Auto != autoAttivo() {
			errAuto = impostaAuto(o.Auto)
		}
		a.stato(true)
		if errAuto != nil {
			a.esegui("setupSaved", m{"ok": false, "error": a.tr("Avvio automatico non modificato", "Automatic start not changed", "Pornirea automată nu a fost modificată") + ": " + errAuto.Error()})
			return
		}
		a.esegui("setupSaved", m{"ok": true})
	case "kofi": // pagina "Buy me a Coffee" di IU6CWS (offerta volontaria)
		if err := lancia(Destinazione{Web: "https://ko-fi.com/iu6cws"}, true); err != nil {
			a.avvisa(err.Error(), true)
		}
	case "pin":
		a.fin.Pin = o.On
		runtime.WindowSetAlwaysOnTop(a.ctx, o.On)
		a.stato(true)
	}
}

func (a *App) rilascia(link []string, primo int) {
	a.mu.Lock()
	var posti []int
	for _, k := range append([]int{primo}, serie()...) {
		if dentro(k) && a.arch.slot[k] == nil && (len(posti) == 0 || posti[0] != k) {
			posti = append(posti, k)
		}
	}
	messi := 0
	var errore error
	for _, l := range link {
		if messi == len(posti) {
			break
		}
		if p := crea(l, ""); p != nil {
			if err := a.arch.metti(*p, posti[messi], posti[messi]); err != nil {
				errore = err
			}
			messi++
		}
	}
	a.mu.Unlock()
	a.stato(true)
	n, tot := messi, len(link)
	switch {
	case errore != nil:
		a.avvisa(a.nonSalvo(errore), true)
	case n < tot:
		a.avvisa(a.tr(fmt.Sprintf("Aggiunte %d app su %d", n, tot), fmt.Sprintf("Added %d of %d apps", n, tot), fmt.Sprintf("Adăugate %d din %d aplicații", n, tot)), true)
	case n == 1:
		a.avvisa(a.tr("App aggiunta", "App added", "Aplicație adăugată"), false)
	default:
		a.avvisa(a.tr(fmt.Sprintf("Aggiunte %d app", n), fmt.Sprintf("Added %d apps", n), fmt.Sprintf("Adăugate %d aplicații", n)), false)
	}
}

func serie() []int {
	s := make([]int, massimo)
	for i := range s {
		s[i] = i
	}
	return s
}

func crea(link, nome string) *Pulsante {
	nome = taglia(nome, 40)
	d := risolvi(link)
	switch {
	case d.Web != "":
		if nome == "" {
			nome = nomeDi(d.Web)
		}
		return &Pulsante{nome, d.Web}
	case d.File != "" && esiste(d.File):
		if nome == "" {
			nome = nomeFile(d.File)
		}
		return &Pulsante{nome, d.File}
	}
	return nil
}

func (a *App) apri(i int, davanti bool) {
	a.mu.Lock()
	var p *Pulsante
	if dentro(i) {
		p = a.arch.slot[i]
	}
	a.mu.Unlock()
	if p == nil {
		return
	}
	d := risolvi(p.Link)
	if d.vuota() || (d.File != "" && !esiste(d.File)) {
		a.avvisa(p.Name+": "+a.nonTrovo(), true)
		a.stato(true)
		return
	}
	if davanti && d.File != "" && portaDavanti(processi().di(d.File)) {
		return
	}
	if err := lancia(d, davanti); err != nil {
		a.avvisa(p.Name+": "+err.Error(), true)
	}
	time.Sleep(400 * time.Millisecond)
	a.stato(false)
}

// stato manda i pulsanti alla pagina; se non forzato, solo quando cambia qualcosa.
func (a *App) stato(forza bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	pr := processi()
	firma := ""
	slot := make([]any, massimo)
	for i, p := range a.arch.slot {
		if p == nil {
			firma += "-"
			continue
		}
		d := risolvi(p.Link)
		manca := d.vuota() || (d.File != "" && !esiste(d.File))
		aperta := !manca && len(pr.di(d.File)) > 0
		firma += fmt.Sprint(manca, aperta, ";")
		s := m{"name": p.Name, "link": p.Link, "running": aperta, "missing": manca}
		if d.File != "" && !manca {
			ic, c := a.icone[d.File]
			if !c {
				ic = icona(d.File)
				a.icone[d.File] = ic
			}
			if ic != "" {
				s["icon"] = ic
			}
		}
		slot[i] = s
	}
	if !forza && firma == a.ultimo {
		return
	}
	a.ultimo = firma
	a.esegui("state", m{"slots": slot, "pin": a.fin.Pin, "profilo": a.prof, "auto": autoAttivo(), "conRadio": true})
}
