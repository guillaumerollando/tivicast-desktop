package main

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// Le navigateur : dans la fenêtre de Tivicast elle-même. Choisir un site sur l'accueil du navigateur (frontend/browser.js)
// emmène la fenêtre sur ce site ; une barre ajoutée à chaque page (browser.js de ce dossier) garde le logo, le retour à
// Tivicast, l'adresse, les favoris, et repère les vidéos pour les lire sur la télé.
//
// Sécurité. Le site s'affiche dans la même vue que l'appli : rien ne doit lui permettre de parler au programme.
//   - La page de l'appli est servie sous une adresse secrète, tirée au hasard à chaque lancement (/k/<clé>/), et
//     tout ce qui agit (/api/, /window/, et les appels au « runtime » de Wails) n'est servi que sous cette adresse
//     (voir guard). Un site ne connaît pas la clé : elle n'est écrite que dans l'adresse de la page de l'appli, qu'il
//     ne peut pas lire (autre origine), et jamais envoyée ailleurs (aucun lien de l'appli ne mène à un site : c'est le
//     code Go qui y emmène la fenêtre).
//   - Sans la clé, seuls les fichiers de la page (dessins, styles, scripts, tous publics) répondent ; la page de l'appli
//     refuse d'être mise dans le cadre d'un site, et une réponse de /api/ ne peut jamais s'ouvrir comme une page.
//   - Les seuls messages d'un site sont ceux de la barre (« tivicast:… »), traités ici comme venant d'un inconnu :
//     proposer une vidéo à lire, une page à mettre en favori, revenir à l'appli. Le programme qui partage revérifie
//     l'adresse de toute vidéo.

//go:embed browser.js
var pageScript string

type browser struct {
	dir  string
	key  string // clé de l'adresse de la page de l'appli
	win  *application.WebviewWindow
	mu   sync.Mutex
	last time.Time
	// phrases de la barre, redemandées au plus toutes les 10 s (la langue peut changer)
	texts   map[string]string
	textsAt time.Time
}

func newBrowser(dir string) *browser {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return &browser{dir: dir, key: hex.EncodeToString(b)}
}

// app : l'adresse de la page de l'appli ; view : l'écran où l'ouvrir (« browser »), vide pour l'accueil.
func (b *browser) app(view string) string {
	u := "/k/" + b.key + "/"
	if view != "" {
		u += "#" + view
	}
	return u
}

// guard : seule la page de l'appli, sous son adresse secrète, atteint ce qui agit. La clé est retirée de l'adresse avant
// d'aller plus loin, si bien que le reste du programme ne la voit jamais.
func (b *browser) guard(next http.Handler) http.Handler {
	prefix := "/k/" + b.key
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY") // la page de l'appli jamais dans le cadre d'un site
		h.Set("X-Content-Type-Options", "nosniff")
		p := path.Clean("/" + r.URL.Path)
		rest, keyed := strings.CutPrefix(p, prefix)
		if keyed && (rest == "" || rest[0] == '/') {
			if rest == "" {
				rest = "/"
			}
			p = rest
		} else if keyed = false; !public(r.Method, p) {
			http.Error(w, "", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(p, "/api/") {
			// Une réponse de l'API n'est jamais une page : ouverte comme telle, rien n'y tournerait.
			h.Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
		}
		r.URL.Path, r.URL.RawPath = p, ""
		next.ServeHTTP(w, r)
	})
}

// public : ce qui répond sans la clé, les fichiers de la page (tous embarqués dans le programme, sans rien de personnel).
func public(method, p string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	switch {
	case p == "/wails/runtime.js" || p == "/wails/transport.js":
		return true
	case strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/window/") || strings.HasPrefix(p, "/wails/") || strings.HasPrefix(p, "/k/"):
		return false
	}
	return true
}

// attach branche le navigateur sur la fenêtre de l'appli : la barre est ajoutée à chaque page d'un site.
func (b *browser) attach(w *application.WebviewWindow) {
	b.win = w
	b.watchFailures(w)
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

// failKind : le genre d'échec d'une page, comme sur le téléphone ; vide si ce n'en est pas un (chargement remplacé
// par un autre, téléchargement…).
func failKind(domain string, code int32, message string) string {
	switch {
	case domain == "WebKitNetworkError" && code == 302, domain == "WebKitPolicyError", domain == "WebKitPluginError",
		domain == "WebKitDownloadError", domain == "WebKitMediaError":
		return ""
	case domain == "g-resolver-error-quark":
		if strings.Contains(message, "Temporary failure") {
			return "offline"
		}
		return "notfound"
	case domain == "g-io-error-quark" && code == 24: // G_IO_ERROR_TIMED_OUT
		return "timeout"
	case domain == "g-io-error-quark" && (code == 25 || code == 28): // G_IO_ERROR_HOST_NOT_FOUND, NETWORK_UNREACHABLE
		return "offline"
	case domain == "g-tls-error-quark":
		return "ssl"
	}
	return "other"
}

// failed : la page n'a pas pu s'ouvrir ; retour à l'accueil du navigateur, qui le dit et propose de réessayer.
func (b *browser) failed(address, kind string) {
	if u, err := url.Parse(address); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return
	}
	b.win.SetURL(b.app("browser") + "?" + url.Values{"err": {kind}, "u": {address}}.Encode())
}

// inject ajoute la barre à la page en cours. Dans la page de l'appli, le script s'arrête tout de suite.
func (b *browser) inject() {
	texts, _ := json.Marshal(b.phrases())
	goos, _ := json.Marshal(runtime.GOOS)
	b.win.ExecJS(strings.Replace(pageScript, `/*TEXTES*/{}, ""`, string(texts)+", "+string(goos), 1))
}

func (b *browser) phrases() map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.texts == nil || time.Since(b.textsAt) > 10*time.Second {
		var info struct {
			Texts map[string]string `json:"texts"`
		}
		if b.get("/api/browser", &info) == nil {
			b.texts, b.textsAt = info.Texts, time.Now()
		}
	}
	return b.texts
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
			go b.play(win, control.WebVideo{URL: q.URL, Page: q.Page, Title: q.Title, Image: q.Image, HLS: q.HLS, Here: q.Here,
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

func (b *browser) play(win application.Window, v control.WebVideo) {
	var out struct {
		TV     string `json:"tv"`
		Player string `json:"player"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	t := b.phrases()
	text := t["browser.failed"]
	if err := b.post("/api/browser/play", v, &out); err == nil {
		switch {
		case out.TV != "":
			text = strings.ReplaceAll(t["browser.onTV"], "{0}", out.TV)
		case out.Player != "":
			text = strings.ReplaceAll(t["browser.onPC"], "{0}", out.Player)
		}
	} else if s := t["errors."+out.Error.Code]; s != "" {
		text = s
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
