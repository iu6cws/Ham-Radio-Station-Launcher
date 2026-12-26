package rete

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Audio del Mac con AudioQueue e CoreAudio, chiamati senza cgo.

type formato struct {
	rate                                                        float64
	id, flag, bytePacc, framePacc, byteFrame, canali, bit, zero uint32
}

type bufferAQ struct {
	capacita uint32
	dati     unsafe.Pointer
	byte     uint32
	utente   unsafe.Pointer
	pacCap   uint32
	pac      unsafe.Pointer
	pacNum   uint32
}

type proprieta struct{ selettore, ambito, elemento uint32 }

func quattro(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

var (
	unaVolta sync.Once
	errAPI   error

	aqNewInput    func(f *formato, cb, utente, loop, modo uintptr, flag uint32, q *uintptr) int32
	aqNewOutput   func(f *formato, cb, utente, loop, modo uintptr, flag uint32, q *uintptr) int32
	aqAlloc       func(q uintptr, n uint32, b **bufferAQ) int32
	aqEnqueue     func(q uintptr, b *bufferAQ, n uint32, p uintptr) int32
	aqStart       func(q uintptr, t uintptr) int32
	aqStop        func(q uintptr, subito bool) int32
	aqDispose     func(q uintptr, subito bool) int32
	aqSetProperty func(q uintptr, id uint32, v unsafe.Pointer, n uint32) int32
	objSize       func(obj uint32, p *proprieta, nq uint32, q uintptr, n *uint32) int32
	objGet        func(obj uint32, p *proprieta, nq uint32, q uintptr, n *uint32, v unsafe.Pointer) int32
	cfCrea        func(alloc uintptr, s *byte, enc uint32) uintptr
	cfLeggi       func(s uintptr, b *byte, n int, enc uint32) bool
	cfRilascia    func(s uintptr)

	cbIn, cbOut uintptr
	viveMu      sync.Mutex
	vive        = map[uintptr]*coda{}
	prossimo    uintptr
)

const utf8 = 0x08000100

type coda struct {
	q     uintptr
	id    uintptr
	prod  func([]byte) // ingresso: riceve i campioni
	cons  func([]byte) // uscita: li riempie
	ferma bool
	mu    sync.Mutex
}

func carica() error {
	unaVolta.Do(func() {
		apri := func(n string) uintptr {
			h, err := purego.Dlopen("/System/Library/Frameworks/"+n+".framework/"+n, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
			if err != nil && errAPI == nil {
				errAPI = err
			}
			return h
		}
		at, ca, cf := apri("AudioToolbox"), apri("CoreAudio"), apri("CoreFoundation")
		if errAPI != nil {
			return
		}
		purego.RegisterLibFunc(&aqNewInput, at, "AudioQueueNewInput")
		purego.RegisterLibFunc(&aqNewOutput, at, "AudioQueueNewOutput")
		purego.RegisterLibFunc(&aqAlloc, at, "AudioQueueAllocateBuffer")
		purego.RegisterLibFunc(&aqEnqueue, at, "AudioQueueEnqueueBuffer")
		purego.RegisterLibFunc(&aqStart, at, "AudioQueueStart")
		purego.RegisterLibFunc(&aqStop, at, "AudioQueueStop")
		purego.RegisterLibFunc(&aqDispose, at, "AudioQueueDispose")
		purego.RegisterLibFunc(&aqSetProperty, at, "AudioQueueSetProperty")
		purego.RegisterLibFunc(&objSize, ca, "AudioObjectGetPropertyDataSize")
		purego.RegisterLibFunc(&objGet, ca, "AudioObjectGetPropertyData")
		purego.RegisterLibFunc(&cfCrea, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&cfLeggi, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&cfRilascia, cf, "CFRelease")
		cbIn = purego.NewCallback(func(ut, q uintptr, b *bufferAQ, t uintptr, n uint32, d uintptr) {
			c := trova(ut)
			if c == nil {
				return
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.ferma {
				return
			}
			c.prod(unsafe.Slice((*byte)(b.dati), int(b.byte)))
			aqEnqueue(q, b, 0, 0)
		})
		cbOut = purego.NewCallback(func(ut, q uintptr, b *bufferAQ) {
			c := trova(ut)
			if c == nil {
				return
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.ferma {
				return
			}
			b.byte = b.capacita
			c.cons(unsafe.Slice((*byte)(b.dati), int(b.capacita)))
			aqEnqueue(q, b, 0, 0)
		})
	})
	return errAPI
}

func trova(id uintptr) *coda { viveMu.Lock(); defer viveMu.Unlock(); return vive[id] }

func testoCF(s uintptr) string {
	if s == 0 {
		return ""
	}
	defer cfRilascia(s)
	b := make([]byte, 1024)
	if !cfLeggi(s, &b[0], len(b), utf8) {
		return ""
	}
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return ""
}

func stringaDi(obj uint32, sel string) string {
	var s uintptr
	n := uint32(unsafe.Sizeof(s))
	p := proprieta{quattro(sel), quattro("glob"), 0}
	if objGet(obj, &p, 0, 0, &n, unsafe.Pointer(&s)) != 0 {
		return ""
	}
	return testoCF(s)
}

func Schede() ([]Scheda, error) {
	if err := carica(); err != nil {
		return nil, err
	}
	const sistema = 1
	p := proprieta{quattro("dev#"), quattro("glob"), 0}
	var n uint32
	if e := objSize(sistema, &p, 0, 0, &n); e != 0 {
		return nil, fmt.Errorf("elenco audio: %d", e)
	}
	v := []Scheda{}
	if n < 4 {
		return v, nil
	}
	ids := make([]uint32, n/4)
	if e := objGet(sistema, &p, 0, 0, &n, unsafe.Pointer(&ids[0])); e != 0 {
		return nil, fmt.Errorf("elenco audio: %d", e)
	}
	for _, id := range ids[:n/4] {
		flussi := func(ambito string) bool {
			q := proprieta{quattro("stm#"), quattro(ambito), 0}
			var k uint32
			return objSize(id, &q, 0, 0, &k) == 0 && k > 0
		}
		s := Scheda{ID: stringaDi(id, "uid "), Nome: stringaDi(id, "lnam"), Ingresso: flussi("inpt"), Uscita: flussi("outp")}
		if s.ID != "" && (s.Ingresso || s.Uscita) {
			v = append(v, s)
		}
	}
	return v, nil
}

func apriCoda(uid string, ingresso bool, f func([]byte)) (Chiudi, error) {
	if err := carica(); err != nil {
		return nil, err
	}
	fm := formato{rate: Frequenza, id: quattro("lpcm"), flag: 4 | 8, bytePacc: 2, framePacc: 1, byteFrame: 2, canali: 1, bit: 16}
	c := &coda{}
	viveMu.Lock()
	prossimo++
	c.id = prossimo
	vive[c.id] = c
	viveMu.Unlock()
	var e int32
	if ingresso {
		c.prod = f
		e = aqNewInput(&fm, cbIn, c.id, 0, 0, 0, &c.q)
	} else {
		c.cons = f
		e = aqNewOutput(&fm, cbOut, c.id, 0, 0, 0, &c.q)
	}
	if e != 0 {
		c.togli()
		return nil, fmt.Errorf("apertura audio: %d", e)
	}
	b := append([]byte(uid), 0)
	s := cfCrea(0, &b[0], utf8)
	runtime.KeepAlive(b)
	if s == 0 {
		c.Close()
		return nil, errors.New("nome del dispositivo audio non valido")
	}
	e = aqSetProperty(c.q, quattro("aqcd"), unsafe.Pointer(&s), uint32(unsafe.Sizeof(s)))
	cfRilascia(s)
	if e != 0 {
		c.Close()
		return nil, fmt.Errorf("dispositivo audio assente: %d", e)
	}
	for i := 0; i < 4; i++ {
		var a *bufferAQ
		if e = aqAlloc(c.q, Blocco*2, &a); e != 0 {
			c.Close()
			return nil, fmt.Errorf("memoria audio: %d", e)
		}
		if !ingresso {
			a.byte = a.capacita
			clear(unsafe.Slice((*byte)(a.dati), int(a.capacita)))
		}
		if e = aqEnqueue(c.q, a, 0, 0); e != 0 {
			c.Close()
			return nil, fmt.Errorf("coda audio: %d", e)
		}
	}
	if e = aqStart(c.q, 0); e != 0 {
		c.Close()
		return nil, fmt.Errorf("avvio audio: %d", e)
	}
	return c, nil
}

func (c *coda) togli() { viveMu.Lock(); delete(vive, c.id); viveMu.Unlock() }

func (c *coda) Close() {
	c.mu.Lock()
	gia := c.ferma
	c.ferma = true
	c.mu.Unlock()
	if gia {
		return
	}
	aqStop(c.q, true)
	aqDispose(c.q, true)
	c.togli()
}

// Ascolta apre un ingresso audio; Suona un'uscita. Le funzioni ricevono blocchi da 10 ms.
func Ascolta(id string, f func([]byte)) (Chiudi, error) { return apriCoda(id, true, f) }
func Suona(id string, f func([]byte)) (Chiudi, error)   { return apriCoda(id, false, f) }
