package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"iu6cws/rigctlserver/rete"
)

//go:embed web/index.html
var web embed.FS

type App struct {
	mu      sync.Mutex
	dir     string
	chiave  string
	cfg     Config
	avviso  string
	servizi map[string]*Servizio
	ponte   *Ponte
	modMu   sync.Mutex
	modPer  string
	modelli []Modello
	hamlib  string
}

func nuovaApp(dir string) *App {
	a := &App{dir: dir, servizi: map[string]*Servizio{}}
	c, err := leggiConfig(dir)
	if err != nil {
		a.avviso = "config"
	}
	c.PC.completa()
	a.cfg = c
	a.ponte = &Ponte{app: a, sess: map[string]*sessione{}}
	for _, r := range c.Radio {
		a.servizi[r.ID] = &Servizio{cfg: r, app: a, st: Stato{Fase: "spento"}}
	}
	return a
}

func (a *App) rigctld() string {
	a.mu.Lock()
	s := a.cfg.Rigctld
	a.mu.Unlock()
	return trovaRigctld(s)
}

func (a *App) elencoModelli() ([]Modello, string) {
	exe := a.rigctld()
	a.modMu.Lock()
	defer a.modMu.Unlock()
	if exe != "" && a.modPer != exe {
		m := leggiModelli(esegui(10*time.Second, exe, "-l"))
		v := reVer.FindString(string(esegui(5*time.Second, exe, "--version")))
		if len(m) > 0 {
			a.modelli, a.hamlib, a.modPer = m, v, exe
		}
	}
	return a.modelli, a.hamlib
}

var reVer = regexp.MustCompile(`Hamlib [0-9][0-9.]*`)

func (a *App) tutti() []*Servizio {
	a.mu.Lock()
	defer a.mu.Unlock()
	var v []*Servizio
	for _, r := range a.cfg.Radio {
		v = append(v, a.servizi[r.ID])
	}
	return v
}

func (a *App) avvioAutomatico() {
	for _, s := range a.tutti() {
		if s.cfg.Auto && (s.cfg.Porta != "" || senzaPorta(s.cfg.Modello)) {
			s.avvia()
		}
	}
}

func (a *App) fermaTutto() {
	var w sync.WaitGroup
	for _, s := range a.tutti() {
		w.Add(1)
		go func(s *Servizio) { defer w.Done(); s.spegni() }(s)
	}
	w.Wait()
	a.segnaPid()
}

// I pid dei server attivi restano su file: se il motore viene ucciso di colpo,
// all'avvio dopo si chiudono solo i rigctld rimasti da questa app.
type pidSalvato struct {
	Pid int `json:"pid"`
	Tcp int `json:"tcp"`
}

func (a *App) filePid() string { return filepath.Join(a.dir, "server-attivi.json") }

func (a *App) segnaPid() {
	v := []pidSalvato{}
	for _, s := range a.tutti() {
		s.mu.Lock()
		if s.st.Pid > 0 {
			v = append(v, pidSalvato{s.st.Pid, s.cfg.Tcp})
		}
		s.mu.Unlock()
	}
	d, _ := json.Marshal(v)
	os.WriteFile(a.filePid(), d, 0o644)
}

func (a *App) chiudiOrfani() {
	d, err := os.ReadFile(a.filePid())
	if err != nil {
		return
	}
	var v []pidSalvato
	json.Unmarshal(d, &v)
	for _, p := range v {
		if p.Pid <= 1 {
			continue
		}
		riga := string(esegui(2*time.Second, comando("ps"), "-o", "command=", "-p", strconv.Itoa(p.Pid)))
		if strings.Contains(riga, "rigctld") && strings.Contains(riga, fmt.Sprintf("-t %d ", p.Tcp)) {
			syscall.Kill(p.Pid, syscall.SIGTERM)
		}
	}
	os.Remove(a.filePid())
}

// ---- pannello ----

type vista struct {
	Radio
	Stato  Stato  `json:"stato"`
	Acceso bool   `json:"acceso"`
	PC     string `json:"pc"`
	PcTX   bool   `json:"pcTx"`
}

