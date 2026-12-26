// Package rete: il dialogo tra Avvio Stazione sul Mac (server) e su Windows (client).
//
// Una sola porta TCP. Il server manda una riga JSON con un numero casuale, il client
// risponde con la firma fatta col codice di collegamento e dice cosa vuole:
//   - "lista": le radio disponibili
//   - "audio": audio nei due sensi, stato della radio e PTT a voce
//   - "cat":   un tubo verso rigctld, per WSJT-X e simili
package rete

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"strconv"
	"sync"
	"time"
)

const (
	Frequenza  = 48000
	Blocco     = 480 // 10 ms, un canale, 16 bit
	Silenzio   = 3 * time.Second
	maxTrama   = 1 << 14
	TAudio     = 1
	TStato     = 2
	TPtt       = 3
	TVivo      = 4
	TComando   = 5
	programma  = "rigctl-server-iu6cws"
	protocollo = 1
)

// Porte su cui il server può ascoltare: usa la prima libera, il client le prova tutte.
var Porte = []int{4540, 45400, 45410, 45420}

type Saluto struct {
	App    string `json:"app"`
	Ver    int    `json:"ver"`
	Numero string `json:"numero"`
}

type Richiesta struct {
	Tipo     string `json:"tipo"`
	Radio    string `json:"radio,omitempty"`
	Sessione string `json:"sessione,omitempty"`
	PC       string `json:"pc,omitempty"`
	Firma    string `json:"firma"`
}

type RadioRete struct {
	ID    string `json:"id"`
	Nome  string `json:"nome"`
	Tcp   int    `json:"tcp"`
	Audio bool   `json:"audio"`
}

type Risposta struct {
	Errore string      `json:"errore,omitempty"`
	Radio  []RadioRete `json:"radio,omitempty"`
}

// StatoRete viaggia dal server al client due volte al secondo.
type StatoRete struct {
	Fase   string   `json:"fase"`
	Freq   int64    `json:"freq"`
	Modo   string   `json:"modo"`
	TX     bool     `json:"tx"`
	Mio    bool     `json:"mio"` // la trasmissione è partita da questo PC
	S      *float64 `json:"s"`
	Po     *float64 `json:"po"`
	Avviso string   `json:"avviso,omitempty"`
}

type Comando struct {
	Freq int64  `json:"freq,omitempty"`
	Modo string `json:"modo,omitempty"`
}

func Casuale(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func Firma(codice, numero string, r Richiesta) string {
	h := hmac.New(sha256.New, []byte(codice))
	io.WriteString(h, numero+"|"+r.Tipo+"|"+r.Radio+"|"+r.Sessione)
	return hex.EncodeToString(h.Sum(nil))
}

func FirmaGiusta(codice, numero string, r Richiesta) bool {
	return hmac.Equal([]byte(Firma(codice, numero, r)), []byte(r.Firma))
}

// Filo è una connessione con lettura bufferizzata e scritture non mescolate.
type Filo struct {
	net.Conn
	R  *bufio.Reader
	mu sync.Mutex
}

func NuovoFilo(c net.Conn) *Filo {
	if t, ok := c.(*net.TCPConn); ok {
		t.SetNoDelay(true)
		t.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: 2 * time.Second, Interval: time.Second, Count: 3})
	}
	return &Filo{Conn: c, R: bufio.NewReaderSize(c, 1<<15)}
}

func (f *Filo) ScriviJSON(v any) error {
	d, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.SetWriteDeadline(time.Now().Add(Silenzio))
	_, err = f.Conn.Write(append(d, '\n'))
	return err
}

func (f *Filo) LeggiJSON(v any) error {
	f.SetReadDeadline(time.Now().Add(Silenzio))
	d, err := f.R.ReadSlice('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(d, v)
}

func (f *Filo) Trama(tipo byte, d []byte) error {
	b := make([]byte, 3+len(d))
	b[0] = tipo
	binary.BigEndian.PutUint16(b[1:], uint16(len(d)))
	copy(b[3:], d)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.SetWriteDeadline(time.Now().Add(Silenzio))
	_, err := f.Conn.Write(b)
	return err
}

func (f *Filo) TramaJSON(tipo byte, v any) error {
	d, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return f.Trama(tipo, d)
}

func (f *Filo) LeggiTrama() (byte, []byte, error) {
	f.SetReadDeadline(time.Now().Add(Silenzio))
	var t [3]byte
	if _, err := io.ReadFull(f.R, t[:]); err != nil {
		return 0, nil, err
	}
	n := int(binary.BigEndian.Uint16(t[1:]))
	if n > maxTrama {
		return 0, nil, errors.New("trama troppo lunga")
	}
	d := make([]byte, n)
	_, err := io.ReadFull(f.R, d)
	return t[0], d, err
}

// Chiama apre una connessione e fa le presentazioni.
func Chiama(indirizzo, codice string, r Richiesta, attesa time.Duration) (*Filo, Risposta, error) {
	if indirizzo == "" {
		return nil, Risposta{}, errors.New("e_mac")
	}
	c, err := net.DialTimeout("tcp", indirizzo, attesa)
	if err != nil {
		return nil, Risposta{}, errors.New("e_mac")
	}
	f := NuovoFilo(c)
	var s Saluto
	if f.LeggiJSON(&s) != nil || s.App != programma {
		c.Close()
		return nil, Risposta{}, errors.New("e_mac")
	}
	if s.Ver != protocollo {
		c.Close()
		return nil, Risposta{}, errors.New("e_versione")
	}
	r.Firma = Firma(codice, s.Numero, r)
	var a Risposta
	if f.ScriviJSON(r) != nil || f.LeggiJSON(&a) != nil {
		c.Close()
		return nil, Risposta{}, errors.New("e_mac")
	}
	if a.Errore != "" {
		c.Close()
		return nil, a, errors.New(a.Errore)
	}
	f.SetDeadline(time.Time{})
	return f, a, nil
}

func NuovoSaluto() Saluto { return Saluto{programma, protocollo, Casuale(16)} }

// EUnServer riconosce Avvio Stazione sul Mac senza conoscerne il codice.
func EUnServer(indirizzo string, attesa time.Duration) bool {
	c, err := net.DialTimeout("tcp", indirizzo, attesa)
	if err != nil {
		return false
	}
	defer c.Close()
	var s Saluto
	f := NuovoFilo(c)
	return f.LeggiJSON(&s) == nil && s.App == programma
}

// Trova cerca su quale porta risponde il server di un computer ("" se non c'è).
func Trova(host string, attesa time.Duration) string {
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	c := make(chan string, len(Porte))
	for _, p := range Porte {
		go func() {
			a := net.JoinHostPort(host, strconv.Itoa(p))
			if !EUnServer(a, attesa) {
				a = ""
			}
			c <- a
		}()
	}
	for range Porte {
		if a := <-c; a != "" {
			return a
		}
	}
	return ""
}

// "T 1", "T VFOA 1", "\set_ptt 1", anche con il prefisso della risposta estesa.
var rePtt = regexp.MustCompile(`^\s*[+;|,]?(?:T|\\set_ptt)\s+(?:\S+\s+)?([0-3])\s*$`)

// ComandoPtt dice se una riga per rigctld accende o spegne la trasmissione.
func ComandoPtt(riga string) (acceso, trovato bool) {
	m := rePtt.FindStringSubmatch(riga)
	if m == nil {
		return false, false
	}
	return m[1] != "0", true
}
