package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"iu6cws/rigctlserver/rete"
)

// Ponte accoglie Avvio Stazione per Windows: audio, stato, PTT a voce e tubo CAT per WSJT-X.
type Ponte struct {
	app    *App
	mu     sync.Mutex
	ln     net.Listener
	errore string
	porta  int
	chi    string               // chi occupa la porta 4540
	sess   map[string]*sessione // una per radio
	falli  int
	blocco time.Time
}

const (
	riservaMs = 80
	// Il PTT si spegne dopo che l'ultimo audio in viaggio è uscito dalla radio.
	codaTx   = 300 * time.Millisecond
	maxVoce  = 3 * time.Minute
	pttVoce  = 1
	pttCat   = 2
	pttNulla = 0
)

type sessione struct {
	id, pc, avviso string
	s              *Servizio
	filo           *rete.Filo
	ctx            context.Context
	stop           context.CancelFunc
	finita         chan struct{}
	tx             *rete.Riserva
	rx             rete.Livello
	ptt            atomic.Int32 // chi ha acceso la trasmissione da questo PC
	pttMu          sync.Mutex
}

func (p *Ponte) aggiorna() { // apre o chiude la porta secondo le impostazioni
	a := p.app
	a.mu.Lock()
	attivo := a.cfg.PC.Attivo
	a.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ln != nil {
		if attivo {
			return
		}
		p.ln.Close()
		p.ln = nil
		for _, s := range p.sess {
			s.stop()
		}
	}
	p.errore, p.porta, p.chi = "", 0, ""
	if !attivo {
		return
	}
	var ln net.Listener
	for i, n := range rete.Porte {
		var err error
		if ln, err = net.Listen("tcp4", fmt.Sprintf(":%d", n)); err == nil {
			p.porta = n
			break
		}
		if i == 0 {
			p.chi = chiAscolta(n)
		}
	}
	if p.porta == 0 {
		p.errore = "e_portapc"
		return
	}
	p.ln = ln
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(200 * time.Millisecond)
				continue
			}
			go p.accogli(c)
		}
	}()
}

func (p *Ponte) accogli(c net.Conn) {
	defer c.Close()
	h, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	if ip := net.ParseIP(h); ip == nil || !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return // solo rete locale
	}
	f := rete.NuovoFilo(c)
	sal := rete.NuovoSaluto()
	if f.ScriviJSON(sal) != nil {
		return
	}
	var r rete.Richiesta
	if f.LeggiJSON(&r) != nil {
		return
	}
	p.app.mu.Lock()
	codice := p.app.cfg.PC.Codice
	p.app.mu.Unlock()
	p.mu.Lock()
	bloccato := time.Now().Before(p.blocco)
	p.mu.Unlock()
	if bloccato || codice == "" || !rete.FirmaGiusta(codice, sal.Numero, r) {
		p.mu.Lock()
		if p.falli++; !bloccato && p.falli%10 == 0 {
			p.blocco = time.Now().Add(time.Minute)
		}
		p.mu.Unlock()
		time.Sleep(700 * time.Millisecond)
		f.ScriviJSON(rete.Risposta{Errore: "e_codice"})
		return
	}
	p.mu.Lock()
	p.falli = 0
	p.mu.Unlock()
	if r.Tipo == "lista" {
		v := []rete.RadioRete{}
		for _, s := range p.app.tutti() {
			s.mu.Lock()
			v = append(v, rete.RadioRete{ID: s.cfg.ID, Nome: s.cfg.Nome, Tcp: s.cfg.Tcp, Audio: s.cfg.AudioIn != "" && s.cfg.AudioOut != ""})
			s.mu.Unlock()
		}
		f.ScriviJSON(rete.Risposta{Radio: v})
		return
	}
	p.app.mu.Lock()
	s := p.app.servizi[r.Radio]
	p.app.mu.Unlock()
	if s == nil {
		f.ScriviJSON(rete.Risposta{Errore: "e_radio"})
		return
	}
	switch r.Tipo {
	case "audio":
		p.audio(f, r, s)
	case "cat":
		p.cat(f, r, s)
	}
}

func (p *Ponte) sessioneDi(id string) *sessione { p.mu.Lock(); defer p.mu.Unlock(); return p.sess[id] }

// chiudiRadio termina il collegamento del PC, spegnendo prima il suo PTT.
func (p *Ponte) chiudiRadio(id string) {
	if x := p.sessioneDi(id); x != nil {
		x.stop()
		<-x.finita
	}
}

