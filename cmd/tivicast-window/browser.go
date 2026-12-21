package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// Le navigateur : une fenêtre à part où l'on visite un site, avec une barre ajoutée à chaque page (browser.js) qui
// repère les vidéos et propose de les lire sur la télé.
//
// Sécurité. Le site tourne dans sa propre fenêtre, jamais dans la page de l'appli. Tout ce que cette fenêtre demande au
// serveur interne (wails://) est refusé (voir guard) : même en y naviguant, un site n'atteint ni la page de l'appli ni
// /api/. Ses seuls messages possibles sont ceux de la barre (« tivicast:… »), traités ici comme venant d'un inconnu :
// proposer une vidéo à lire, une page à mettre en favori. Le programme qui partage revérifie l'adresse.

//go:embed browser.js
var pageScript string

const home = "https://duckduckgo.com/"

type browser struct {
	dir   string
	mu    sync.Mutex
	win   *application.WebviewWindow
	ids   sync.Map // identifiants des fenêtres du navigateur, même fermées
	last  time.Time
	texts map[string]string
}

// guard refuse toute demande au serveur interne venue d'une fenêtre du navigateur.
func (b *browser) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Wails écrit lui-même ce numéro d'après la vue qui demande : la page ne peut pas le changer.
		id, err := strconv.ParseUint(r.Header.Get("x-wails-window-id"), 10, 64)
		if _, known := b.ids.Load(uint(id)); err != nil || known {
			http.Error(w, "", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// open ouvre le navigateur sur une adresse (ou le remet devant, à cette adresse).
func (b *browser) open(address string) {
	if u, err := url.Parse(address); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		address = home
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.win != nil {
		b.win.SetURL(address)
		b.win.Show()
		b.win.UnMinimise()
		b.win.Focus()
		return
	}
	var info struct {
		Texts map[string]string `json:"texts"`
	}
	_ = b.get("/api/browser", &info)
	b.texts = info.Texts
	texts, _ := json.Marshal(info.Texts)
	goos, _ := json.Marshal(runtime.GOOS)
	js := strings.Replace(pageScript, `/*TEXTES*/{}, ""`, string(texts)+", "+string(goos), 1)
	w := application.Get().Window.NewWithOptions(framed(application.WebviewWindowOptions{
		Name: "navigateur", Title: info.Texts["browser.title"], Width: 1280, Height: 820, MinWidth: 720, MinHeight: 480,
		URL: address, JS: js, BackgroundColour: application.NewRGB(0x0f, 0x11, 0x15),
	}))
	b.ids.Store(w.ID(), true)
	// La barre dès que la nouvelle page commence, sans attendre qu'elle ait tout chargé (Linux).
	w.OnWindowEvent(events.Linux.WindowLoadCommitted, func(*application.WindowEvent) { w.ExecJS(js) })
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		b.mu.Lock()
		b.win = nil
		b.mu.Unlock()
	})
	b.win = w
}

// message traite ce que la barre envoie. Le site peut écrire les mêmes messages : rien ici ne lui donne plus que ce
// qu'un clic dans la barre ferait.
func (b *browser) message(win application.Window, msg string, _ *application.OriginInfo) {
	body, ok := strings.CutPrefix(msg, "tivicast:")
	if _, known := b.ids.Load(win.ID()); !known || !ok || len(body) > 32<<10 {
		return
	}
	var q struct {
		Do, URL, Page, Title, Image, Cookie, UA, What string
		HLS, Here, On                                 bool
	}
	if json.Unmarshal([]byte(body), &q) != nil {
		return
	}
	switch q.Do {
	case "hello":
		go b.hello(win, q.Page)
	case "window": // boutons réduire / agrandir / fermer de la barre
		go func() {
			if f := windowDo(win, q.What); q.What != "close" {
				call(win, "frame", f)
			}
		}()
	case "fav":
		go b.post("/api/browser/favorites", map[string]any{"URL": q.Page, "Title": q.Title, "Remove": !q.On}, nil)
	case "play":
		b.mu.Lock()
		spam := time.Since(b.last) < 2*time.Second // un site qui enverrait sans arrêt
		if !spam {
			b.last = time.Now()
		}
		b.mu.Unlock()
		if !spam {
			go b.play(win, control.WebVideo{URL: q.URL, Page: q.Page, Title: q.Title, Image: q.Image, HLS: q.HLS, Here: q.Here,
				Headers: headers(q.URL, q.Page, q.UA, q.Cookie)})
		}
	}
}

// hello dit à la barre s'il y a une télé choisie et si la page est dans les favoris.
func (b *browser) hello(win application.Window, page string) {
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
	call(win, "state", map[string]bool{"tv": info.TV, "fav": fav})
}

func (b *browser) play(win application.Window, v control.WebVideo) {
	var out struct {
		TV     string `json:"tv"`
		Player string `json:"player"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	text := b.texts["browser.failed"]
	if err := b.post("/api/browser/play", v, &out); err == nil {
		switch {
		case out.TV != "":
			text = strings.ReplaceAll(b.texts["browser.onTV"], "{0}", out.TV)
		case out.Player != "":
			text = strings.ReplaceAll(b.texts["browser.onPC"], "{0}", out.Player)
		}
	} else if t := b.texts["errors."+out.Error.Code]; t != "" {
		text = t
	}
	call(win, "answer", text)
}

// headers : ce que le site attend pour servir la vidéo, comme s'il était lu par cette page.
func headers(video, page, agent, cookie string) map[string]string {
	h := map[string]string{"User-Agent": agent}
	if p, err := url.Parse(page); err == nil && (p.Scheme == "http" || p.Scheme == "https") {
		p.Fragment = ""
		h["Referer"], h["Origin"] = p.String(), p.Scheme+"://"+p.Host
		// Les cookies de la page seulement pour son propre site.
		if v, err := url.Parse(video); err == nil && site(v.Hostname()) == site(p.Hostname()) {
			h["Cookie"] = cookie
		}
	}
	return h
}

func site(host string) string {
	p := strings.Split(strings.TrimPrefix(strings.ToLower(host), "www."), ".")
	if len(p) > 2 {
		p = p[len(p)-2:]
	}
	return strings.Join(p, ".")
}

// call appelle une fonction de la barre ; les valeurs passent en JSON, jamais collées dans le code.
func call(win application.Window, fn string, v any) {
	b, _ := json.Marshal(v)
	win.ExecJS("window.__tivicast&&window.__tivicast." + fn + "(" + string(b) + ")")
}

func (b *browser) get(path string, out any) error {
	c := control.Client(b.dir)
	c.Timeout = 5 * time.Second
	res, err := c.Get("http://tivicast" + path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(out)
}

// post envoie une demande ; out reçoit aussi la réponse d'erreur.
func (b *browser) post(path string, in, out any) error {
	body, _ := json.Marshal(in)
	c := control.Client(b.dir)
	c.Timeout = 30 * time.Second // une télé peut mettre du temps à répondre
	res, err := c.Post("http://tivicast"+path, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	if res.StatusCode >= 300 {
		return &statusError{res.StatusCode}
	}
	return nil
}

type statusError struct{ code int }

func (e *statusError) Error() string { return http.StatusText(e.code) }
