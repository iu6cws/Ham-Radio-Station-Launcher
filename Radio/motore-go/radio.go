package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Stato è quello che il pannello mostra per una radio.
type Stato struct {
	Fase    string   `json:"fase"` // spento, avvio, attesa, muta, attivo
	Motivo  string   `json:"motivo"`
	Chi     string   `json:"chi"`
	Freq    int64    `json:"freq"`
	Modo    string   `json:"modo"`
	Banda   int      `json:"banda"`
	TX      bool     `json:"tx"`
	S       *float64 `json:"s"`  // dB rispetto a S9
	Po      *float64 `json:"po"` // 0-1 dello strumento
	Client  []string `json:"client"`
	Pid     int      `json:"pid"`
	Comando string   `json:"comando"`
}

type Servizio struct {
	mu     sync.Mutex
	cfg    Radio
	st     Stato
	log    []string
	ferma  context.CancelFunc
	finito chan struct{}
	cmdMu  sync.Mutex
	conn   *linea // collegamento del pannello al rigctld
	app    *App
}

func (s *Servizio) imposta(f func(*Stato)) { s.mu.Lock(); f(&s.st); s.mu.Unlock() }

func (s *Servizio) scrivi(t string) {
	t = strings.TrimRight(t, "\r\n ")
	if strings.TrimSpace(t) == "" {
		return
	}
	s.mu.Lock()
	s.log = append(s.log, time.Now().Format("15:04:05")+"  "+t)
	if n := len(s.log); n > 500 {
		s.log = append([]string(nil), s.log[n-400:]...)
	}
	s.mu.Unlock()
}

func (s *Servizio) acceso() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.ferma != nil }

func (s *Servizio) avvia() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ferma != nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	s.ferma, s.finito = stop, make(chan struct{})
	s.st = Stato{Fase: "avvio"}
	go s.sorveglia(ctx, s.cfg, s.finito)
}

func (s *Servizio) spegni() {
	s.mu.Lock()
	stop, fin := s.ferma, s.finito
	s.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	<-fin
	s.mu.Lock()
	s.ferma = nil
	s.st = Stato{Fase: "spento"}
	s.mu.Unlock()
}

func aspetta(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func argomenti(c Radio) []string {
	a := []string{"-m", strconv.Itoa(c.Modello)}
	if !senzaPorta(c.Modello) {
		a = append(a, "-r", c.Porta)
		if c.Baud > 0 {
			a = append(a, "-s", strconv.Itoa(c.Baud))
		}
		if c.Civ != "" {
			a = append(a, "-c", "0x"+c.Civ)
		}
		if c.LineeOff {
			a = append(a, "-C", "dtr_state=OFF,rts_state=OFF")
		}
	}
	ip := "127.0.0.1"
	if c.Lan {
		ip = "0.0.0.0"
	}
	a = append(a, "-T", ip, "-t", strconv.Itoa(c.Tcp))
	if c.Dettagli {
		a = append(a, "-vvvv")
	} else {
		a = append(a, "-v")
	}
	return a
}

// ostacolo dice perché il server non può partire adesso.
func (s *Servizio) ostacolo(c Radio, exe string) (motivo, chi string) {
	if exe == "" {
		return "no_rigctld", ""
	}
	if !senzaPorta(c.Modello) {
		if c.Porta == "" {
			return "no_porta", ""
		}
		if strings.HasPrefix(c.Porta, "/dev/") {
			if _, err := os.Stat(c.Porta); err != nil {
				return "porta_assente", c.Porta
			}
			if u := chiUsa(c.Porta); u != "" {
				return "porta_usata", u
			}
		}
	}
	if k, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", c.Tcp), 300*time.Millisecond); err == nil {
		k.Close()
		return "tcp_usata", chiAscolta(c.Tcp)
	}
	return "", ""
}

// sorveglia tiene in vita il server: aspetta la porta, avvia rigctld e lo riavvia se cade.
func (s *Servizio) sorveglia(ctx context.Context, c Radio, fin chan struct{}) {
	defer close(fin)
	ultimo := ""
	for ctx.Err() == nil {
		exe := s.app.rigctld()
		if m, chi := s.ostacolo(c, exe); m != "" {
			s.imposta(func(t *Stato) { *t = Stato{Fase: "attesa", Motivo: m, Chi: chi} })
			if m+chi != ultimo {
				s.scrivi("In attesa: " + m + " " + chi)
				ultimo = m + chi
			}
			if !aspetta(ctx, 3*time.Second) {
				return
			}
			continue
		}
		ultimo = ""
		inizio := time.Now()
		s.unGiro(ctx, c, exe)
		if ctx.Err() != nil {
			return
		}
		pausa := 2 * time.Second
		if time.Since(inizio) < 5*time.Second {
			pausa = 5 * time.Second
		}
		if !aspetta(ctx, pausa) {
			return
		}
	}
}

