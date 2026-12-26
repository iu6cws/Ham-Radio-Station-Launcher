package main

import (
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

func finestra(titolo, url, dati string) bool {
	runtime.LockOSThread()
	k := uint(96) // con lo schermo ingrandito, ingrandisce anche la finestra
	if p := syscall.NewLazyDLL("user32.dll").NewProc("GetDpiForSystem"); p.Find() == nil {
		if d, _, _ := p.Call(); d >= 96 {
			k = uint(d)
		}
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{AutoFocus: true, DataPath: dati,
		WindowOptions: webview2.WindowOptions{Title: titolo, Width: 560 * k / 96, Height: 800 * k / 96, IconId: 1, Center: true}})
	if w == nil {
		return false
	}
	defer w.Destroy()
	w.SetSize(int(420*k/96), int(600*k/96), webview2.HintMin)
	w.Navigate(url)
	w.Run()
	return true
}

func apriBrowser(url string) {
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func avviso(titolo, testo string) {
	a, _ := syscall.UTF16PtrFromString(titolo)
	b, _ := syscall.UTF16PtrFromString(testo)
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(a)), 0x30)
}
