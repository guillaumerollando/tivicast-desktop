package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// Le navigateur dans la fenêtre, la partie commune à tous les systèmes : ce que la page de l'appli (frontend/browser.js)
// voit du site et lui demande (routes /window/web/…), le tri de ce que le repérage des vidéos envoie, les fenêtres
// surgissantes. La vue native du site (webEngine) est celle du système : WebView2 sous Windows (web_windows.go),
// WKWebView sous macOS (web_darwin.go) ; sous Linux, web_linux.go a encore sa propre copie de cette logique.
//
// Le site ne parle au programme que par le repérage (sniff.js) ; tout ce qu'il envoie est traité comme venant d'un
// inconnu : il peut au plus proposer des adresses de vidéos (revérifiées par le programme qui partage).

//go:embed sniff.js
var sniffScript string

//go:embed hook.js
var hookScript string

const world = "tivicast"

// webFound : une vidéo repérée dans la page, telle que la liste la montre.
type webFound struct {
	URL   string  `json:"url"`
	HLS   bool    `json:"hls"`
	Dur   float64 `json:"dur"`   // secondes ; -1 : direct ; 0 : inconnue
	Label string  `json:"label"` // nom à montrer
	Host  string  `json:"host"`
	Q     int     `json:"q"` // nombre de qualités d'une liste HLS
	H     int     `json:"h"` // la plus haute (720, 1080…)
}

// webState : ce que la page de l'appli montre du site (frontend/browser.js).
type webState struct {
	Open     bool           `json:"open"` // une page est ouverte (sinon l'accueil du navigateur)
	URL      string         `json:"url"`
	Title    string         `json:"title"`
	Progress float64        `json:"progress"`
	Loading  bool           `json:"loading"`
	Back     bool           `json:"back"`
	Forward  bool           `json:"forward"`
	Found    []webFound     `json:"found"`
	Problem  *webProblem    `json:"problem"`
	Popup    string         `json:"popup"`   // fenêtre surgissante bloquée
	Blocked  map[string]int `json:"blocked"` // fenêtres de pub bloquées sur la page, par site (pour « Signaler ce site »)
	DRM      bool           `json:"drm"`
	Played   int            `json:"played"` // augmente à chaque vidéo lancée (et aussitôt mise en pause) dans la page
	Icon     string         `json:"icon"`
	Image    string         `json:"image"`
	Full     bool           `json:"full"` // vidéo du site en plein écran
}

type webProblem struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

// rect : la place du site dans la fenêtre, en pixels de la page de l'appli ; sans Show, la vue est cachée (un menu ou
// une fenêtre de l'appli passe dessus : la page montre un fond uni à sa place).
type rect struct {
	X, Y, W, H float64
	Show       bool
}

func webAddress(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != "" && len(u) <= 8<<10
}

func clip(t string, n int) string {
	if len(t) > n {
		return t[:n]
	}
	return t
}

// pageMeta : ce que la page dit de sa série, borné (le programme qui partage revérifie chaque adresse).
func pageMeta(m control.PageMeta) control.PageMeta {
	out := control.PageMeta{OG: clip(m.OG, 300), Next: webOrEmpty(m.Next), Prev: webOrEmpty(m.Prev)}
	for _, v := range m.LD {
		if len(out.LD) < 5 {
			out.LD = append(out.LD, control.LDVideo{Name: clip(v.Name, 300), Series: clip(v.Series, 300), Season: v.Season, Episode: v.Episode})
		}
	}
	for _, l := range m.Links {
		if len(out.Links) < 400 && webAddress(l.URL) {
			out.Links = append(out.Links, control.PageLink{URL: l.URL, Text: clip(l.Text, 200)})
		}
	}
	return out
}

func webOrEmpty(u string) string {
	if webAddress(u) {
		return u
	}
	return ""
}

// navAllowed : ce que le site peut charger dans sa vue. L'appli, des fichiers du PC, d'autres programmes : jamais.
func navAllowed(to string) bool {
	scheme, _, _ := strings.Cut(to, ":")
	switch strings.ToLower(scheme) {
	case "http", "https", "about", "blob", "data":
		return true
	}
	return false
}

// pageInfo : ce que la vue native dit de sa page.
type pageInfo struct {
	URL, Title    string
	Progress      float64
	Loading       bool
	Back, Forward bool
}

// webEngine : la vue native du site. Toutes ses méthodes s'appellent sur le fil de l'interface.
type webEngine interface {
	load(address string)
	back()
	forward()
	reload()
	stop()
	info() pageInfo
	run(js string)          // script dans le monde du repérage (sniff.js)
	show(r rect, full bool) // pose la vue sur r (pixels de la page de l'appli) ou sur toute la fenêtre
	hide()
	focusApp() // le clavier revient à la page de l'appli
}

