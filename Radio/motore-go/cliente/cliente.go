// Package cliente: il pannello Radio di Avvio Stazione per Windows. Usa, nella rete di casa, la radio collegata al Mac.
// Voce col microfono e il tasto PTT, oppure WSJT-X con un cavo audio virtuale.
package cliente

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"iu6cws/rigctlserver/rete"
)

//go:embed web/index.html
var web embed.FS

type Config struct {
	Mac     string `json:"mac"`
	Codice  string `json:"codice"`
	Radio   string `json:"radio"`
	Uso     string `json:"uso"` // voce o digi
	VoceIn  string `json:"voceIn"`
	VoceOut string `json:"voceOut"`
	DigiIn  string `json:"digiIn"`
	DigiOut string `json:"digiOut"`
}

// Apri legge le impostazioni. La prima volta prende quelle del vecchio programma Rigctl Client.
func Apri(file, vecchio string) *Cliente {
	c := &Cliente{file: file, lingua: "en", cfg: Config{Uso: "voce"}}
	for _, f := range []string{file, vecchio} {
		if d, err := os.ReadFile(f); err == nil && json.Unmarshal(d, &c.cfg) == nil {
			break
		}
	}
	return c
}

// Profilo passa al pannello la lingua e il nominativo scelti nel Setup di Avvio Stazione.
func (c *Cliente) Profilo(lingua, nominativo string) {
	c.mu.Lock()
	c.lingua, c.nominativo = lingua, nominativo
	c.mu.Unlock()
}

// Radio dice nome e frequenza della radio in uso, per il display del pannello App.
func (c *Cliente) Radio() (nome string, freq int64, tx, attiva bool) {
	if c.legame.Load() == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nome, c.radio.Freq, c.radio.TX, c.radio.Fase == "attivo"
}

// Chiudi scollega la radio; se il Mac non risponde non trattiene la chiusura del programma.
func (c *Cliente) Chiudi() {
	fatto := make(chan struct{})
	go func() { c.ferma(); close(fatto) }()
	select {
	case <-fatto:
	case <-time.After(1500 * time.Millisecond):
	}
}

// entra: alla prima apertura del pannello si collega da solo, se e' gia' configurato.
func (c *Cliente) entra() {
	c.prima.Do(func() {
		c.scegliCavi()
		c.mu.Lock()
		pronto := c.cfg.Mac != "" && c.cfg.Codice != "" && c.cfg.Radio != ""
		c.mu.Unlock()
		if pronto {
			c.avvia()
		}
	})
}

// ---- impostazioni ----

