package rete

import (
	"math"
	"sync"
)

// Riserva è il serbatoio tra chi produce audio e chi lo suona. Assorbe i ritardi della rete
// e la piccola differenza di velocità tra le due schede audio, cambiando il passo di lettura
// di pochi decimillesimi: per la voce e per l'FT8 non si nota.
type Riserva struct {
	mu     sync.Mutex
	b      []float32
	pos    float64 // posizione di lettura in b
	livA   int     // campioni di riserva desiderati
	media  float64 // riserva media, per regolare il passo
	piena  bool    // riserva raggiunta: si può suonare
	vuoti  int
	livPic float32
}

func NuovaRiserva(ms int) *Riserva { return &Riserva{livA: ms * Frequenza / 1000} }

func (r *Riserva) dentro() float64 { return float64(len(r.b)) - r.pos }

func (r *Riserva) Vuota() {
	r.mu.Lock()
	r.b, r.pos, r.piena, r.livPic = r.b[:0], 0, false, 0
	r.mu.Unlock()
}

func (r *Riserva) Vuoti() int { r.mu.Lock(); defer r.mu.Unlock(); return r.vuoti }

// Metti aggiunge campioni a 16 bit little endian.
func (r *Riserva) Metti(d []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n := int(r.pos); n > 0 { // toglie il già suonato, lasciandone uno per l'interpolazione
		n--
		r.b = r.b[:copy(r.b, r.b[n:])]
		r.pos -= float64(n)
	}
	for i := 0; i+1 < len(d); i += 2 {
		x := float32(int16(uint16(d[i])|uint16(d[i+1])<<8)) / 32768
		r.b = append(r.b, x)
	}
	if max := r.livA + Frequenza*2/5; int(r.dentro()) > max { // oltre 400 ms di troppo: recupera
		r.pos = float64(len(r.b) - r.livA)
		r.media = float64(r.livA)
	}
}

// Prendi riempie d; se la riserva è finita suona silenzio finché non si è riformata.
func (r *Riserva) Prendi(d []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(d) / 2
	if !r.piena {
		if int(r.dentro()) < r.livA+n {
			clear(d)
			return
		}
		r.piena, r.media = true, r.dentro()
	}
	r.media += (r.dentro() - r.media) * 0.01
	passo := 1 + math.Max(-0.002, math.Min(0.002, (r.media-float64(r.livA+n))/float64(Frequenza)*0.05))
	for i := 0; i < n; i++ {
		k := int(r.pos)
		if k+1 >= len(r.b) {
			clear(d[i*2:])
			r.piena = false
			r.vuoti++
			return
		}
		f := float32(r.pos - float64(k))
		x := r.b[k] + (r.b[k+1]-r.b[k])*f
		v := int16(math.Max(-32768, math.Min(32767, math.Round(float64(x)*32768))))
		d[i*2], d[i*2+1] = byte(v), byte(uint16(v)>>8)
		r.pos += passo
	}
}

// Livello è un misuratore di picco con discesa morbida, da 0 a 1.
type Livello struct {
	mu sync.Mutex
	v  float64
	z  int // campioni consecutivi esattamente a zero
}

func (l *Livello) Senti(d []byte) {
	var p float64
	for i := 0; i+1 < len(d); i += 2 {
		if x := math.Abs(float64(int16(uint16(d[i])|uint16(d[i+1])<<8))) / 32768; x > p {
			p = x
		}
	}
	l.mu.Lock()
	if p == 0 {
		l.z += len(d) / 2
	} else {
		l.z = 0
	}
	l.v = math.Max(p, l.v*0.93)
	l.mu.Unlock()
}

func (l *Livello) Valore() float64 { l.mu.Lock(); defer l.mu.Unlock(); return l.v }

// Muto è vero se arriva solo silenzio digitale da più di tre secondi.
func (l *Livello) Muto() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.z > 3*Frequenza }
func (l *Livello) Azzera()    { l.mu.Lock(); l.v, l.z = 0, 0; l.mu.Unlock() }

// Scheda è un dispositivo audio del computer.
type Scheda struct {
	ID       string `json:"id"`
	Nome     string `json:"nome"`
	Ingresso bool   `json:"ingresso"`
	Uscita   bool   `json:"uscita"`
}

type Chiudi interface{ Close() }
