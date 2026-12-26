package cliente

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"iu6cws/rigctlserver/rete"
)

type Cliente struct {
	file         string
	lingua       string
	nominativo   string
	prima        sync.Once
	mu           sync.Mutex
	cfg          Config
	fase, errore string
	dett         string
	nome, cat    string
	radio        rete.StatoRete
	stop         context.CancelFunc
	finito       chan struct{}
	legame       atomic.Pointer[legame]
}

// legame è un collegamento attivo con una radio del Mac.
type legame struct {
	filo          *rete.Filo
	sess          string
	rx            *rete.Riserva
	livIn, livOut rete.Livello
	tx            atomic.Bool  // il PC sta trasmettendo: ascolto muto, microfono verso la radio
	da            atomic.Int64 // da quando parte l'audio, in ms
	premuto       atomic.Int64 // ultimo rinnovo del tasto PTT, in ms
	mu            sync.Mutex
	voce          bool
}

const (
	attesaRxMs = 80
	codaTx     = 300 * time.Millisecond
	// Con un solo cavo virtuale, all'inizio della trasmissione ci può essere dentro ancora un po'
	// di ricezione: si scarta. WSJT-X comincia a modulare dopo.
	scartoCavo = 120
)

func (c *Cliente) avvia() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stop != nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	c.stop, c.finito = stop, make(chan struct{})
	c.fase, c.errore, c.dett = "collego", "", ""
	go c.giro(ctx, c.cfg, c.finito)
}

func (c *Cliente) ferma() {
	c.mu.Lock()
	stop, f := c.stop, c.finito
	c.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	<-f
	c.mu.Lock()
	c.stop, c.fase, c.errore, c.dett = nil, "spento", "", ""
	c.mu.Unlock()
}

func (c *Cliente) giro(ctx context.Context, cfg Config, fin chan struct{}) {
	defer close(fin)
	for ctx.Err() == nil {
		err := c.unGiro(ctx, cfg)
		if ctx.Err() != nil {
			return
		}
		k, d := "e_mac", ""
		var a erroreAudio
		if errors.As(err, &a) {
			k, d = "e_audio", string(a)
		} else if err != nil && len(err.Error()) > 2 && err.Error()[:2] == "e_" {
			k = err.Error()
		}
		c.mu.Lock()
		c.fase, c.errore, c.dett = "collego", k, d
		c.mu.Unlock()
		pausa := 2 * time.Second
		if k == "e_codice" {
			pausa = 10 * time.Second
		}
		select {
		case <-ctx.Done():
		case <-time.After(pausa):
		}
	}
}

type erroreAudio string

func (e erroreAudio) Error() string { return string(e) }

