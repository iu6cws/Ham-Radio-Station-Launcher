// Avvio Stazione IU6CWS per Windows: la stessa pagina del Mac dentro WebView2.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed pagina
var file embed.FS

func main() {
	a := nuovaApp()
	pagina, err := fs.Sub(file, "pagina")
	if err != nil {
		log.Fatal(err)
	}
	msg := windows.DefaultMessages()
	if a.prof.Lingua == "it" {
		msg.InstallationRequired = "Serve WebView2 di Microsoft. Premi OK per scaricarlo e installarlo, poi attendi qualche minuto."
		msg.UpdateRequired = "WebView2 di Microsoft va aggiornato. Premi OK per scaricarlo e installarlo, poi attendi qualche minuto."
		msg.MissingRequirements = "Manca un componente"
		msg.Webview2NotInstalled = "WebView2 non è installato"
		msg.Error = "Errore"
	}
	err = wails.Run(&options.App{
		Title:            a.titolo(),
		Width:            a.fin.Larga,
		Height:           a.fin.Alta,
		MinWidth:         720,
		MinHeight:        510,
		AlwaysOnTop:      a.fin.Pin,
		BackgroundColour: options.NewRGB(23, 25, 28),
		AssetServer:      &assetserver.Options{Assets: pagina, Middleware: conRadio(a.radio.Rotte())},
		OnStartup:        a.avvio,
		OnBeforeClose:    a.chiusura,
		OnShutdown:       a.spegni,
		Bind:             []any{a},
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "it.iu6cws.AvvioStazione",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if a.ctx != nil {
					mostra(a.ctx)
				}
			},
		},
		Windows: &windows.Options{Theme: windows.Dark, Messages: msg, DisablePinchZoom: true, WebviewUserDataPath: a.cartella + `\WebView2`},
	})
	if err != nil {
		log.Fatal(err)
	}
}

// conRadio aggiunge alle pagine dell'app il pannello Radio.
func conRadio(radio http.Handler) assetserver.Middleware {
	return func(altro http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/radio/") {
				radio.ServeHTTP(w, r)
				return
			}
			altro.ServeHTTP(w, r)
		})
	}
}

func mostra(ctx context.Context) {
	runtime.WindowUnminimise(ctx)
	runtime.WindowShow(ctx)
}