func (c *Cliente) salva() error {
	d, _ := json.MarshalIndent(c.cfg, "", "  ")
	if err := os.MkdirAll(filepath.Dir(c.file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(c.file, d, 0o600)
}

// scegliCavi trova da solo il cavo virtuale VB-CABLE per WSJT-X.
func (c *Cliente) scegliCavi() {
	v, _ := rete.Schede()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range v {
		if c.cfg.DigiIn == "" && s.Ingresso && strings.HasPrefix(s.Nome, "CABLE Output") {
			c.cfg.DigiIn = s.ID
		}
		if c.cfg.DigiOut == "" && s.Uscita && strings.HasPrefix(s.Nome, "CABLE Input") {
			c.cfg.DigiOut = s.ID
		}
	}
}

// Rotte: la pagina e i suoi comandi, sotto /radio/. Le serve la finestra stessa, senza aprire porte di rete.
func (c *Cliente) Rotte() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /radio/pagina", func(w http.ResponseWriter, r *http.Request) {
		c.entra()
		d, _ := web.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(d)
	})
	api := func(p string, f func(d *json.Decoder) (any, error)) {
		m.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			v, err := f(json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)))
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(400)
				v = map[string]string{"errore": err.Error()}
			}
			json.NewEncoder(w).Encode(v)
		})
	}
	ok := map[string]bool{"ok": true}
	api("GET /radio/api/stato", func(*json.Decoder) (any, error) { return c.vista(), nil })
	api("GET /radio/api/schede", func(*json.Decoder) (any, error) { c.scegliCavi(); return rete.Schede() })
	api("GET /radio/api/cerca", func(*json.Decoder) (any, error) { return cerca(), nil })
	api("POST /radio/api/radio", func(d *json.Decoder) (any, error) { // radio disponibili sul Mac
		var n Config
		if d.Decode(&n) != nil {
			return nil, errors.New("e_dati")
		}
		f, a, err := rete.Chiama(indirizzo(n.Mac), n.Codice, rete.Richiesta{Tipo: "lista"}, 3*time.Second)
		if err != nil {
			return nil, err
		}
		f.Close()
		return a.Radio, nil
	})
	api("POST /radio/api/config", func(d *json.Decoder) (any, error) {
		c.mu.Lock()
		n := c.cfg
		c.mu.Unlock()
		if d.Decode(&n) != nil {
			return nil, errors.New("e_dati")
		}
		n.Mac, n.Codice = strings.TrimSpace(n.Mac), strings.TrimSpace(n.Codice)
		if n.Uso != "digi" {
			n.Uso = "voce"
		}
		c.mu.Lock()
		vecchia := c.cfg
		c.cfg = n
		err := c.salva()
		acceso := c.stop != nil
		c.mu.Unlock()
		if acceso && vecchia != n {
			c.ferma()
			c.avvia()
		}
		return ok, err
	})
	api("POST /radio/api/collega", func(*json.Decoder) (any, error) { c.avvia(); return ok, nil })
	api("POST /radio/api/scollega", func(*json.Decoder) (any, error) { c.ferma(); return ok, nil })
	api("POST /radio/api/ptt", func(d *json.Decoder) (any, error) {
		var n struct{ Su bool }
		if d.Decode(&n) != nil {
			return nil, errors.New("e_dati")
		}
		c.ptt(n.Su)
		return ok, nil
	})
	api("POST /radio/api/comando", func(d *json.Decoder) (any, error) {
		var n rete.Comando
		if d.Decode(&n) != nil {
			return nil, errors.New("e_dati")
		}
		if l := c.legame.Load(); l != nil {
			return ok, l.filo.TramaJSON(rete.TComando, n)
		}
		return nil, errors.New("e_mac")
	})
	return m
}

func indirizzo(mac string) string { return rete.Trova(mac, 2*time.Second) }

// cerca prova gli indirizzi della rete di casa e tiene quelli dove risponde Avvio Stazione.
func cerca() []string {
	trovati := []string{}
	var mu sync.Mutex
	var w sync.WaitGroup
	posti := make(chan struct{}, 100)
	a, _ := net.InterfaceAddrs()
	for _, x := range a {
		n, ok := x.(*net.IPNet)
		if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
			continue
		}
		b := n.IP.To4()
		for i := 1; i < 255; i++ {
			ip := fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], i)
			w.Add(1)
			posti <- struct{}{}
			go func() {
				defer func() { <-posti; w.Done() }()
				if rete.Trova(ip, 500*time.Millisecond) != "" {
					mu.Lock()
					trovati = append(trovati, ip)
					mu.Unlock()
				}
			}()
		}
	}
	w.Wait()
	return trovati
}

type vista struct {
	Config Config          `json:"config"`
	Fase   string          `json:"fase"` // spento, collego, attivo
	Errore string          `json:"errore"`
	Dett   string          `json:"dettaglio"`
	Radio  *rete.StatoRete `json:"radio"`
	Nome   string          `json:"nome"`
	Cat    string          `json:"cat"`
	Cavo   bool            `json:"cavo"`
	In     float64         `json:"in"`
	Out    float64         `json:"out"`
	PTT    bool            `json:"ptt"`
	Lingua string          `json:"lingua"`
	Nomin  string          `json:"nominativo"`
}

func (c *Cliente) vista() vista {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := vista{Config: c.cfg, Fase: c.fase, Errore: c.errore, Dett: c.dett, Nome: c.nome, Cat: c.cat,
		Cavo: c.cfg.DigiIn != "" && c.cfg.DigiOut != "", Lingua: c.lingua, Nomin: c.nominativo}
	if v.Fase == "" {
		v.Fase = "spento"
	}
	if l := c.legame.Load(); l != nil {
		s := c.radio
		v.Radio, v.In, v.Out, v.PTT = &s, l.livIn.Valore(), l.livOut.Valore(), l.tx.Load()
	}
	return v
}
