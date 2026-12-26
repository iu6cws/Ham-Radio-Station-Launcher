package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func esegui(d time.Duration, nome string, arg ...string) []byte {
	ctx, stop := context.WithTimeout(context.Background(), d)
	defer stop()
	out, _ := exec.CommandContext(ctx, nome, arg...).Output()
	return out
}

func comando(nome string) string {
	for _, d := range []string{"/usr/sbin/", "/usr/bin/", "/bin/"} {
		if _, err := os.Stat(d + nome); err == nil {
			return d + nome
		}
	}
	return nome
}

// ---- rigctld ----

// funziona dice se quel rigctld si avvia davvero: quello incluso nell'app vuole macOS 14.4, e altrove si passa al successivo.
// La risposta buona si ricorda finche' il file non cambia, quella cattiva per un minuto.
var provati sync.Map

type esito struct {
	ok     bool
	quando time.Time
}

func funziona(p string, s os.FileInfo) bool {
	k := fmt.Sprint(p, s.Size(), s.ModTime().UnixNano())
	if v, ok := provati.Load(k); ok && (v.(esito).ok || time.Since(v.(esito).quando) < time.Minute) {
		return v.(esito).ok
	}
	e := esito{reVer.Match(esegui(15*time.Second, p, "--version")), time.Now()}
	provati.Store(k, e)
	return e.ok
}

func trovaRigctld(scelto string) string {
	var c []string
	if scelto != "" {
		c = append(c, scelto)
	}
	if exe, err := os.Executable(); err == nil {
		c = append(c, filepath.Join(filepath.Dir(exe), "rigctld"))
	}
	c = append(c, "/opt/homebrew/bin/rigctld", "/usr/local/bin/rigctld", "/opt/local/bin/rigctld",
		"/Applications/wsjtx.app/Contents/MacOS/rigctld-wsjtx",
		"/Applications/WSJT-X.app/Contents/MacOS/rigctld-wsjtx",
		"/Applications/jtdx.app/Contents/MacOS/rigctld-jtdx")
	if h, err := os.UserHomeDir(); err == nil {
		c = append(c, h+"/Applications/wsjtx.app/Contents/MacOS/rigctld-wsjtx")
	}
	for _, p := range c {
		if s, err := os.Stat(p); err == nil && !s.IsDir() && s.Mode()&0o111 != 0 && funziona(p, s) {
			return p
		}
	}
	if p, err := exec.LookPath("rigctld"); err == nil {
		return p
	}
	return ""
}

type Modello struct {
	N    int    `json:"n"`
	Nome string `json:"nome"`
}

// "  1044  Yaesu                  FTDX-101MP              20230328.8      Stable ..."
var reSpazi = regexp.MustCompile(`\s{2,}`)

func leggiModelli(out []byte) []Modello {
	var m []Modello
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		f := reSpazi.Split(strings.TrimSpace(sc.Text()), -1)
		if len(f) < 3 {
			continue
		}
		n, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		m = append(m, Modello{n, f[1] + " " + f[2]})
	}
	sort.Slice(m, func(i, j int) bool { return strings.ToLower(m[i].Nome) < strings.ToLower(m[j].Nome) })
	return m
}

// ---- porte seriali ----

type Porta struct {
	Dev  string `json:"dev"`
	Nome string `json:"nome"` // descrizione USB, se il Mac la conosce
	Usa  string `json:"usa"`  // app che la tiene aperta
}

func elencoPorte() []Porta {
	var dev []string
	for _, g := range []string{"/dev/cu.*", "/dev/ttyUSB*", "/dev/ttyACM*"} {
		v, _ := filepath.Glob(g)
		dev = append(dev, v...)
	}
	nomi := leggiIoreg(esegui(4*time.Second, comando("ioreg"), "-l", "-w0", "-r", "-c", "IOUSBHostDevice"))
	p := []Porta{}
	for _, d := range dev {
		b := strings.ToLower(filepath.Base(d))
		if strings.Contains(b, "bluetooth") || strings.Contains(b, "debug-console") || strings.Contains(b, "wlan-debug") {
			continue
		}
		p = append(p, Porta{Dev: d, Nome: nomi[d], Usa: chiUsa(d)})
	}
	return p
}

var (
	reNodo = regexp.MustCompile(`^([\s|]*)\+-o (.*?)(?:@([0-9a-fA-F,]+))?\s+<class (\w+)`)
	reProp = regexp.MustCompile(`"(USB Serial Number|kUSBSerialNumberString|IOCalloutDevice)" = "([^"]*)"`)
)

// leggiIoreg abbina ogni /dev/cu.* al nome del dispositivo USB e dell'interfaccia
// (per esempio "CP2105 ... / Enhanced Com Port"), seguendo il rientro dell'albero.
func leggiIoreg(out []byte) map[string]string { n, _ := leggiAlbero(out); return n }

