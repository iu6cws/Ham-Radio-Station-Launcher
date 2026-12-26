// Rigctl Client IU6CWS: usa da Windows, nella rete di casa, la radio collegata al Mac.
// Voce col microfono e il tasto PTT, oppure WSJT-X con un cavo audio virtuale.
package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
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

const versione = "1.1.1"

//go:embed web/index.html
var web embed.FS

type Config struct {
	Lingua  string `json:"lingua"`
	Mac     string `json:"mac"`
	Codice  string `json:"codice"`
	Radio   string `json:"radio"`
	Uso     string `json:"uso"` // voce o digi
	VoceIn  string `json:"voceIn"`
	VoceOut string `json:"voceOut"`
	DigiIn  string `json:"digiIn"`
	DigiOut string `json:"digiOut"`
}

func fileConfig() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "Rigctl Client IU6CWS", "config.json")
}

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "indirizzo del pannello")
	file := flag.String("config", fileConfig(), "file delle impostazioni")
	solo := flag.Bool("senza-finestra", false, "solo il pannello web")
	flag.Parse()
	c := &Cliente{file: *file, cfg: Config{Lingua: "it", Uso: "voce"}, chiave: rete.Casuale(16)}
	if d, err := os.ReadFile(*file); err == nil {
		json.Unmarshal(d, &c.cfg)
	}
	c.scegliCavi()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		avviso("Rigctl Client IU6CWS", err.Error())
		os.Exit(1)
	}
	go (&http.Server{Handler: c.rotte(ln.Addr().String()), ReadHeaderTimeout: 5 * time.Second}).Serve(ln)
	url := fmt.Sprintf("http://%s/?t=%s", ln.Addr(), c.chiave)
	if c.cfg.Mac != "" && c.cfg.Codice != "" && c.cfg.Radio != "" {
		c.avvia()
	}
	if *solo {
		fmt.Println("READY " + url)
		select {}
	}
	if !finestra("Rigctl Client IU6CWS", url, filepath.Dir(*file)) { // senza WebView2 si usa il browser
		apriBrowser(url)
		c.visto.Store(time.Now().Add(20 * time.Second).Unix())
		for time.Now().Unix()-c.visto.Load() < 10 {
			time.Sleep(time.Second)
		}
	}
	c.ferma()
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

func (c *Cliente) rotte(host string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") != c.chiave {
			http.Error(w, "chiave mancante", 403)
			return
		}
		d, _ := web.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(d)
	})
	api := func(p string, f func(d *json.Decoder) (any, error)) {
		m.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Chiave") != c.chiave || r.Host != host {
				http.Error(w, "vietato", 403)
				return
			}
			c.visto.Store(time.Now().Unix())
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
	api("GET /api/stato", func(*json.Decoder) (any, error) { return c.vista(), nil })
	api("GET /api/schede", func(*json.Decoder) (any, error) { c.scegliCavi(); return rete.Schede() })
	api("GET /api/cerca", func(*json.Decoder) (any, error) { return cerca(), nil })
	api("POST /api/radio", func(d *json.Decoder) (any, error) { // radio disponibili sul Mac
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
	api("POST /api/config", func(d *json.Decoder) (any, error) {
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
		vecchia.Lingua = n.Lingua
		if acceso && vecchia != n {
			c.ferma()
			c.avvia()
		}
		return ok, err
	})
	api("POST /api/collega", func(*json.Decoder) (any, error) { c.avvia(); return ok, nil })
	api("POST /api/scollega", func(*json.Decoder) (any, error) { c.ferma(); return ok, nil })
	api("POST /api/ptt", func(d *json.Decoder) (any, error) {
		var n struct{ Su bool }
		if d.Decode(&n) != nil {
			return nil, errors.New("e_dati")
		}
		c.ptt(n.Su)
		return ok, nil
	})
	api("POST /api/comando", func(d *json.Decoder) (any, error) {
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

// cerca prova gli indirizzi della rete di casa e tiene quelli dove risponde Rigctl Server.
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
	Config   Config          `json:"config"`
	Fase     string          `json:"fase"` // spento, collego, attivo
	Errore   string          `json:"errore"`
	Dett     string          `json:"dettaglio"`
	Radio    *rete.StatoRete `json:"radio"`
	Nome     string          `json:"nome"`
	Cat      string          `json:"cat"`
	Cavo     bool            `json:"cavo"`
	In       float64         `json:"in"`
	Out      float64         `json:"out"`
	PTT      bool            `json:"ptt"`
	Versione string          `json:"versione"`
}

func (c *Cliente) vista() vista {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := vista{Config: c.cfg, Fase: c.fase, Errore: c.errore, Dett: c.dett, Nome: c.nome, Cat: c.cat,
		Cavo: c.cfg.DigiIn != "" && c.cfg.DigiOut != "", Versione: versione}
	if v.Fase == "" {
		v.Fase = "spento"
	}
	if l := c.legame.Load(); l != nil {
		s := c.radio
		v.Radio, v.In, v.Out, v.PTT = &s, l.livIn.Valore(), l.livOut.Valore(), l.tx.Load()
	}
	return v
}