func (p *Ponte) audio(f *rete.Filo, r rete.Richiesta, s *Servizio) {
	id := s.cfg.ID
	if v := p.sessioneDi(id); v != nil {
		if v.pc != r.PC {
			f.ScriviJSON(rete.Risposta{Errore: "e_occupata"})
			return
		}
		p.chiudiRadio(id) // stesso PC che ritorna
	}
	x := &sessione{id: r.Sessione, pc: pulisci(r.PC), s: s, filo: f, finita: make(chan struct{}), tx: rete.NuovaRiserva(riservaMs)}
	x.ctx, x.stop = context.WithCancel(context.Background())
	p.mu.Lock()
	if p.sess[id] != nil || p.ln == nil {
		p.mu.Unlock()
		x.stop()
		f.ScriviJSON(rete.Risposta{Errore: "e_occupata"})
		return
	}
	p.sess[id] = x
	p.mu.Unlock()
	defer func() {
		x.stop()
		x.spegni(false)
		p.mu.Lock()
		delete(p.sess, id)
		p.mu.Unlock()
		close(x.finita)
		s.scrivi("PC scollegato: " + x.pc)
	}()
	if f.ScriviJSON(rete.Risposta{}) != nil {
		return
	}
	s.scrivi("PC collegato: " + x.pc + " " + f.RemoteAddr().String())

	s.mu.Lock()
	in, out := s.cfg.AudioIn, s.cfg.AudioOut
	s.mu.Unlock()
	coda := make(chan []byte, 40) // 400 ms: oltre, si butta il vecchio invece di accumulare ritardo
	if in == "" || out == "" {
		x.avviso = "no_audio"
	} else {
		a, e1 := rete.Ascolta(in, func(d []byte) {
			x.rx.Senti(d)
			b := append([]byte(nil), d...)
			select {
			case coda <- b:
			default:
			}
		})
		if e1 == nil {
			defer a.Close()
		}
		u, e2 := rete.Suona(out, func(d []byte) {
			if x.ptt.Load() == pttNulla {
				clear(d) // fuori dalla trasmissione di questo PC alla radio non arriva nulla
				return
			}
			x.tx.Prendi(d)
		})
		if e2 == nil {
			defer u.Close()
		}
		if e := errors.Join(e1, e2); e != nil {
			x.avviso = "audio_errore"
			s.scrivi("Audio PC: " + strings.ReplaceAll(e.Error(), "\n", "; "))
		}
	}

	go func() { // verso il PC: audio e stato
		defer x.stop()
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		for {
			var err error
			select {
			case <-x.ctx.Done():
				return
			case d := <-coda:
				err = f.Trama(rete.TAudio, d)
			case <-t.C:
				err = f.TramaJSON(rete.TStato, x.stato())
			}
			if err != nil {
				return
			}
		}
	}()
	ordini := make(chan bool, 8)
	go func() { // PTT a voce, fuori dal ciclo di lettura perché aspetta la radio
		var scade <-chan time.Time
		for {
			select {
			case <-x.ctx.Done():
				return
			case su := <-ordini:
				if su {
					x.accendi()
					scade = time.After(maxVoce)
				} else {
					x.spegni(true)
					scade = nil
				}
			case <-scade:
				s.scrivi("PTT dal PC fermato dopo 3 minuti")
				x.spegni(true)
				scade = nil
			}
		}
	}()
	go func() { <-x.ctx.Done(); f.SetReadDeadline(time.Now()) }()
	for {
		tipo, d, err := f.LeggiTrama()
		if err != nil || x.ctx.Err() != nil {
			return
		}
		switch tipo {
		case rete.TAudio:
			if x.ptt.Load() != pttNulla {
				x.tx.Metti(d)
			}
		case rete.TPtt:
			select {
			case ordini <- len(d) > 0 && d[0] == 1:
			default:
			}
		case rete.TComando:
			var c rete.Comando
			if json.Unmarshal(d, &c) == nil {
				go func() {
					if e := s.comanda(c.Freq, c.Modo); e != nil {
						s.scrivi("Comando dal PC: " + e.Error())
					}
				}()
			}
		}
	}
}

func pulisci(t string) string {
	t = strings.Map(func(r rune) rune {
		if r < 32 {
			return -1
		}
		return r
	}, t)
	if v := []rune(t); len(v) > 32 {
		t = string(v[:32])
	}
	return t
}

func (x *sessione) stato() rete.StatoRete {
	x.s.mu.Lock()
	t := x.s.st
	x.s.mu.Unlock()
	av := x.avviso
	if av == "" && x.rx.Muto() {
		av = "audio_muto"
	}
	return rete.StatoRete{Fase: t.Fase, Freq: t.Freq, Modo: t.Modo, TX: t.TX, Mio: x.ptt.Load() != pttNulla, S: t.S, Po: t.Po, Avviso: av}
}