func posizioniUsb() map[string]string {
	_, p := leggiAlbero(esegui(4*time.Second, comando("ioreg"), "-l", "-w0", "-r", "-c", "IOUSBHostDevice"))
	return p
}

// leggiAlbero restituisce anche la posizione USB di ogni porta.
func leggiAlbero(out []byte) (map[string]string, map[string]string) {
	type nodo struct {
		rientro                   int
		nome, classe, serial, pos string
	}
	var pila []nodo
	r, posizioni := map[string]string{}, map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		l := sc.Text()
		if m := reNodo.FindStringSubmatch(l); m != nil {
			n := nodo{rientro: len(m[1]), nome: strings.TrimSpace(m[2]), pos: m[3], classe: m[4]}
			for len(pila) > 0 && pila[len(pila)-1].rientro >= n.rientro {
				pila = pila[:len(pila)-1]
			}
			pila = append(pila, n)
			continue
		}
		m := reProp.FindStringSubmatch(l)
		if m == nil || len(pila) == 0 {
			continue
		}
		if m[1] != "IOCalloutDevice" {
			pila[len(pila)-1].serial = m[2]
			continue
		}
		var dev, itf, ser, pos string
		for _, n := range pila {
			switch n.classe {
			case "IOUSBHostDevice", "IOUSBDevice":
				dev, ser, itf, pos = n.nome, n.serial, "", n.pos
			case "IOUSBHostInterface", "IOUSBInterface":
				itf = n.nome
			}
		}
		var parti []string
		for _, s := range []string{itf, dev, ser} {
			if s != "" && s != "IOUSBHostInterface" && s != "IOUSBHostDevice" && (len(parti) == 0 || parti[len(parti)-1] != s) {
				parti = append(parti, s)
			}
		}
		r[m[2]] = strings.Join(parti, " · ")
		posizioni[m[2]] = pos
	}
	return r, posizioni
}

// ---- lsof ----

type fileAperto struct {
	pid  int
	cmd  string
	nome string
}

var reEsc = regexp.MustCompile(`\\x([0-9a-fA-F]{2})`)

func leggiLsof(out []byte) []fileAperto {
	var v []fileAperto
	pid, cmd := 0, ""
	for _, l := range strings.Split(string(out), "\n") {
		if l == "" {
			continue
		}
		switch l[0] {
		case 'p':
			pid, _ = strconv.Atoi(l[1:])
		case 'c':
			cmd = reEsc.ReplaceAllStringFunc(l[1:], func(s string) string {
				n, _ := strconv.ParseUint(s[2:], 16, 8)
				return string([]byte{byte(n)})
			})
		case 'n':
			v = append(v, fileAperto{pid, cmd, l[1:]})
		}
	}
	return v
}

func lsof(arg ...string) []fileAperto {
	return leggiLsof(esegui(4*time.Second, comando("lsof"), append([]string{"-nP", "+c", "0", "-F", "pcn"}, arg...)...))
}

// chiUsa dice quale altro programma tiene aperta una porta seriale (cu.* o la gemella tty.*).
func chiUsa(dev string) string {
	arg := []string{dev}
	if g := strings.Replace(dev, "/dev/cu.", "/dev/tty.", 1); g != dev {
		if _, err := os.Stat(g); err == nil {
			arg = append(arg, g)
		}
	}
	for _, f := range lsof(arg...) {
		if f.pid != os.Getpid() {
			return f.cmd
		}
	}
	return ""
}

func chiAscolta(tcp int) string {
	for _, f := range lsof("-iTCP:"+strconv.Itoa(tcp), "-sTCP:LISTEN") {
		return f.cmd
	}
	return "?"
}

// programmiCollegati elenca chi usa il server: nome dell'app se è su questo Mac, altrimenti l'IP.
func programmiCollegati(tcp, pidServer int) []string {
	visti := map[string]bool{}
	r := []string{}
	porta := ":" + strconv.Itoa(tcp)
	for _, f := range lsof("-iTCP"+porta, "-sTCP:ESTABLISHED") {
		if f.pid == os.Getpid() {
			continue
		}
		loc, rem, ok := strings.Cut(f.nome, "->")
		if !ok {
			continue
		}
		nome := f.cmd
		if f.pid == pidServer {
			h, _, err := net.SplitHostPort(rem)
			if err != nil || ipLocale(h) {
				continue // il lato client è già in elenco col nome dell'app
			}
			nome = h
		} else if strings.HasSuffix(loc, porta) {
			continue
		}
		if !visti[nome] {
			visti[nome] = true
			r = append(r, nome)
		}
	}
	sort.Strings(r)
	return r
}

func ipLocale(h string) bool {
	ip := net.ParseIP(h)
	if ip == nil || ip.IsLoopback() {
		return true
	}
	a, _ := net.InterfaceAddrs()
	for _, x := range a {
		if n, ok := x.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

func ipLan() string {
	a, _ := net.InterfaceAddrs()
	for _, x := range a {
		if n, ok := x.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			return n.IP.String()
		}
	}
	return ""
}
