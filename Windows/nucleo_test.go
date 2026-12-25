package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNucleo(t *testing.T) {
	eq := func(n string, a, b any) {
		t.Helper()
		if a != b {
			t.Errorf("%s: %v != %v", n, a, b)
		}
	}
	dir := t.TempDir()
	t.Setenv("SystemRoot", `C:\Windows`)
	np := `C:\Windows\notepad.exe`
	F := func(s string) Destinazione { return Destinazione{File: s} }
	W := func(s string) Destinazione { return Destinazione{Web: s} }
	for in, out := range map[string]Destinazione{
		np: F(np), `"` + np + `"`: F(np), `%SystemRoot%\notepad.exe`: F(np),
		"C:/windows/notepad.exe": F(`C:\windows\notepad.exe`), "file:///C:/Mia%20App/a.exe": F(`C:\Mia App\a.exe`),
		`\\nas\radio\a.exe`: F(`\\nas\radio\a.exe`), `C:\Radio\`: F(`C:\Radio`),
		"192.168.1.79:8123": W("http://192.168.1.79:8123"), "nas.local/x": W("http://nas.local/x"),
		"www.qrz.com/db/IU6CWS": W("https://www.qrz.com/db/IU6CWS"), "vnc://1.2.3.4": W("vnc://1.2.3.4"),
		"": {}, "pippo": {}, "pippo.exe": {}, "due parole": {}, "http://": {},
	} {
		eq(in, risolvi(in), out)
	}
	eq("nome web", nomeDi("www.qrz.com/x"), "qrz.com")
	eq("nome punto", nomeFile(`C:\a\WSJT-X 2.7.exe`), "WSJT-X 2.7")
	eq("nome lnk", nomeFile(`C:\a\Il Mio Log.lnk`), "Il Mio Log")

	f := filepath.Join(dir, "x", "pulsanti.json")
	a := apriArchivio(f)
	x, y := Pulsante{"X", "/x"}, Pulsante{"Y", "/y"}
	a.metti(x, 0, 0)
	a.metti(y, 11, 11)
	a.metti(x, 0, 11)
	a.metti(x, 12, 0)
	b := apriArchivio(f)
	eq("scambio", *b.slot[0], y)
	eq("scambio2", *b.slot[11], x)
	b.togli(0)
	eq("togli", apriArchivio(f).slot[0] == nil, true)
	os.WriteFile(f, []byte("{rotto"), 0o644)
	apriArchivio(f)
	eq("rovinato", esiste(filepath.Join(dir, "x", "pulsanti.rovinato.json")), true)

	fp := filepath.Join(dir, "profilo.json")
	eq("iniziale", leggiProfilo(fp).Nominativo, "IU6CWS")
	p := Profilo{Lingua: "ro", Nominativo: " yo2lfn/p ", QTH: "Timișoara", Locatore: "kn05QR", Altitudine: "90"}.pulito()
	eq("call", p.Nominativo, "YO2LFN/P")
	eq("loc", p.Locatore, "KN05qr")
	scriviJSON(fp, p)
	eq("rilegge", leggiProfilo(fp), p)
}
