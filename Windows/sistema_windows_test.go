//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func creaLnk(t *testing.T, lnk, exe string) {
	clsid := windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidL := windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidF := windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	w, _ := windows.UTF16PtrFromString(exe)
	d, _ := windows.UTF16PtrFromString(lnk)
	conCOM(func() {
		var l, f unsafe.Pointer
		pCoCrea.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iidL)), uintptr(unsafe.Pointer(&l)))
		com(l, 20, uintptr(unsafe.Pointer(w)))
		com(l, 0, uintptr(unsafe.Pointer(&iidF)), uintptr(unsafe.Pointer(&f)))
		if r := com(f, 6, uintptr(unsafe.Pointer(d)), 1); r != 0 {
			t.Errorf("salva lnk %x", r)
		}
	})
}

func TestWindows(t *testing.T) {
	eq := func(n string, a, b any) {
		t.Helper()
		if a != b {
			t.Errorf("%s: %v != %v", n, a, b)
		}
	}
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	np := filepath.Join(os.Getenv("SystemRoot"), "notepad.exe")
	menu := filepath.Join(dir, `Microsoft\Windows\Start Menu\Programs\Radio`)
	os.MkdirAll(menu, 0o755)
	lnk := filepath.Join(menu, "Il Mio Log.lnk")
	creaLnk(t, lnk, np)

	F := func(s string) Destinazione { return Destinazione{File: s} }
	eq("nome programma", risolvi("il mio log"), F(lnk))
	if d := risolvi("notepad"); !esiste(d.File) || d.File == "" {
		t.Error("notepad per nome", d)
	}
	eq("bersaglio", bersaglio(lnk), np)

	for _, p := range []string{np, lnk} {
		d, _ := base64.StdEncoding.DecodeString(icona(p))
		im, err := png.Decode(bytes.NewReader(d))
		if err != nil {
			t.Error("icona", p, err)
		} else {
			t.Log("icona", p, im.Bounds())
			if p == np {
				os.WriteFile(os.Getenv("ICONA_PROVA"), d, 0o644)
			}
		}
	}

	eq("chiuso", len(processi().di(lnk)), 0)
	if err := lancia(F(lnk), true); err != nil {
		t.Error("lancia", err)
	}
	time.Sleep(3 * time.Second)
	pid := processi().di(lnk)
	if len(pid) == 0 {
		t.Error("LED: notepad non visto")
	} else {
		eq("davanti", portaDavanti(pid), true)
		h, _ := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid[0])
		windows.TerminateProcess(h, 0)
	}
	if lancia(F(`C:\non\esiste.exe`), true) == nil {
		t.Error("doveva dare errore")
	}

	impostaAuto(true)
	eq("avvio acceso", autoAttivo(), true)
	impostaAuto(false)
	eq("avvio spento", autoAttivo(), false)
	eq("spento due volte", impostaAuto(false), nil)
}