// accendi manda in trasmissione per la voce, solo se la radio è libera.
func (x *sessione) accendi() {
	x.pttMu.Lock()
	defer x.pttMu.Unlock()
	x.s.mu.Lock()
	c, st := x.s.cfg, x.s.st
	x.s.mu.Unlock()
	if x.ptt.Load() != pttNulla || st.Fase != "attivo" || st.TX || x.avviso != "" {
		return
	}
	x.tx.Vuota()
	x.ptt.Store(pttVoce)
	if _, err := x.s.chiedi(c, `\set_ptt 1`); err != nil {
		x.s.scrivi("PTT dal PC: " + err.Error())
		x.ptt.Store(pttNulla)
		x.s.pttSicuro(c)
		return
	}
	x.s.imposta(func(t *Stato) { t.TX = true })
}

func (x *sessione) spegni(conCoda bool) {
	x.pttMu.Lock()
	defer x.pttMu.Unlock()
	if x.ptt.Load() == pttNulla {
		return
	}
	if conCoda {
		time.Sleep(codaTx)
	}
	x.s.mu.Lock()
	c := x.s.cfg
	x.s.mu.Unlock()
	x.s.pttSicuro(c)
	x.ptt.Store(pttNulla)
	x.s.imposta(func(t *Stato) { t.TX = false })
}

// pttSicuro torna in ricezione usando una linea nuova, e insiste finché la radio conferma.
func (s *Servizio) pttSicuro(c Radio) {
	for i := 0; i < 5; i++ {
		l, err := apriLinea(c.Tcp)
		if err == nil {
			_, err = l.domanda(`\set_ptt 0`, 3*time.Second)
			l.Close()
			if err == nil {
				return
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	s.scrivi("ATTENZIONE: la radio non ha confermato il ritorno in ricezione")
}

// cat unisce un programma del PC (WSJT-X) a rigctld e segue i suoi comandi PTT.
func (p *Ponte) cat(f *rete.Filo, r rete.Richiesta, s *Servizio) {
	x := p.sessioneDi(s.cfg.ID)
	if x == nil || x.id != r.Sessione {
		f.ScriviJSON(rete.Risposta{Errore: "e_sessione"})
		return
	}
	s.mu.Lock()
	c := s.cfg
	s.mu.Unlock()
	k, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(c.Tcp), time.Second)
	if err != nil {
		f.ScriviJSON(rete.Risposta{Errore: "e_spento"})
		return
	}
	defer k.Close()
	if f.ScriviJSON(rete.Risposta{}) != nil {
		return
	}
	f.SetDeadline(time.Time{})
	go func() { <-x.ctx.Done(); f.Close(); k.Close() }()
	go func() { io.Copy(f.Conn, k); f.Close(); k.Close() }()
	mio := false
	defer func() {
		if mio {
			x.spegni(false) // WSJT-X chiuso o rete caduta mentre trasmetteva
		}
	}()
	for {
		b, err := f.R.ReadSlice('\n')
		if err != nil {
			return
		}
		if su, ok := rete.ComandoPtt(string(b)); ok {
			if su && x.ptt.CompareAndSwap(pttNulla, pttCat) {
				x.tx.Vuota()
				mio = true
			} else if !su && mio {
				time.Sleep(codaTx)
				if _, err := k.Write(b); err != nil {
					return
				}
				x.ptt.CompareAndSwap(pttCat, pttNulla)
				mio = false
				continue
			}
		}
		if _, err := k.Write(b); err != nil {
			return
		}
	}
}

// ---- abbinamento tra porta seriale e scheda audio della stessa radio ----

// La posizione USB della porta e quella nell'UID audio ("...:USB Audio CODEC:31322000:2")
// hanno lo stesso inizio, perché stanno nello stesso hub dentro la radio.
func abbinaAudio(pos string, sk []rete.Scheda, ingresso bool) string {
	pulita := func(h string) string { return strings.TrimRight(strings.TrimLeft(strings.ToLower(h), "0"), "0") }
	a := pulita(pos)
	meglio, uid, pari := 0, "", false
	for _, k := range sk {
		if (ingresso && !k.Ingresso) || (!ingresso && !k.Uscita) {
			continue
		}
		for _, pz := range strings.Split(k.ID, ":") {
			if _, err := strconv.ParseUint(pz, 16, 32); err != nil || len(pz) < 5 {
				continue
			}
			b, n := pulita(pz), 0
			for n < len(a) && n < len(b) && a[n] == b[n] {
				n++
			}
			if n > meglio {
				meglio, uid, pari = n, k.ID, false
			} else if n == meglio && k.ID != uid {
				pari = true
			}
		}
	}
	if meglio < 3 || pari || meglio < len(a)-1 {
		return ""
	}
	return uid
}
