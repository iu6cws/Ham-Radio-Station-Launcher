package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Radio è un profilo: una radio, la sua porta seriale e la porta TCP del server.
type Radio struct {
	ID       string `json:"id"`
	Nome     string `json:"nome"`
	Modello  int    `json:"modello"`
	ModNome  string `json:"modNome"`
	Porta    string `json:"porta"`
	Baud     int    `json:"baud"` // 0 = massimo del modello
	Civ      string `json:"civ"`
	Tcp      int    `json:"tcp"`
	Lan      bool   `json:"lan"`
	Auto     bool   `json:"auto"`
	LineeOff bool   `json:"lineeOff"` // DTR e RTS spenti
	Dettagli bool   `json:"dettagli"`
	AudioIn  string `json:"audioIn"`  // dalla radio, per il PC in rete
	AudioOut string `json:"audioOut"` // verso la radio
}

type Config struct {
	Lingua     string  `json:"lingua"`
	Nominativo string  `json:"nominativo"`
	Rigctld    string  `json:"rigctld"` // percorso scelto a mano, vuoto = automatico
	Radio      []Radio `json:"radio"`
	PC         PC      `json:"pc"`
}

// PC è il collegamento con Rigctl Client per Windows.
type PC struct {
	Attivo bool   `json:"attivo"`
	Codice string `json:"codice"`
}

func (p *PC) completa() {
	if len(p.Codice) != 6 {
		p.Codice = nuovoCodice()
	}
}

func nuovoCodice() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n)
}

func configIniziale() Config {
	return Config{Lingua: "it", Nominativo: "IU6CWS", Radio: []Radio{
		{ID: "r1", Nome: "FTDX101MP", Modello: 1044, ModNome: "Yaesu FTDX-101MP", Baud: 38400, Tcp: 4532, Auto: true},
		{ID: "r2", Nome: "IC-7300", Modello: 3073, ModNome: "Icom IC-7300", Baud: 19200, Tcp: 4534, Auto: true, LineeOff: true},
	}}
}

func leggiConfig(dir string) (Config, error) {
	p := filepath.Join(dir, "config.json")
	d, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return configIniziale(), nil
	}
	if err != nil {
		return configIniziale(), err
	}
	var c Config
	if err := json.Unmarshal(d, &c); err != nil {
		os.Rename(p, p+".rovinato") // non perdere il file: lo si può recuperare a mano
		return configIniziale(), err
	}
	return c, nil
}

func scriviConfig(dir string, c Config) error {
	d, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "config.json.tmp")
	if err := os.WriteFile(tmp, d, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "config.json"))
}

var reCiv = regexp.MustCompile(`^[0-9A-F]{2}$`)

// controlla mette in ordine un profilo e restituisce un codice d'errore, vuoto se va bene.
func (r *Radio) controlla(altre []Radio) string {
	r.Nome = strings.TrimSpace(r.Nome)
	r.Porta = strings.TrimSpace(r.Porta)
	r.Civ = strings.ToUpper(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(r.Civ)), "0x"))
	switch {
	case r.Nome == "":
		return "e_nome"
	case r.Modello <= 0:
		return "e_modello"
	case r.Tcp < 1024 || r.Tcp > 65535:
		return "e_tcp"
	case r.Baud < 0 || r.Baud > 1000000:
		return "e_baud"
	case r.Civ != "" && !reCiv.MatchString(r.Civ):
		return "e_civ"
	case strings.HasPrefix(r.Porta, "-"):
		return "e_porta"
	}
	for _, a := range altre {
		if a.ID == r.ID {
			continue
		}
		if a.Tcp == r.Tcp {
			return "e_tcpdoppia"
		}
		if r.Porta != "" && a.Porta == r.Porta {
			return "e_portadoppia"
		}
	}
	return ""
}

// senzaPorta: il Dummy di Hamlib e i modelli in rete non usano una porta seriale.
func senzaPorta(modello int) bool { return modello == 1 || modello == 6 }

func itoa(n int) string { return strconv.Itoa(n) }