func (s *Servizio) unGiro(ctx context.Context, c Radio, exe string) {
	arg := argomenti(c)
	cmd := exec.Command(exe, arg...)
	r, w, err := os.Pipe()
	if err != nil {
		return
	}
	cmd.Stdout, cmd.Stderr = w, w
	riga := "rigctld " + strings.Join(arg, " ")
	s.scrivi("▶ " + riga)
	if err := cmd.Start(); err != nil {
		w.Close()
		r.Close()
		s.scrivi(err.Error())
		s.imposta(func(t *Stato) { *t = Stato{Fase: "attesa", Motivo: "non_parte", Chi: err.Error()} })
		return
	}
	w.Close()
	s.app.segnaPid()
	go func() {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			s.scrivi(sc.Text())
		}
		r.Close()
	}()
	s.imposta(func(t *Stato) { *t = Stato{Fase: "avvio", Pid: cmd.Process.Pid, Comando: riga} })

	uscito := make(chan error, 1)
	go func() { uscito <- cmd.Wait() }()
	giro, stop := context.WithCancel(ctx)
	letto := make(chan string, 1)
	go func() { letto <- s.leggi(giro, c, cmd.Process.Pid) }()

	morto := false
	select {
	case e := <-uscito:
		morto = true
		testo := "chiuso"
		if e != nil {
			testo = e.Error()
		}
		s.scrivi("■ rigctld " + testo)
		stop()
		<-letto
		s.imposta(func(t *Stato) { *t = Stato{Fase: "attesa", Motivo: "caduto", Chi: testo} })
	case m := <-letto:
		if m != "" {
			s.scrivi("■ riavvio: " + m)
			s.imposta(func(t *Stato) { *t = Stato{Fase: "attesa", Motivo: m} })
		}
	case <-ctx.Done():
		stop()
		<-letto
	}
	stop()
	if s.app.ponte != nil {
		s.app.ponte.chiudiRadio(c.ID) // il PTT del PC si spegne prima di fermare rigctld
	}
	if !morto {
		cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-uscito:
		case <-time.After(1500 * time.Millisecond):
			cmd.Process.Kill()
			<-uscito
		}
		s.scrivi("■ rigctld fermato")
	}
	s.app.segnaPid()
}

// leggi interroga la radio attraverso il server, come farebbe un programma collegato.
// Finisce quando il contesto è chiuso ("") o quando conviene riavviare (motivo).
func (s *Servizio) leggi(ctx context.Context, c Radio, pid int) string {
	defer func() {
		s.cmdMu.Lock()
		if s.conn != nil {
			s.conn.Close()
			s.conn = nil
		}
		s.cmdMu.Unlock()
	}()
	var mutaDa time.Time
	noS, noPo := 0, 0
	seriale := !senzaPorta(c.Modello) && strings.HasPrefix(c.Porta, "/dev/")
	for giro := 0; ; giro++ {
		if giro > 0 && !aspetta(ctx, 700*time.Millisecond) {
			return ""
		}
		if ctx.Err() != nil {
			return ""
		}
		if seriale && giro%3 == 0 {
			if _, err := os.Stat(c.Porta); err != nil {
				return "porta_assente"
			}
		}
		if giro%6 == 1 {
			cl := programmiCollegati(c.Tcp, pid)
			s.imposta(func(t *Stato) { t.Client = cl })
		}
		v, err := s.chiedi(c, `\get_freq`)
		f, e2 := strconv.ParseFloat(v["Frequency"], 64)
		if err != nil || e2 != nil {
			if mutaDa.IsZero() {
				mutaDa = time.Now()
			}
			if time.Since(mutaDa) > 2*time.Second {
				s.imposta(func(t *Stato) {
					t.Fase, t.Motivo, t.S, t.Po, t.TX = "muta", "radio_muta", nil, nil, false
				})
			}
			if time.Since(mutaDa) > 25*time.Second {
				return "radio_muta"
			}
			continue
		}
		mutaDa = time.Time{}
		s.imposta(func(t *Stato) { t.Fase, t.Motivo, t.Chi, t.Freq = "attivo", "", "", int64(f) })
		if giro%2 == 0 {
			if v, err := s.chiedi(c, `\get_mode`); err == nil {
				b, _ := strconv.Atoi(v["Passband"])
				s.imposta(func(t *Stato) { t.Modo, t.Banda = v["Mode"], b })
			}
		}
		tx := false
		if v, err := s.chiedi(c, `\get_ptt`); err == nil {
			tx = v["PTT"] != "" && v["PTT"] != "0"
		}
		s.imposta(func(t *Stato) { t.TX = tx })
		if tx && noPo < 3 {
			if v, err := s.chiedi(c, `\get_level RFPOWER_METER`); err == nil {
				if x, e := strconv.ParseFloat(v[""], 64); e == nil {
					s.imposta(func(t *Stato) { t.Po, t.S = &x, nil })
				}
			} else {
				noPo++
			}
		} else if !tx && noS < 3 {
			if v, err := s.chiedi(c, `\get_level STRENGTH`); err == nil {
				if x, e := strconv.ParseFloat(v[""], 64); e == nil {
					s.imposta(func(t *Stato) { t.S, t.Po = &x, nil })
				}
				noS = 0
			} else {
				noS++
			}
		}
	}
}