func (a *App) rotte(host string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") != a.chiave {
			http.Error(w, "chiave mancante", 403)
			return
		}
		d, _ := web.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(d)
	})
	api := func(p string, f func(r *http.Request) (any, error)) {
		m.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Chiave") != a.chiave || r.Host != host {
				http.Error(w, "vietato", 403)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
			v, err := f(r)
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(map[string]string{"errore": err.Error()})
				return
			}
			json.NewEncoder(w).Encode(v)
		})
	}
	ok := map[string]bool{"ok": true}

	api("GET /api/stato", func(r *http.Request) (any, error) {
		a.mu.Lock()
		c, av := a.cfg, a.avviso
		a.mu.Unlock()
		v := []vista{}
		for _, s := range a.tutti() {
			acc := s.acceso()
			pc, ptx := "", false
			if x := a.ponte.sessioneDi(s.cfg.ID); x != nil {
				pc, ptx = x.pc, x.ptt.Load() != pttNulla
			}
			s.mu.Lock()
			v = append(v, vista{s.cfg, s.st, acc, pc, ptx})
			s.mu.Unlock()
		}
		a.ponte.mu.Lock()
		ep, pp, chi := a.ponte.errore, a.ponte.porta, a.ponte.chi
		a.ponte.mu.Unlock()
		return map[string]any{"pc": c.PC, "pcErrore": ep, "pcPorta": pp, "pcChi": chi, "radio": v, "lingua": c.Lingua, "nominativo": c.Nominativo, "avviso": av, "ip": ipLan(), "versione": versione}, nil
	})
	api("GET /api/programma", func(r *http.Request) (any, error) {
		mod, ver := a.elencoModelli()
		a.mu.Lock()
		scelto := a.cfg.Rigctld
		a.mu.Unlock()
		return map[string]any{"percorso": a.rigctld(), "scelto": scelto, "hamlib": ver, "modelli": mod}, nil
	})
	api("GET /api/porte", func(r *http.Request) (any, error) { return elencoPorte(), nil })
	api("GET /api/log", func(r *http.Request) (any, error) {
		s, err := a.radio(r)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return append([]string{}, s.log...), nil
	})
	api("POST /api/avvia", func(r *http.Request) (any, error) {
		if r.URL.Query().Get("id") == "" {
			for _, s := range a.tutti() {
				s.avvia()
			}
			return ok, nil
		}
		s, err := a.radio(r)
		if err == nil {
			s.avvia()
		}
		return ok, err
	})
	api("POST /api/ferma", func(r *http.Request) (any, error) {
		if r.URL.Query().Get("id") == "" {
			a.fermaTutto()
			return ok, nil
		}
		s, err := a.radio(r)
		if err == nil {
			s.spegni()
		}
		return ok, err
	})
	api("POST /api/radio", func(r *http.Request) (any, error) { // nuova o modificata
		var n Radio
		if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
			return nil, errors.New("e_dati")
		}
		return a.salvaRadio(n)
	})
	api("POST /api/elimina", func(r *http.Request) (any, error) {
		s, err := a.radio(r)
		if err != nil {
			return nil, err
		}
		s.spegni()
		a.mu.Lock()
		defer a.mu.Unlock()
		var v []Radio
		for _, x := range a.cfg.Radio {
			if x.ID != s.cfg.ID {
				v = append(v, x)
			}
		}
		a.cfg.Radio = v
		delete(a.servizi, s.cfg.ID)
		return ok, scriviConfig(a.dir, a.cfg)
	})
	api("POST /api/setup", func(r *http.Request) (any, error) {
		var n struct{ Lingua, Nominativo, Rigctld string }
		if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
			return nil, errors.New("e_dati")
		}
		n.Rigctld = strings.TrimSpace(n.Rigctld)
		if n.Rigctld != "" {
			if s, err := os.Stat(n.Rigctld); err != nil || s.IsDir() || s.Mode()&0o111 == 0 {
				return nil, errors.New("e_rigctld")
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.cfg.Lingua, a.cfg.Nominativo, a.cfg.Rigctld = n.Lingua, strings.ToUpper(strings.TrimSpace(n.Nominativo)), n.Rigctld
		return ok, scriviConfig(a.dir, a.cfg)
	})
	api("POST /api/comando", func(r *http.Request) (any, error) { // solo frequenza e modo: il pannello non trasmette
		var n struct {
			ID, Modo string
			Freq     int64
		}
		if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
			return nil, errors.New("e_dati")
		}
		a.mu.Lock()
		s := a.servizi[n.ID]
		a.mu.Unlock()
		if s == nil {
			return nil, errors.New("e_dati")
		}
		return ok, s.comanda(n.Freq, n.Modo)
	})
	api("GET /api/audio", func(r *http.Request) (any, error) {
		v, err := rete.Schede()
		if err != nil {
			return nil, err
		}
		pos := posizioniUsb()
		type coppia struct {
			In  string `json:"in"`
			Out string `json:"out"`
		}
		sug := map[string]coppia{}
		for _, s := range a.tutti() {
			if p := pos[s.cfg.Porta]; p != "" {
				sug[s.cfg.ID] = coppia{abbinaAudio(p, v, true), abbinaAudio(p, v, false)}
			}
		}
		return map[string]any{"schede": v, "abbinate": sug}, nil
	})
	api("POST /api/pc", func(r *http.Request) (any, error) {
		var n struct {
			Attivo, NuovoCodice bool
			Audio               map[string][2]string
		}
		if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
			return nil, errors.New("e_dati")
		}
		a.mu.Lock()
		a.cfg.PC.Attivo = n.Attivo
		if n.NuovoCodice {
			a.cfg.PC.Codice = nuovoCodice()
		}
		v := append([]Radio(nil), a.cfg.Radio...)
		var cambiate []string
		for i := range v {
			if x, c := n.Audio[v[i].ID]; c && (v[i].AudioIn != x[0] || v[i].AudioOut != x[1]) {
				v[i].AudioIn, v[i].AudioOut = x[0], x[1]
				s := a.servizi[v[i].ID]
				s.mu.Lock()
				s.cfg.AudioIn, s.cfg.AudioOut = x[0], x[1]
				s.mu.Unlock()
				cambiate = append(cambiate, v[i].ID)
			}
		}
		a.cfg.Radio = v
		if n.NuovoCodice {
			for _, x := range v {
				cambiate = append(cambiate, x.ID)
			}
		}
		err := scriviConfig(a.dir, a.cfg)
		a.mu.Unlock()
		for _, id := range cambiate { // il PC si ricollega da solo con le nuove schede
			a.ponte.chiudiRadio(id)
		}
		a.ponte.aggiorna()
		return ok, err
	})
	api("POST /api/prova", func(r *http.Request) (any, error) { // cerca la velocità sulla porta scelta
		var n Radio
		if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
			return nil, errors.New("e_dati")
		}
		if n.Modello <= 0 || !strings.HasPrefix(n.Porta, "/dev/") {
			return nil, errors.New("e_porta")
		}
		if n.Civ != "" && !reCiv.MatchString(n.Civ) {
			return nil, errors.New("e_civ")
		}
		exe := a.rigctld()
		if exe == "" {
			return nil, errors.New("no_rigctld")
		}
		a.mu.Lock()
		s := a.servizi[n.ID]
		a.mu.Unlock()
		if s != nil && s.acceso() { // la porta serve libera: il server riparte dopo la prova
			s.spegni()
			defer s.avvia()
		}
		if chi := chiUsa(n.Porta); chi != "" {
			return map[string]any{"baud": 0, "chi": chi}, nil
		}
		ctx, stop := context.WithTimeout(r.Context(), 60*time.Second)
		defer stop()
		b, _ := provaVelocita(ctx, exe, n)
		return map[string]any{"baud": b}, nil
	})
	return m
}

