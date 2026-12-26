package rete

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Audio di Windows con waveIn/waveOut: basta per voce e FT8 e funziona con i cavi virtuali.

var (
	winmm    = syscall.NewLazyDLL("winmm.dll")
	pInN     = winmm.NewProc("waveInGetNumDevs")
	pInCaps  = winmm.NewProc("waveInGetDevCapsW")
	pInOpen  = winmm.NewProc("waveInOpen")
	pInPrep  = winmm.NewProc("waveInPrepareHeader")
	pInUnp   = winmm.NewProc("waveInUnprepareHeader")
	pInAdd   = winmm.NewProc("waveInAddBuffer")
	pInStart = winmm.NewProc("waveInStart")
	pInReset = winmm.NewProc("waveInReset")
	pInClose = winmm.NewProc("waveInClose")
	pOutN    = winmm.NewProc("waveOutGetNumDevs")
	pOutCaps = winmm.NewProc("waveOutGetDevCapsW")
	pOutOpen = winmm.NewProc("waveOutOpen")
	pOutPrep = winmm.NewProc("waveOutPrepareHeader")
	pOutUnp  = winmm.NewProc("waveOutUnprepareHeader")
	pOutWr   = winmm.NewProc("waveOutWrite")
	pOutRes  = winmm.NewProc("waveOutReset")
	pOutCl   = winmm.NewProc("waveOutClose")
	pPeriodo = winmm.NewProc("timeBeginPeriod")

	kernel  = syscall.NewLazyDLL("kernel32.dll")
	pEvento = kernel.NewProc("CreateEventW")
)

type waveFormat struct {
	tag, canali uint16
	rate, bps   uint32
	blocco, bit uint16
	extra       uint16
}

type waveHdr struct {
	dati   unsafe.Pointer
	lung   uint32
	regist uint32
	utente uintptr
	flag   uint32
	giri   uint32
	next   uintptr
	ris    uintptr
}

// WAVEINCAPSW e WAVEOUTCAPSW cominciano allo stesso modo: il nome è a 8 byte dall'inizio.
type waveCaps struct {
	mid, pid uint16
	ver      uint32
	nome     [32]uint16
	resto    [64]byte
}

const (
	fatto     = 1
	conEvento = 0x50000
	predef    = ^uintptr(0)
)

func Schede() ([]Scheda, error) {
	v := []Scheda{}
	leggi := func(n, caps *syscall.LazyProc, dim uintptr, in bool) {
		k, _, _ := n.Call()
		for i := uintptr(0); i < k; i++ {
			var c waveCaps
			if r, _, _ := caps.Call(i, uintptr(unsafe.Pointer(&c)), dim); r != 0 {
				continue
			}
			nome := syscall.UTF16ToString(c.nome[:])
			v = append(v, Scheda{ID: nome, Nome: nome, Ingresso: in, Uscita: !in})
		}
	}
	leggi(pInN, pInCaps, 80, true)
	leggi(pOutN, pOutCaps, 84, false)
	return v, nil
}

func numero(id string, in bool) (uintptr, error) {
	if id == "" {
		return predef, nil // quello scelto in Windows
	}
	n, caps, dim := pOutN, pOutCaps, uintptr(84)
	if in {
		n, caps, dim = pInN, pInCaps, 80
	}
	k, _, _ := n.Call()
	for i := uintptr(0); i < k; i++ {
		var c waveCaps
		if r, _, _ := caps.Call(i, uintptr(unsafe.Pointer(&c)), dim); r == 0 && strings.EqualFold(syscall.UTF16ToString(c.nome[:]), id) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%s", id)
}

type onda struct {
	fine chan struct{}
	chi  sync.WaitGroup
	una  sync.Once
}

func (o *onda) Close() { o.una.Do(func() { close(o.fine) }); o.chi.Wait() }

func apriOnda(id string, in bool, f func([]byte)) (Chiudi, error) {
	dev, err := numero(id, in)
	if err != nil {
		return nil, err
	}
	pPeriodo.Call(1)
	ev, _, _ := pEvento.Call(0, 0, 0, 0)
	if ev == 0 {
		return nil, fmt.Errorf("evento")
	}
	wf := waveFormat{tag: 1, canali: 1, rate: Frequenza, bps: Frequenza * 2, blocco: 2, bit: 16}
	apri, prep, unp, manda, res, chiudi := pOutOpen, pOutPrep, pOutUnp, pOutWr, pOutRes, pOutCl
	n := 6 // 60 ms in uscita
	if in {
		apri, prep, unp, manda, res, chiudi = pInOpen, pInPrep, pInUnp, pInAdd, pInReset, pInClose
		n = 10
	}
	var h uintptr
	if r, _, _ := apri.Call(uintptr(unsafe.Pointer(&h)), dev, uintptr(unsafe.Pointer(&wf)), ev, 0, conEvento); r != 0 {
		syscall.CloseHandle(syscall.Handle(ev))
		return nil, fmt.Errorf("%s (%d)", id, r)
	}
	var fermo runtime.Pinner // Windows tiene questi indirizzi: non devono muoversi
	hd := make([]*waveHdr, n)
	buf := make([][]byte, n)
	dim := unsafe.Sizeof(waveHdr{})
	for i := range hd {
		buf[i] = make([]byte, Blocco*2)
		hd[i] = &waveHdr{}
		fermo.Pin(&buf[i][0])
		fermo.Pin(hd[i])
		hd[i].dati, hd[i].lung = unsafe.Pointer(&buf[i][0]), Blocco*2
		prep.Call(h, uintptr(unsafe.Pointer(hd[i])), dim)
		manda.Call(h, uintptr(unsafe.Pointer(hd[i])), dim)
	}
	if in {
		pInStart.Call(h)
	}
	o := &onda{fine: make(chan struct{})}
	o.chi.Add(1)
	go func() {
		defer o.chi.Done()
		defer func() {
			res.Call(h)
			for i := range hd {
				unp.Call(h, uintptr(unsafe.Pointer(hd[i])), dim)
			}
			chiudi.Call(h)
			syscall.CloseHandle(syscall.Handle(ev))
			fermo.Unpin()
		}()
		for i := 0; ; {
			select {
			case <-o.fine:
				return
			default:
			}
			if letto(hd[i])&fatto == 0 {
				syscall.WaitForSingleObject(syscall.Handle(ev), 50)
				continue
			}
			if in {
				f(buf[i][:min(int(hd[i].regist), len(buf[i]))])
			} else {
				f(buf[i])
			}
			if r, _, _ := manda.Call(h, uintptr(unsafe.Pointer(hd[i])), dim); r != 0 {
				time.Sleep(10 * time.Millisecond) // dispositivo staccato: non girare a vuoto
			}
			i = (i + 1) % n
		}
	}()
	return o, nil
}

//go:noinline
func letto(h *waveHdr) uint32 { return *(*uint32)(unsafe.Pointer(&h.flag)) }

func Ascolta(id string, f func([]byte)) (Chiudi, error) { return apriOnda(id, true, f) }
func Suona(id string, f func([]byte)) (Chiudi, error)   { return apriOnda(id, false, f) }
