//go:build windows || darwin

package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Windows et macOS : le navigateur comme sous Linux, un écran de l'appli. Le site s'affiche dans une deuxième vue web
// du système (WebView2 : web_windows.go ; WKWebView : web_darwin.go) posée sur la zone que la page de l'appli lui
// réserve ; la logique est celle de web_pane.go. Si cette vue ne peut pas être créée, la fenêtre va sur le site avec
// une barre ajoutée, comme avant (browser_legacy.go).

var embedded struct {
	once  sync.Once
	ready chan struct{} // fermé quand la vue du site est prête, ou qu'elle n'a pas pu l'être
	p     *pane         // nil : pas de vue du site (secours)
}

func init() { embedded.ready = make(chan struct{}) }

// attach : la fenêtre de l'appli reçoit sa vue de site dès que sa page est chargée.
func (b *browser) attach(w *application.WebviewWindow) {
	b.win = w
	b.legacyAttach(w)
	var once sync.Once
	w.OnWindowEvent(pageLoaded, func(*application.WindowEvent) {
		once.Do(func() {
			application.InvokeAsync(func() {
				p := &pane{
					invoke:  application.InvokeAsync,
					exec:    w.ExecJS,
					play:    b.play,
					outside: func(u string) error { return application.Get().Browser.OpenURL(u) },
				}
				buildSite(b, w, p, func(ok bool) {
					embedded.once.Do(func() {
						if ok {
							embedded.p = p
						}
						close(embedded.ready)
					})
				})
			})
		})
	})
	// La vue n'a rien dit au bout de 15 s : secours.
	time.AfterFunc(15*time.Second, func() { embedded.once.Do(func() { close(embedded.ready) }) })
}

func currentPane() *pane {
	select {
	case <-embedded.ready:
		return embedded.p
	default:
		return nil
	}
}

func (b *browser) webRoutes(mux *http.ServeMux) {
	// La page demande une fois si le site s'affiche dans l'appli ; on attend que la vue soit prête (ou pas).
	mux.HandleFunc("GET /window/web", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-embedded.ready:
		case <-r.Context().Done():
			return
		}
		p := embedded.p
		w.Header().Set("Content-Type", "application/json")
		if p == nil {
			_ = json.NewEncoder(w).Encode(map[string]bool{"embedded": false})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embedded": true, "state": p.state()})
	})
	paneRoutes(mux, currentPane)
	b.legacyRoutes(mux)
	// Les modules de lecture à installer : seulement sous Linux (WebView2 et WKWebView lisent le H.264 d'eux-mêmes).
	mux.HandleFunc("POST /window/web/codecs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"result": "failed"})
	})
}
