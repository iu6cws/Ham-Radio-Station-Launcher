// Rigctl Server IU6CWS - motore: avvia e sorveglia un rigctld (Hamlib) per ogni radio
// e serve il pannello su una porta locale protetta da chiave.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"iu6cws/rigctlserver/rete"
)

const versione = "1.1.1"

func main() {
	child := flag.Bool("child", false, "si chiude quando si chiude l'app")
	dir := flag.String("dir", "", "cartella dei dati")
	addr := flag.String("addr", "127.0.0.1:0", "indirizzo del pannello")
	schede := flag.Bool("schede", false, "elenca le schede audio ed esce")
	flag.Parse()
	if *schede {
		v, err := rete.Schede()
		fmt.Println("Schede audio:", len(v), err)
		for _, s := range v {
			fmt.Printf("  in=%v out=%v  %s  [%s]\n", s.Ingresso, s.Uscita, s.Nome, s.ID)
		}
		for d, p := range posizioniUsb() {
			fmt.Printf("  porta %s  posizione %s  in=%q out=%q\n", d, p, abbinaAudio(p, v, true), abbinaAudio(p, v, false))
		}
		return
	}
	if *dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		*dir = filepath.Join(base, "Rigctl Server IU6CWS")
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	app := nuovaApp(*dir)
	app.chiudiOrfani()

	b := make([]byte, 16)
	rand.Read(b)
	app.chiave = hex.EncodeToString(b)
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	srv := &http.Server{Handler: app.rotte(ln.Addr().String()), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	fmt.Printf("READY http://%s/?t=%s\n", ln.Addr(), app.chiave)
	app.avvioAutomatico()
	app.ponte.aggiorna()

	fine := make(chan os.Signal, 1)
	signal.Notify(fine, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	if *child {
		go func() { // stdin si chiude quando l'app esce, anche se va in errore
			io.Copy(io.Discard, os.Stdin)
			fine <- syscall.SIGTERM
		}()
	}
	<-fine
	app.fermaTutto()
}