// ---- protocollo di rigctld ----

type linea struct {
	net.Conn
	r *bufio.Reader
}

var errRadio = errors.New("la radio ha rifiutato il comando")

func apriLinea(tcp int) (*linea, error) {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", tcp), time.Second)
	if err != nil {
		return nil, err
	}
	return &linea{c, bufio.NewReader(c)}, nil
}

// domanda usa la risposta estesa (+): "Nome: valore" su ogni riga, poi "RPRT n".
// Un valore senza nome finisce sotto la chiave vuota.
func (l *linea) domanda(cmd string, attesa time.Duration) (map[string]string, error) {
	l.SetDeadline(time.Now().Add(attesa))
	if _, err := io.WriteString(l, "+"+cmd+"\n"); err != nil {
		return nil, err
	}
	v := map[string]string{}
	eco := strings.TrimPrefix(strings.Fields(cmd)[0], `\`) + ":"
	for {
		t, err := l.r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		t = strings.TrimSpace(t)
		switch {
		case strings.HasPrefix(t, "RPRT "):
			if t != "RPRT 0" {
				return v, fmt.Errorf("%w (%s)", errRadio, t)
			}
			return v, nil
		case strings.HasPrefix(t, eco):
		default:
			if k, x, ok := strings.Cut(t, ": "); ok {
				v[k] = x
			} else if t != "" {
				v[""] = t
			}
		}
	}
}

func (s *Servizio) chiedi(c Radio, cmd string) (map[string]string, error) {
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	if s.conn == nil {
		l, err := apriLinea(c.Tcp)
		if err != nil {
			return nil, err
		}
		s.conn = l
	}
	v, err := s.conn.domanda(cmd, 8*time.Second)
	if err != nil && !errors.Is(err, errRadio) {
		s.conn.Close() // risposta persa: si riparte da una linea pulita
		s.conn = nil
	}
	return v, err
}

// provaVelocita cerca la velocità giusta: un rigctld di prova per ogni valore, su una porta TCP libera.
func provaVelocita(ctx context.Context, exe string, c Radio) (int, error) {
	velocita := []int{38400, 19200, 115200, 9600, 57600, 4800}
	if c.Baud > 0 {
		velocita = append([]int{c.Baud}, velocita...)
	}
	fatte := map[int]bool{}
	for _, b := range velocita {
		if fatte[b] || ctx.Err() != nil {
			continue
		}
		fatte[b] = true
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
		p := c
		p.Baud, p.Tcp, p.Lan, p.Dettagli = b, ln.Addr().(*net.TCPAddr).Port, false, false
		ln.Close()
		if provaUna(ctx, exe, p) {
			return b, nil
		}
	}
	return 0, ctx.Err()
}

func provaUna(ctx context.Context, exe string, p Radio) bool {
	arg := append(argomenti(p), "-C", "timeout=400,retry=0")
	if p.LineeOff { // rigctld tiene un solo -C
		for i, a := range arg {
			if a == "dtr_state=OFF,rts_state=OFF" {
				arg[i] += ",timeout=400,retry=0"
			}
		}
		arg = arg[:len(arg)-2]
	}
	cmd := exec.Command(exe, arg...)
	if cmd.Start() != nil {
		return false
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	fine := time.Now().Add(9 * time.Second)
	for time.Now().Before(fine) && ctx.Err() == nil {
		l, err := apriLinea(p.Tcp)
		if err != nil {
			time.Sleep(150 * time.Millisecond)
			continue
		}
		v, err := l.domanda(`\get_freq`, time.Until(fine))
		l.Close()
		f, e2 := strconv.ParseFloat(v["Frequency"], 64)
		return err == nil && e2 == nil && f > 10000
	}
	return false
}