func (c *Cliente) unGiro(padre context.Context, cfg Config) error {
	ctx, stop := context.WithCancel(padre)
	defer stop()
	mac := indirizzo(cfg.Mac)
	f, l, err := rete.Chiama(mac, cfg.Codice, rete.Richiesta{Tipo: "lista"}, 3*time.Second)
	if err != nil {
		return err
	}
	f.Close()
	var radio *rete.RadioRete
	for i := range l.Radio {
		if l.Radio[i].ID == cfg.Radio {
			radio = &l.Radio[i]
		}
	}
	if radio == nil {
		return errors.New("e_radio")
	}
	pc, _ := os.Hostname()
	if pc == "" {
		pc = "PC"
	}
	x := &legame{sess: rete.Casuale(8), rx: rete.NuovaRiserva(attesaRxMs), voce: cfg.Uso != "digi"}
	f, _, err = rete.Chiama(mac, cfg.Codice, rete.Richiesta{Tipo: "audio", Radio: radio.ID, Sessione: x.sess, PC: pc}, 3*time.Second)
	if err != nil {
		return err
	}
	x.filo = f
	defer f.Close()
	in, out := cfg.VoceIn, cfg.VoceOut
	if !x.voce {
		in, out = cfg.DigiIn, cfg.DigiOut
		if in == "" || out == "" {
			return errors.New("e_cavo")
		}
	}
	coda := make(chan []byte, 40)
	u, err := rete.Suona(out, func(d []byte) {
		if x.tx.Load() {
			clear(d)
			return
		}
		x.rx.Prendi(d)
	})
	if err != nil {
		return erroreAudio(err.Error())
	}
	defer u.Close()
	m, err := rete.Ascolta(in, func(d []byte) {
		x.livIn.Senti(d)
		if !x.tx.Load() || time.Now().UnixMilli() < x.da.Load() {
			return
		}
		select {
		case coda <- append([]byte(nil), d...):
		default:
		}
	})
	if err != nil {
		return erroreAudio(err.Error())
	}
	defer m.Close()

	cat := ""
	if !x.voce {
		ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", radio.Tcp))
		if err != nil {
			return errors.New("e_cat")
		}
		defer ln.Close()
		cat = ln.Addr().String()
		cfg.Mac = mac // porta già trovata
		go x.servi(ctx, ln, cfg, radio.ID)
	}
	c.mu.Lock()
	c.fase, c.errore, c.dett, c.nome, c.cat, c.radio = "attivo", "", "", radio.Nome, cat, rete.StatoRete{}
	c.mu.Unlock()
	c.legame.Store(x)
	defer c.legame.Store(nil)

	go func() {
		defer stop()
		t := time.NewTicker(300 * time.Millisecond)
		defer t.Stop()
		for {
			var err error
			select {
			case <-ctx.Done():
				return
			case d := <-coda:
				err = f.Trama(rete.TAudio, d)
			case <-t.C:
				if x.voce && x.tx.Load() && time.Now().UnixMilli()-x.premuto.Load() > 1200 {
					go x.pttVoce(false) // il pannello non rinnova più il PTT: torna in ricezione
				}
				err = f.Trama(rete.TVivo, nil)
			}
			if err != nil {
				return
			}
		}
	}()
	go func() { <-ctx.Done(); f.Close() }()
	for {
		tipo, d, err := f.LeggiTrama()
		if err != nil {
			return errors.New("e_perso")
		}
		switch tipo {
		case rete.TAudio:
			if x.tx.Load() {
				x.livOut.Azzera()
			} else {
				x.livOut.Senti(d)
				x.rx.Metti(d)
			}
		case rete.TStato:
			var s rete.StatoRete
			if json.Unmarshal(d, &s) == nil {
				c.mu.Lock()
				c.radio = s
				c.mu.Unlock()
			}
		}
	}
}

func (c *Cliente) ptt(su bool) {
	if l := c.legame.Load(); l != nil && l.voce {
		l.premuto.Store(time.Now().UnixMilli())
		l.pttVoce(su)
	}
}

func (x *legame) inizia(scarto int64) {
	x.da.Store(time.Now().UnixMilli() + scarto)
	x.tx.Store(true)
	x.rx.Vuota()
}

func (x *legame) finisci() { x.rx.Vuota(); x.tx.Store(false) }

func (x *legame) pttVoce(su bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if su == x.tx.Load() {
		return
	}
	if su {
		x.inizia(0)
		x.filo.Trama(rete.TPtt, []byte{1})
		return
	}
	time.Sleep(60 * time.Millisecond) // l'ultima sillaba è ancora nel microfono
	x.filo.Trama(rete.TPtt, []byte{0})
	time.Sleep(codaTx)
	x.finisci()
}

// servi fa da rigctld locale: WSJT-X si collega qui, sul PC, e i comandi arrivano al Mac.
func (x *legame) servi(ctx context.Context, ln net.Listener, cfg Config, radio string) {
	for {
		k, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer k.Close()
			f, _, err := rete.Chiama(cfg.Mac, cfg.Codice, rete.Richiesta{Tipo: "cat", Radio: radio, Sessione: x.sess}, 3*time.Second)
			if err != nil {
				return
			}
			defer f.Close()
			fatto := make(chan struct{})
			defer close(fatto)
			go func() {
				select {
				case <-ctx.Done():
				case <-fatto:
				}
				f.Close()
				k.Close()
			}()
			go func() { io.Copy(k, f.R); k.Close() }()
			mio := false
			var dopo *time.Timer
			defer func() {
				if mio {
					x.finisci()
				}
			}()
			r := rete.NuovoFilo(k).R
			for {
				b, err := r.ReadSlice('\n')
				if err != nil {
					return
				}
				su, ok := rete.ComandoPtt(string(b))
				if ok && su && !mio {
					mio = true
					if dopo != nil {
						dopo.Stop()
					}
					x.inizia(scartoCavo)
				}
				if _, err := f.Conn.Write(b); err != nil {
					return
				}
				if ok && !su && mio {
					mio = false
					dopo = time.AfterFunc(codaTx, x.finisci)
				}
			}
		}()
	}
}
