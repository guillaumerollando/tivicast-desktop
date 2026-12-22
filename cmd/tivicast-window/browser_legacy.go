//go:build !linux

package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// Windows et macOS, en attendant une deuxième vue web posée dans la fenêtre comme sous Linux (web_linux.go) : choisir
// un site emmène la fenêtre sur ce site ; une barre ajoutée à chaque page (bar.js) garde le logo, le retour à Tivicast,
// l'adresse, les favoris, et repère les vidéos pour les lire sur la télé. Les seuls messages d'un site sont ceux de la
// barre (« tivicast:… »), traités ici comme venant d'un inconnu : proposer une vidéo à lire, une page à mettre en
// favori, revenir à l'appli.

//go:embed bar.js
var pageScript string

// attach branche le navigateur sur la fenêtre de l'appli : la barre est ajoutée à chaque page d'un site.
func (b *browser) attach(w *application.WebviewWindow) {
	b.win = w
	inject := func(*application.WindowEvent) { go b.inject() }
	// Page en échec (adresse introuvable, pas de réseau…) : WebKit montre sa page d'erreur un peu après la fin du
	// chargement ; la barre y est remise, pour pouvoir revenir.
	finished := func(*application.WindowEvent) {
		go func() {
			for _, d := range []time.Duration{0, 300 * time.Millisecond, time.Second} {
				time.Sleep(d)
				b.inject()
			}
		}()
	}
	switch runtime.GOOS {
	case "linux":
		// Dès que la nouvelle page commence, sans attendre qu'elle ait tout chargé ; et à la fin, au cas où.
		w.OnWindowEvent(events.Linux.WindowLoadCommitted, inject)
		w.OnWindowEvent(events.Linux.WindowLoadFinished, finished)
	case "darwin":
		w.OnWindowEvent(events.Mac.WebViewDidCommitNavigation, inject)
		w.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, finished)
	case "windows":
		w.OnWindowEvent(events.Windows.WebViewNavigationCompleted, finished)
	}
}

// inject ajoute la barre à la page en cours. Dans la page de l'appli, le script s'arrête tout de suite.
func (b *browser) inject() {
	texts, _ := json.Marshal(b.phrases())
	goos, _ := json.Marshal(runtime.GOOS)
	b.win.ExecJS(strings.Replace(pageScript, `/*TEXTES*/{}, ""`, string(texts)+", "+string(goos), 1))
}

// open emmène la fenêtre sur un site (demandé par la page de l'appli, sous sa clé).
func (b *browser) open(address string) bool {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(address) > 8<<10 {
		return false
	}
	b.win.SetURL(u.String())
	return true
}

// message traite ce que la barre envoie. Le site peut écrire les mêmes messages : rien ici ne lui donne plus que ce
// qu'un clic dans la barre ferait.
func (b *browser) message(win application.Window, msg string, _ *application.OriginInfo) {
	body, ok := strings.CutPrefix(msg, "tivicast:")
	if win != application.Window(b.win) || !ok || len(body) > 32<<10 {
		return
	}
	var q struct {
		Do, URL, Page, Title, Image, Icon, Cookie, UA, What string
		HLS, Here, On                                       bool
	}
	if json.Unmarshal([]byte(body), &q) != nil {
		return
	}
	switch q.Do {
	case "home": // retour à l'appli, sur l'accueil du navigateur
		go b.win.SetURL(b.app("browser"))
	case "hello":
		go b.hello(q.Page)
	case "window": // boutons réduire / agrandir / fermer de la barre
		go func() {
			if f := windowDo(win, q.What); q.What != "close" {
				call(win, "frame", f)
			}
		}()
	case "fav":
		go b.post("/api/browser/favorites", map[string]any{"URL": q.Page, "Title": q.Title, "Icon": q.Icon, "Image": q.Image, "Remove": !q.On}, nil)
	case "play":
		b.mu.Lock()
		spam := time.Since(b.last) < 2*time.Second // un site qui enverrait sans arrêt
		if !spam {
			b.last = time.Now()
		}
		b.mu.Unlock()
		if !spam {
			go b.playFromBar(win, control.WebVideo{URL: q.URL, Page: q.Page, Title: q.Title, Image: q.Image, HLS: q.HLS, Here: q.Here,
				Headers: headers(q.URL, q.Page, q.UA, q.Cookie)})
		}
	}
}

// hello dit à la barre s'il y a une télé choisie et si la page est dans les favoris.
func (b *browser) hello(page string) {
	var info struct {
		TV bool `json:"tv"`
	}
	var favs []control.Favorite
	_ = b.get("/api/browser", &info)
	_ = b.get("/api/browser/favorites", &favs)
	fav := false
	for _, f := range favs {
		fav = fav || f.URL == strings.SplitN(page, "#", 2)[0]
	}
	call(b.win, "state", map[string]bool{"tv": info.TV, "fav": fav})
}

func (b *browser) playFromBar(win application.Window, v control.WebVideo) {
	text, _ := b.play(v)
	call(win, "answer", text)
}

// call appelle une fonction de la barre ; les valeurs passent en JSON, jamais collées dans le code.
func call(win application.Window, fn string, v any) {
	b, _ := json.Marshal(v)
	win.ExecJS("window.__tivicast&&window.__tivicast." + fn + "(" + string(b) + ")")
}

func (b *browser) rawMessage() func(application.Window, string, *application.OriginInfo) {
	return b.message
}

// webRoutes : la page de l'appli emmène la fenêtre sur un site {"url": "…"}.
func (b *browser) webRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /window/web", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"embedded": false})
	})
	mux.HandleFunc("POST /window/browser", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ URL string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q)
		if !b.open(q.URL) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
