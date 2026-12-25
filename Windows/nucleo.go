package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const massimo = 12

// Pulsante salvato: stesso formato della versione Mac.
type Pulsante struct {
	Name string `json:"name"`
	Link string `json:"link"`
}

// Destinazione di un link: un file (percorso) oppure un indirizzo con schema.
type Destinazione struct {
	File string
	Web  string
}

func (d Destinazione) vuota() bool { return d.File == "" && d.Web == "" }

var (
	reDisco    = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	reVar      = regexp.MustCompile(`%([^%\s]+)%`)
	reIP       = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`)
	reLocatore = regexp.MustCompile(`(?i)^[A-R]{2}\d{2}([A-X]{2}(\d{2})?)?$`)
	reNonCall  = regexp.MustCompile(`[^A-Z0-9/]`)
)

func esiste(p string) bool { _, err := os.Stat(p); return err == nil }

func risolvi(testo string) Destinazione {
	t := strings.TrimSpace(testo)
	if len(t) > 1 && t[0] == t[len(t)-1] && (t[0] == '"' || t[0] == '\'') {
		t = strings.TrimSpace(t[1 : len(t)-1])
	}
	t = reVar.ReplaceAllStringFunc(t, func(m string) string {
		if v := os.Getenv(m[1 : len(m)-1]); v != "" {
			return v
		}
		return m
	})
	if t == "" {
		return Destinazione{}
	}
	if strings.HasPrefix(strings.ToLower(t), "file://") {
		u, err := url.Parse(strings.ReplaceAll(t, " ", "%20"))
		if err != nil || u.Path == "" {
			return Destinazione{}
		}
		if u.Host != "" {
			t = `\\` + u.Host + u.Path
		} else {
			t = strings.TrimPrefix(u.Path, "/")
		}
		t = strings.ReplaceAll(t, "/", `\`)
	}
	if reDisco.MatchString(t) || strings.HasPrefix(t, `\\`) {
		p := strings.ReplaceAll(t, "/", `\`)
		if len(p) > 3 {
			p = strings.TrimRight(p, `\`)
		}
		return Destinazione{File: p}
	}
	if strings.Contains(t, "://") {
		return indirizzoWeb(t)
	}
	// solo il nome di un programma
	if p := cercaProgramma(t); p != "" {
		return Destinazione{File: p}
	}
	b := strings.ToLower(t)
	if strings.HasSuffix(b, ".exe") || strings.HasSuffix(b, ".lnk") || strings.ContainsAny(t, ` \`) {
		return Destinazione{}
	}
	// indirizzo senza schema: in rete locale http, fuori https
	host := strings.ToLower(t)
	if i := strings.IndexAny(host, "/:?"); i >= 0 {
		host = host[:i]
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || reIP.MatchString(host) {
		return indirizzoWeb("http://" + t)
	}
	if strings.Contains(host, ".") {
		return indirizzoWeb("https://" + t)
	}
	return Destinazione{}
}

func indirizzoWeb(s string) Destinazione {
	u, err := url.Parse(strings.ReplaceAll(s, " ", "%20"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return Destinazione{}
	}
	return Destinazione{Web: u.String()}
}

func nomeFile(p string) string {
	b := p[strings.LastIndexAny(p, `\/`)+1:]
	switch e := strings.ToLower(filepath.Ext(b)); e {
	case ".exe", ".lnk", ".url", ".bat", ".cmd":
		b = b[:len(b)-len(e)]
	}
	return b
}

func nomeDi(testo string) string {
	d := risolvi(testo)
	if d.File != "" {
		return nomeFile(d.File)
	}
	if d.Web != "" {
		if u, err := url.Parse(d.Web); err == nil {
			return strings.TrimPrefix(u.Hostname(), "www.")
		}
	}
	return testo
}

// Archivio dei dodici pulsanti.
type Archivio struct {
	slot [massimo]*Pulsante
	file string
}

func apriArchivio(file string) *Archivio {
	a := &Archivio{file: file}
	d, err := os.ReadFile(file)
	if err != nil {
		return a
	}
	var l []*Pulsante
	if json.Unmarshal(d, &l) != nil {
		// file rovinato: lo tengo da parte invece di sovrascriverlo
		os.Rename(file, strings.TrimSuffix(file, ".json")+".rovinato.json")
		return a
	}
	copy(a.slot[:], l)
	return a
}

func dentro(i int) bool { return i >= 0 && i < massimo }

// metti il pulsante in "a"; se veniva da "da", i due si scambiano.
func (a *Archivio) metti(p Pulsante, da, in int) error {
	if !dentro(da) || !dentro(in) {
		return nil
	}
	a.slot[da] = &p
	a.slot[da], a.slot[in] = a.slot[in], a.slot[da]
	return a.salva()
}

func (a *Archivio) togli(i int) error {
	if !dentro(i) {
		return nil
	}
	a.slot[i] = nil
	return a.salva()
}

func (a *Archivio) salva() error { return scriviJSON(a.file, a.slot) }

func scriviJSON(file string, v any) error {
	d, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err = os.WriteFile(file+".tmp", d, 0o644); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

// Profilo: dati della finestra Setup.
type Profilo struct {
	Lingua     string `json:"lingua"`
	Nominativo string `json:"nominativo"`
	Nome       string `json:"nome"`
	QTH        string `json:"qth"`
	Locatore   string `json:"locatore"`
	Altitudine string `json:"altitudine"`
	Radio      string `json:"radio"`
	Antenne    string `json:"antenne"`
}

func profiloIniziale() Profilo {
	return Profilo{Lingua: linguaSistema(), Nominativo: "IU6CWS", Nome: "Damian", QTH: "Cupello", Locatore: "JN72ib", Altitudine: "330"}
}

func linguaNota(l string) bool { return l == "it" || l == "en" || l == "ro" }

func taglia(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n])
	}
	return s
}

func (p Profilo) pulito() Profilo {
	if !linguaNota(p.Lingua) {
		p.Lingua = "en"
	}
	p.Nominativo = taglia(reNonCall.ReplaceAllString(strings.ToUpper(p.Nominativo), ""), 12)
	if p.Nominativo == "" {
		p.Nominativo = "IU6CWS"
	}
	p.Nome, p.QTH = taglia(p.Nome, 30), taglia(p.QTH, 40)
	p.Radio, p.Antenne = taglia(p.Radio, 40), taglia(p.Antenne, 40)
	p.Locatore = strings.TrimSpace(p.Locatore)
	if reLocatore.MatchString(p.Locatore) {
		p.Locatore = strings.ToUpper(p.Locatore[:2]) + strings.ToLower(p.Locatore[2:])
	} else {
		p.Locatore = ""
	}
	if m, err := strconv.Atoi(strings.TrimSpace(p.Altitudine)); err == nil && m >= -500 && m <= 9000 {
		p.Altitudine = strconv.Itoa(m)
	} else {
		p.Altitudine = ""
	}
	return p
}

// leggiProfilo: i campi che mancano nel file restano ai valori iniziali.
func leggiProfilo(file string) Profilo {
	p := profiloIniziale()
	if d, err := os.ReadFile(file); err == nil {
		if q := p; json.Unmarshal(d, &q) == nil {
			p = q.pulito()
		}
	}
	return p
}
