package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// Le navigateur, comme sur le téléphone : un écran de l'appli (frontend/browser.js), avec sa barre (accueil ou retour,
// adresse, favori, suivant, recharger), le site dessous et le bouton des vidéos repérées pour les lire sur la télé.
// Sous Linux, le site s'affiche dans une deuxième vue web posée sur la zone de contenu (web_linux.go) ; sous Windows et
// macOS, en attendant cette vue, la fenêtre va sur le site avec une barre ajoutée (browser_legacy.go).
//
// Sécurité. La page de l'appli est servie sous une adresse secrète, tirée au hasard à chaque lancement (/k/<clé>/), et
// tout ce qui agit (/api/, /window/, et les appels au « runtime » de Wails) n'est servi que sous cette adresse (voir
// guard). Un site ne connaît pas la clé : elle n'est écrite que dans l'adresse de la page de l'appli, qu'il ne peut pas
// lire (autre origine), et jamais envoyée ailleurs. Il ne peut donc rien demander au programme, même en visant
// l'adresse de l'appli depuis sa propre vue. Sans la clé, seuls les fichiers de la page (dessins, styles, scripts,
// tous publics) répondent ; la page de l'appli refuse d'être mise dans le cadre d'un site, et une réponse de /api/ ne
// peut jamais s'ouvrir comme une page. Ce que le repérage des vidéos transmet est traité comme venant d'un inconnu :
// le programme qui partage revérifie l'adresse de toute vidéo.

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

// play lit une vidéo de la page ; rend la phrase à montrer et, si la lecture n'est pas partie, le code de l'erreur
// (« lecteur_absent », « lecteur_a_choisir »… ; « echec » sans code).
func (b *browser) play(v control.WebVideo) (string, string) {
	var out struct {
		TV     string `json:"tv"`
		Player string `json:"player"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	t := b.phrases()
	if err := b.post("/api/browser/play", v, &out); err != nil {
		code := out.Error.Code
		if code == "" {
			code = "echec"
		}
		if s := t["errors."+out.Error.Code]; s != "" {
			return s, code
		}
		return t["browser.failed"], code
	}
	switch {
	case out.TV != "":
		return strings.ReplaceAll(t["browser.onTV"], "{0}", out.TV), ""
	case out.Player != "":
		return strings.ReplaceAll(t["browser.onPC"], "{0}", out.Player), ""
	}
	return t["browser.failed"], "echec"
}

// inline : la liste HLS fabriquée dans la page, servie par le relais du programme qui partage (control/inline.go) ;
// faux tant que la page n'a pas donné sa clé, ou si ce n'est pas une vidéo.
func (b *browser) inline(q control.InlineList) (control.InlineFound, bool) {
	var out control.InlineFound
	if err := b.post("/api/browser/inline", q, &out); err != nil {
		return control.InlineFound{}, false
	}
	return out, out.URL != ""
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
