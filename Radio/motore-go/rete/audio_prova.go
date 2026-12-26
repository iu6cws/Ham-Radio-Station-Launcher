//go:build !darwin && !windows

package rete

import (
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Schede finte per provare i programmi senza audio: "tono:1000" genera, "nulla" registra.
// Il ":ppm" finale simula un orologio che corre o rallenta.

func Schede() ([]Scheda, error) {
	return []Scheda{{"tono:1000", "USB Audio CODEC", true, false}, {"nulla:radio:200", "USB Audio CODEC", false, true},
		{"tono:700", "CABLE Output (VB-Audio Virtual ", true, false}, {"nulla:pc:0", "CABLE Input (VB-Audio Virtual C", false, true},
		{"tono:400", "Microfono (Realtek)", true, false}, {"nulla:cassa:0", "Altoparlanti (Realtek)", false, true}}, nil
}

type finta struct {
	f  chan struct{}
	o  sync.Once
	wg sync.WaitGroup
}

func (x *finta) Close() { x.o.Do(func() { close(x.f) }); x.wg.Wait() }

func gira(ppm float64, passo func()) Chiudi {
	x := &finta{f: make(chan struct{})}
	x.wg.Add(1)
	go func() {
		defer x.wg.Done()
		t0, n := time.Now(), 0
		for {
			select {
			case <-x.f:
				return
			case <-time.After(3 * time.Millisecond):
			}
			for float64(n)*0.01/(1+ppm/1e6) < time.Since(t0).Seconds() {
				passo()
				n++
			}
		}
	}()
	return x
}

func Ascolta(id string, f func([]byte)) (Chiudi, error) {
	p := strings.Split(id, ":")
	if p[0] != "tono" {
		return nil, errors.New(id)
	}
	hz, _ := strconv.ParseFloat(p[1], 64)
	fase := 0.0
	return gira(0, func() {
		b := make([]byte, Blocco*2)
		for i := 0; i < Blocco; i++ {
			v := int16(math.Sin(fase) * 12000)
			b[i*2], b[i*2+1] = byte(v), byte(uint16(v)>>8)
			fase += 2 * math.Pi * hz / Frequenza
		}
		f(b)
	}), nil
}

func Suona(id string, f func([]byte)) (Chiudi, error) {
	p := strings.Split(id, ":")
	if p[0] != "nulla" {
		return nil, errors.New(id)
	}
	ppm, _ := strconv.ParseFloat(p[len(p)-1], 64)
	var out *os.File
	if d := os.Getenv("AUDIO_PROVA"); d != "" { // quello che si sentirebbe finisce qui
		out, _ = os.Create(d + "/" + p[1] + ".raw")
	}
	return gira(ppm, func() {
		b := make([]byte, Blocco*2)
		f(b)
		if out != nil {
			out.Write(b)
		}
	}), nil
}
