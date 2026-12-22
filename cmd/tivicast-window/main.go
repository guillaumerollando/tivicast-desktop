// tivicast-window : la fenêtre (Wails). Elle montre l'état du programme qui partage et lui envoie des ordres ; la fermer
// n'arrête pas le partage.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/rollandostudio/tivicast-desktop/assets"
	"github.com/rollandostudio/tivicast-desktop/frontend"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/control"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

func main() {
	dir, err := config.DefaultDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	flag.StringVar(&dir, "data", dir, "dossier de données du programme")
	flag.Parse()

	var win *application.WebviewWindow
	nav := newBrowser(dir)
	id := sha256.Sum256([]byte(dir))
	app := application.New(application.Options{
		Name:   "Tivicast",
		Icon:   assets.Icon,
		Assets: application.AssetOptions{Handler: handler(dir, func() application.Window { return win }, nav), Middleware: nav.guard, DisableLogging: true},
		// Seule la barre du navigateur envoie des messages ; guard ne sert ce qui agit qu'à la page de l'appli (browser.go).
		RawMessageHandler: nav.message,
		Linux:             application.LinuxOptions{ApplicationID: system.AppID, ProgramName: system.AppID},
		Mac:               application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: system.AppID + ".w" + hex.EncodeToString(id[:4]),
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if win != nil {
					win.Show()
					win.UnMinimise()
					win.Focus()
				}
			},
		},
	})
	win = app.Window.NewWithOptions(framed(application.WebviewWindowOptions{
		Title: "Tivicast", Width: 1180, Height: 780, MinWidth: 720, MinHeight: 560, URL: nav.app(""),
		BackgroundColour:           application.NewRGB(0x0f, 0x11, 0x15),
		DefaultContextMenuDisabled: true,
	}))
	settle(win, "Tivicast")
	nav.attach(win)
	// Le programme qui partage s'est arrêté : la fenêtre n'a plus rien à montrer.
	go func() {
		c := control.Client(dir)
		for fails := 0; fails < 3; {
			res, err := c.Get("http://tivicast/api/state?after=-1")
			if err != nil {
				fails++
				time.Sleep(time.Second)
				continue
			}
			res.Body.Close()
			fails = 0
			time.Sleep(10 * time.Second)
		}
		app.Quit()
	}()
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func handler(dir string, win func() application.Window, nav *browser) http.Handler {
	mux := http.NewServeMux()
	files := http.FileServerFS(frontend.Files)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// La page ne peut rien charger d'ailleurs, même si un nom de fichier contenait du code, ni être mise dans un cadre.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; media-src 'self'; frame-ancestors 'none'")
		files.ServeHTTP(w, r)
	})
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: "tivicast"})
	proxy.Transport = control.Client(dir).Transport
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) }
	mux.Handle("/api/", proxy)
	photoPicker(mux, win)
	filePicker(mux, win)
	musicPicker(mux, win)
	frameRoutes(mux, win)
	mux.HandleFunc("POST /window/pick", func(w http.ResponseWriter, r *http.Request) {
		// Fenêtre de choix du système : le programme ne voit que le dossier choisi.
		p, err := application.Get().Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
			SetTitle(r.URL.Query().Get("title")).AttachToWindow(win()).PromptForSingleSelection()
		if err != nil {
			p = ""
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": p})
	})
	// Le navigateur : la fenêtre va sur le site {"url": "…"} (browser.go).
	mux.HandleFunc("POST /window/browser", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ URL string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q)
		if !nav.open(q.URL) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
