package main

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"iu6cws/rigctlserver/rete"
)

func TestIoreg(t *testing.T) {
	albero := `+-o CP2105 Dual USB to UART Bridge Controller@01131000  <class IOUSBHostDevice, id 0x1000, registered>
  | {
  |   "USB Serial Number" = "01AB23"
  | }
  | 
  +-o Enhanced Com Port@0  <class IOUSBHostInterface, id 0x1001, registered>
  | | {
  | | }
  | +-o AppleUSBSLCOM  <class AppleUSBSLCOM, id 0x1002>
  |   +-o IOSerialBSDClient  <class IOSerialBSDClient, id 0x1003>
  |       {
  |         "IOCalloutDevice" = "/dev/cu.usbserial-01AB230"
  |       }
  +-o Standard Com Port@1  <class IOUSBHostInterface, id 0x1004, registered>
    +-o IOSerialBSDClient  <class IOSerialBSDClient, id 0x1005>
        {
          "IOCalloutDevice" = "/dev/cu.usbserial-01AB231"
        }
`
	m := leggiIoreg([]byte(albero))
	if m["/dev/cu.usbserial-01AB230"] != "Enhanced Com Port · CP2105 Dual USB to UART Bridge Controller · 01AB23" {
		t.Fatalf("%q", m)
	}
	if m["/dev/cu.usbserial-01AB231"] != "Standard Com Port · CP2105 Dual USB to UART Bridge Controller · 01AB23" {
		t.Fatalf("%q", m)
	}
}

func TestLsof(t *testing.T) {
	v := leggiLsof([]byte("p12\ncCW\\x20DECODER\nf3\nn127.0.0.1:5000->127.0.0.1:4532\n"))
	if len(v) != 1 || v[0].cmd != "CW DECODER" || v[0].pid != 12 {
		t.Fatal(v)
	}
}

func TestControlla(t *testing.T) {
	if len(configIniziale().Radio) != 0 {
		t.Fatal("la configurazione iniziale deve essere vuota")
	}
	c := []Radio{{ID: "a", Nome: "A", Modello: 1044, Tcp: 4532}, {ID: "b", Nome: "B", Modello: 3073, Tcp: 4534}}
	r := c[1]
	r.Civ = "0x94"
	if e := r.controlla(c); e != "" || r.Civ != "94" {
		t.Fatal(e, r.Civ)
	}
	r.Tcp = 4532
	if e := r.controlla(c); e != "e_tcpdoppia" {
		t.Fatal(e)
	}
}

// Con il vero rigctld e la radio finta di Hamlib: avvio, lettura, caduta e ripartenza, arresto.
func TestServer(t *testing.T) {
	exe, err := exec.LookPath("rigctld")
	if err != nil {
		t.Skip("rigctld non installato")
	}
	a := &App{dir: t.TempDir(), servizi: map[string]*Servizio{}}
	r := Radio{ID: "x", Nome: "Dummy", Modello: 1, Tcp: 4698}
	a.cfg = Config{Rigctld: exe, Radio: []Radio{r}}
	s := &Servizio{app: a, cfg: r}
	a.servizi["x"] = s
	fase := func(f string) int {
		for i := 0; i < 120; i++ {
			s.mu.Lock()
			st := s.st
			s.mu.Unlock()
			if st.Fase == f {
				return st.Pid
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("mai in fase %s: %+v %v", f, s.st, s.log)
		return 0
	}
	s.avvia()
	p1 := fase("attivo")
	if s.st.Freq != 145000000 {
		t.Fatal(s.st.Freq)
	}
	exec.Command("kill", "-9", itoa(p1)).Run()
	fase("attesa")
	if p2 := fase("attivo"); p2 == p1 {
		t.Fatal("non riavviato")
	}
	s.spegni()
	if _, err := apriLinea(4698); err == nil {
		t.Fatal("server ancora vivo")
	}
}

func TestAbbinaAudio(t *testing.T) {
	v := []rete.Scheda{
		{ID: "AppleUSBAudioEngine:Burr-Brown:USB Audio CODEC:31322000:1", Uscita: true},
		{ID: "AppleUSBAudioEngine:Burr-Brown:USB Audio CODEC:31322000:2", Ingresso: true},
		{ID: "AppleUSBAudioEngine:Burr-Brown:USB AUDIO CODEC:1132000:1", Uscita: true},
		{ID: "AppleUSBAudioEngine:Burr-Brown:USB AUDIO CODEC:1132000:2", Ingresso: true},
		{ID: "BuiltInSpeakerDevice", Uscita: true},
	}
	if g := abbinaAudio("31321000", v, true); g != v[1].ID {
		t.Fatal(g)
	}
	if g := abbinaAudio("01131000", v, false); g != v[2].ID {
		t.Fatal(g)
	}
	if g := abbinaAudio("02240000", v, false); g != "" {
		t.Fatal(g)
	}
}

func TestRigctldCheNonParte(t *testing.T) {
	d := t.TempDir()
	rotto, buono := d+"/rotto", d+"/buono"
	os.WriteFile(rotto, []byte("#!/bin/sh\nexit 134\n"), 0o755)
	os.WriteFile(buono, []byte("#!/bin/sh\necho 'rigctld Hamlib 4.7.2'\n"), 0o755)
	if got := trovaRigctld(rotto); got == rotto {
		t.Fatal("scelto un rigctld che non parte")
	}
	if got := trovaRigctld(buono); got != buono {
		t.Fatalf("scelto %q", got)
	}
}