// pane : la vue du site et son état, vus de la page de l'appli.
type pane struct {
	e       webEngine
	invoke  func(func())                                         // fil de l'interface
	exec    func(js string)                                      // script dans la page de l'appli
	play    func(control.WebVideo) (string, string)              // lire une vidéo de la liste (browser.play) : phrase, code d'erreur
	outside func(string) error                                   // ouvrir dans le navigateur du système
	inline  func(control.InlineList) (control.InlineFound, bool) // liste fabriquée dans la page (web_inline.go)

	mu         sync.Mutex
	st         webState
	cookie, ua string
	meta       control.PageMeta // ce que la page dit de sa série (sniff.js)
	feed       inlineFeed       // listes fabriquées dans la page
	jsFound    []webFound       // vidéos repérées par sniff.js (sans celles de feed)
	page       string           // adresse sans ancre : une autre page oublie les vidéos de la précédente
	shown      string           // adresse de la vue à la dernière lecture
	at         rect
	pushing    bool
	popupTimer *time.Timer
}

// Délais : regroupement des envois à la page, durée du bandeau « fenêtre bloquée » (variables pour les tests).
var (
	pushDelay  = 60 * time.Millisecond
	popupDelay = 6 * time.Second
)

// started : un nouveau chargement commence ; il efface l'échec précédent.
func (p *pane) started() {
	p.mu.Lock()
	p.st.Problem = nil
	p.mu.Unlock()
	p.refresh()
}

// refresh relit l'état de la vue (fil de l'interface).
func (p *pane) refresh() {
	i := p.e.info()
	p.mu.Lock()
	prev := p.shown
	p.shown = i.URL
	if p.st.Open && (i.URL == "about:blank" || i.URL == "") && webAddress(prev) { // revenu jusqu'à l'accueil du navigateur
		p.st = webState{Played: p.st.Played}
		p.page = ""
		p.feed.reset()
		p.jsFound = nil
	}
	if p.st.Open && webAddress(i.URL) {
		p.st.URL = i.URL
		if page, _, _ := strings.Cut(i.URL, "#"); page != p.page {
			if p.page != "" {
				p.forget()
			}
			p.page = page
		}
	}
	p.st.Title = clip(i.Title, 1000)
	p.st.Progress = i.Progress
	p.st.Loading = i.Loading
	p.st.Back, p.st.Forward = i.Back, i.Forward
	p.mu.Unlock()
	p.push()
}

// forget : nouvelle page, on oublie ce qui venait de la précédente (p.mu tenu).
func (p *pane) forget() {
	p.st.Found, p.st.DRM, p.st.Icon, p.st.Image, p.st.Blocked = nil, false, "", "", nil
	p.feed.reset()
	p.jsFound = nil
	p.cookie = ""
	p.meta = control.PageMeta{}
	p.e.run("window.__tivicast&&__tivicast.reset()")
}

func (p *pane) fail(address, kind string) {
	if !webAddress(address) || kind == "" {
		return
	}
	p.mu.Lock()
	if p.st.Open {
		if page, _, _ := strings.Cut(address, "#"); page != p.page {
			p.forget()
			p.page = page
		}
		p.st.Problem = &webProblem{Kind: kind, URL: address}
	}
	p.mu.Unlock()
	p.place()
	p.push()
}

// crashed : le processus de la page s'est arrêté ; l'écran le dit et propose de réessayer.
func (p *pane) crashed() {
	p.mu.Lock()
	u := p.st.URL
	p.mu.Unlock()
	p.fail(u, "other")
}

func (p *pane) fullscreen(on bool) {
	p.mu.Lock()
	p.st.Full = on
	p.mu.Unlock()
	p.place()
	p.push()
}

// newWindow : le site ouvre une fenêtre. Lien « nouvel onglet » cliqué : il s'ouvre ici. Fenêtre ouverte par un
// script (pub) : bloquée, signalée (« Ouvrir quand même »), sauf si le blocage est coupé dans le menu « ⋮ » du
// navigateur (webprefs.go) : elle s'ouvre ici aussi.
func (p *pane) newWindow(to string, clicked bool) {
	if !webAddress(to) {
		return
	}
	p.mu.Lock()
	page := p.st.URL
	p.mu.Unlock()
	if clicked || !webPrefsNow().blocks(page) {
		p.e.load(to)
		return
	}
	p.mu.Lock()
	p.st.Popup = to
	p.st.Blocked = countBlocked(p.st.Blocked, to)
	if p.popupTimer != nil {
		p.popupTimer.Stop()
	}
	p.popupTimer = time.AfterFunc(popupDelay, func() {
		p.mu.Lock()
		p.st.Popup = ""
		p.mu.Unlock()
		p.push()
	})
	p.mu.Unlock()
	p.push()
}