// comanda cambia frequenza o modo; per la trasmissione c'è solo il PTT del PC.
func (s *Servizio) comanda(freq int64, modo string) error {
	s.mu.Lock()
	c, st := s.cfg, s.st
	s.mu.Unlock()
	if st.Fase != "attivo" {
		return errors.New("e_spento")
	}
	if st.TX {
		return errors.New("e_tx")
	}
	cmd := fmt.Sprintf(`\set_freq %d`, freq)
	if modo != "" {
		if !reModo.MatchString(modo) {
			return errors.New("e_dati")
		}
		cmd = `\set_mode ` + modo + " -1" // -1: lascia la larghezza com'è
	} else if freq < 10000 || freq > 500_000_000_000 {
		return errors.New("e_freq")
	}
	if _, err := s.chiedi(c, cmd); err != nil {
		s.scrivi(cmd + ": " + err.Error())
		return errors.New("e_rifiuto")
	}
	s.imposta(func(t *Stato) {
		if modo != "" {
			t.Modo = modo
		} else {
			t.Freq = freq
		}
	})
	return nil
}

var reModo = regexp.MustCompile(`^[A-Z0-9-]{2,10}$`)

func (a *App) radio(r *http.Request) (*Servizio, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.servizi[r.URL.Query().Get("id")]; s != nil {
		return s, nil
	}
	return nil, errors.New("e_dati")
}

func (a *App) salvaRadio(n Radio) (any, error) {
	a.mu.Lock()
	for _, x := range a.cfg.Radio { // le schede audio si scelgono in "PC in rete"
		if x.ID == n.ID {
			n.AudioIn, n.AudioOut = x.AudioIn, x.AudioOut
		}
	}
	if e := n.controlla(a.cfg.Radio); e != "" {
		a.mu.Unlock()
		return nil, errors.New(e)
	}
	s := a.servizi[n.ID]
	if s == nil && len(a.cfg.Radio) >= maxRadio {
		a.mu.Unlock()
		return nil, errors.New("e_max")
	}
	if s == nil {
		n.ID = "r" + strconv.FormatInt(time.Now().UnixNano(), 36)
		s = &Servizio{app: a, cfg: n, st: Stato{Fase: "spento"}}
		a.servizi[n.ID] = s
		a.cfg.Radio = append(a.cfg.Radio, n)
	} else {
		v := append([]Radio(nil), a.cfg.Radio...)
		for i := range v {
			if v[i].ID == n.ID {
				v[i] = n
			}
		}
		a.cfg.Radio = v
	}
	err := scriviConfig(a.dir, a.cfg)
	a.mu.Unlock()
	acceso := s.acceso()
	s.spegni()
	s.mu.Lock()
	s.cfg = n
	s.mu.Unlock()
	if acceso {
		s.avvia()
	}
	return map[string]string{"id": n.ID}, err
}