// message : ce que le repérage envoie (le site peut tout au plus y proposer des vidéos).
func (p *pane) message(msg string) {
	if !messageSize(msg) {
		return
	}
	var q struct {
		Do, What, Icon, Image, Cookie, UA, URL, Text, Frame, Key string
		Found                                                    []webFound
		Meta                                                     control.PageMeta
	}
	if json.Unmarshal([]byte(msg), &q) != nil {
		return
	}
	var ask *inlineAsk
	defer func() {
		if ask != nil {
			go p.askInline(ask)
		}
	}()
	p.mu.Lock()
	switch q.Do {
	case "inline":
		ask = p.feed.list(q.Text, q.Frame, q.UA)
	case "aeskey":
		ask = p.feed.setKey(q.Key)
	case "found":
		var list []webFound
		for _, f := range q.Found {
			if webAddress(f.URL) && len(list) < 15 {
				f.Label, f.Host = clip(f.Label, 120), clip(f.Host, 80)
				list = append(list, f)
			}
		}
		p.jsFound, p.cookie, p.ua = list, clip(q.Cookie, 8<<10), clip(q.UA, 400)
		p.st.Found = p.feed.with(list)
	case "page":
		p.st.Icon, p.st.Image = webOrEmpty(q.Icon), webOrEmpty(q.Image)
		p.meta = pageMeta(q.Meta)
	case "played":
		// Seulement pour la page affichée : un clic dans la page qu'on vient de quitter ne compte pas.
		if page, _, _ := strings.Cut(q.URL, "#"); page != "" && page == strings.SplitN(p.st.URL, "#", 2)[0] {
			p.st.Played++
		}
	case "drm":
		p.st.DRM = true
	case "blank":
		if p.st.Open && p.st.Problem == nil && webAddress(p.st.URL) {
			p.st.Problem = &webProblem{Kind: "blank", URL: p.st.URL}
		}
	case "key": // raccourci tapé dans le site, pour la barre de l'appli
		switch q.What {
		case "address", "escape":
			p.mu.Unlock()
			if q.What == "address" {
				p.e.focusApp()
			}
			what, _ := json.Marshal(q.What)
			go p.exec("window.webKey&&webKey(" + string(what) + ")")
			return
		case "back":
			p.e.back()
		case "forward":
			p.e.forward()
		case "reload":
			p.e.reload()
		}
	}
	p.mu.Unlock()
	p.place()
	p.push()
}

// askInline demande au programme qui partage la liste fabriquée dans la page, et l'ajoute aux vidéos repérées.
func (p *pane) askInline(a *inlineAsk) {
	if p.inline == nil {
		return
	}
	x, ok := p.inline(a.q)
	if !ok {
		return
	}
	p.mu.Lock()
	added := p.feed.got(a, x, p.st.Title)
	if added {
		p.st.Found = p.feed.with(p.jsFound)
	}
	p.mu.Unlock()
	if added {
		p.push()
	}
}

// push envoie l'état à la page de l'appli, regroupé (une page qui charge change d'état sans arrêt).
func (p *pane) push() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pushing {
		return
	}
	p.pushing = true
	time.AfterFunc(pushDelay, func() {
		p.mu.Lock()
		p.pushing = false
		st, _ := json.Marshal(p.st)
		p.mu.Unlock()
		p.exec("window.webState&&webState(" + string(st) + ")")
	})
}

// place pose la vue du site sur le rectangle demandé, ou la cache (fil de l'interface).
func (p *pane) place() {
	p.mu.Lock()
	r, full, shown := p.at, p.st.Full, p.st.Open && p.st.Problem == nil
	p.mu.Unlock()
	if !shown || (!r.Show && !full) || (!full && (r.W < 1 || r.H < 1)) {
		p.e.hide()
		return
	}
	p.e.show(r, full)
}

// open charge une adresse demandée par la page de l'appli.
func (p *pane) open(address string) bool {
	if !webAddress(address) {
		return false
	}
	p.mu.Lock()
	p.st.Open, p.st.Problem, p.st.URL = true, nil, address
	p.mu.Unlock()
	p.invoke(func() {
		p.e.load(address)
		p.place()
	})
	p.push()
	return true
}

func (p *pane) do(what string) {
	p.invoke(func() {
		switch what {
		case "back": // depuis l'accueil du navigateur : retour à la page qu'on avait quittée
			if p.e.info().Back {
				p.mu.Lock()
				p.st.Open = true
				p.mu.Unlock()
				p.e.back()
			}
		case "forward":
			p.e.forward()
		case "reload", "retry":
			p.mu.Lock()
			pr := p.st.Problem
			p.st.Problem = nil
			p.mu.Unlock()
			if pr != nil && pr.URL != p.e.info().URL {
				p.e.load(pr.URL)
			} else {
				p.e.reload()
			}
		case "home": // retour à l'accueil du navigateur, comme le téléphone
			p.mu.Lock()
			p.st = webState{Played: p.st.Played}
			p.page = ""
			p.feed.reset()
			p.jsFound = nil
			p.mu.Unlock()
			p.e.stop()
			p.e.load("about:blank")
		case "popup": // « Ouvrir quand même »
			p.mu.Lock()
			u := p.st.Popup
			p.st.Popup = ""
			p.mu.Unlock()
			if u != "" {
				p.e.load(u)
			}
		case "pause": // la vidéo part sur la télé : le lecteur du site ne reprend pas derrière
			p.e.run("window.__tivicast&&__tivicast.pause()")
		case "nudge": // « Chercher encore » : le lecteur du site démarre, son coupé
			p.e.run("window.__tivicast&&__tivicast.nudge()")
		}
		p.place()
		p.refresh()
	})
}

// state : l'état à donner à la page qui le demande.
func (p *pane) state() webState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st
}

// paneRoutes : ce que la page de l'appli demande à la vue du site (même contrat que web_linux.go). get rend la vue,
// nil tant qu'elle n'est pas prête.
func paneRoutes(mux *http.ServeMux, get func() *pane) {
	ready := func(w http.ResponseWriter) *pane {
		p := get()
		if p == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return p
	}
	mux.HandleFunc("POST /window/web/open", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ URL string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q)
		if p := ready(w); p != nil && !p.open(q.URL) {
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	mux.HandleFunc("POST /window/web/do/{what}", func(w http.ResponseWriter, r *http.Request) {
		if p := ready(w); p != nil {
			p.do(r.PathValue("what"))
		}
	})
	mux.HandleFunc("POST /window/web/rect", func(w http.ResponseWriter, r *http.Request) {
		var q rect
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&q)
		p := ready(w)
		if p == nil {
			return
		}
		p.mu.Lock()
		p.at = q
		p.mu.Unlock()
		p.invoke(p.place)
	})
	// Lire une vidéo de la liste : sur la télé choisie, ou sur ce PC ({"here": true}, ou sans télé).
	mux.HandleFunc("POST /window/web/play", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			URL  string
			Here bool
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q)
		p := ready(w)
		if p == nil {
			return
		}
		p.mu.Lock()
		var f *webFound
		for i := range p.st.Found {
			if p.st.Found[i].URL == q.URL {
				f = &p.st.Found[i]
			}
		}
		var v control.WebVideo
		if f != nil {
			v = control.WebVideo{URL: f.URL, Page: p.st.URL, Title: p.st.Title, Image: p.st.Image, HLS: f.HLS, Here: q.Here,
				Headers: headers(f.URL, p.st.URL, p.ua, p.cookie), Meta: p.meta}
		}
		p.mu.Unlock()
		if f == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		text, code := p.play(v)
		if code == "" {
			p.do("pause")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": code == "", "text": text, "code": code})
	})
	mux.HandleFunc("POST /window/web/outside", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ URL string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q)
		p := ready(w)
		if p != nil && (!webAddress(q.URL) || p.outside(q.URL) != nil) {
			w.WriteHeader(http.StatusBadRequest)
		}
	})
}

// webView2Fail : le genre d'échec d'une page sous Windows (COREWEBVIEW2_WEB_ERROR_STATUS), comme sur le téléphone ;
// vide si ce n'en est pas un (chargement remplacé par un autre ou arrêté, téléchargement…).
func webView2Fail(status int32) string {
	switch status {
	case 1, 2, 3, 4, 5: // certificat
		return "ssl"
	case 7:
		return "timeout"
	case 11: // DISCONNECTED
		return "offline"
	case 13: // HOST_NAME_NOT_RESOLVED
		return "notfound"
	case 0, 9, 14, 17, 18: // inconnu, interrompu, annulé, identifiants demandés
		return ""
	}
	return "other"
}

// cocoaFail : le genre d'échec d'une page sous macOS (NSError de WebKit), comme sur le téléphone ; vide si ce n'en est
// pas un.
func cocoaFail(domain string, code int) string {
	switch domain {
	case "NSURLErrorDomain":
		switch {
		case code == -999: // annulé : remplacé par un autre chargement
			return ""
		case code == -1009 || code == -1005 || code == -1018 || code == -1020: // pas de réseau
			return "offline"
		case code == -1003 || code == -1006: // nom introuvable
			return "notfound"
		case code == -1001:
			return "timeout"
		case code <= -1200 && code >= -1206: // connexion sécurisée, certificats
			return "ssl"
		}
	case "WebKitErrorDomain":
		switch code {
		case 100, 102, 204: // type non affichable (pas de téléchargement), refusé ici, lu par un module
			return ""
		}
	}
	return "other"
}
