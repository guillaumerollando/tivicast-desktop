package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// fakeEngine : une vue de site sans fenêtre, qui note ce qu'on lui demande.
type fakeEngine struct {
	mu    sync.Mutex
	page  pageInfo
	calls []string
	shown *rect
	full  bool
}

func (f *fakeEngine) note(c string) { f.mu.Lock(); f.calls = append(f.calls, c); f.mu.Unlock() }
func (f *fakeEngine) load(u string) { f.note("load " + u); f.mu.Lock(); f.page.URL = u; f.mu.Unlock() }
func (f *fakeEngine) back()         { f.note("back") }
func (f *fakeEngine) forward()      { f.note("forward") }
func (f *fakeEngine) reload()       { f.note("reload") }
func (f *fakeEngine) stop()         { f.note("stop") }
func (f *fakeEngine) info() pageInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.page
}
func (f *fakeEngine) run(js string) { f.note("run " + js) }
func (f *fakeEngine) show(r rect, full bool) {
	f.mu.Lock()
	f.shown, f.full = &r, full
	f.mu.Unlock()
}
func (f *fakeEngine) hide()                      { f.mu.Lock(); f.shown = nil; f.mu.Unlock() }
func (f *fakeEngine) snapshot(done func([]byte)) { done([]byte("png")) }
func (f *fakeEngine) focusApp()                  { f.note("focus") }

func (f *fakeEngine) did(c string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.calls {
		if x == c {
			return true
		}
	}
	return false
}

type testPane struct {
	*pane
	e      *fakeEngine
	mu     sync.Mutex
	js     []string
	played []control.WebVideo
}

func newTestPane(t *testing.T) *testPane {
	t.Helper()
	pushDelay, popupDelay = time.Millisecond, 20*time.Millisecond
	tp := &testPane{e: &fakeEngine{}}
	tp.pane = &pane{
		e:      tp.e,
		invoke: func(f func()) { f() },
		exec:   func(js string) { tp.mu.Lock(); tp.js = append(tp.js, js); tp.mu.Unlock() },
		play: func(v control.WebVideo) (string, bool) {
			tp.mu.Lock()
			tp.played = append(tp.played, v)
			tp.mu.Unlock()
			return "Sur la télé", true
		},
		outside: func(string) error { return nil },
	}
	return tp
}

// sent attend un appel de la page de l'appli qui contient want.
func (tp *testPane) sent(t *testing.T, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		tp.mu.Lock()
		for _, js := range tp.js {
			if strings.Contains(js, want) {
				tp.mu.Unlock()
				return
			}
		}
		tp.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("la page n'a pas reçu %q : %q", want, tp.js)
}

func TestAdressesDuSite(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://www.arte.tv/fr/": true, "http://exemple.fr/a#b": true,
		"file:///etc/passwd": false, "javascript:alert(1)": false, "https://": false, "/k/cle/": false,
		"https://x.fr/" + strings.Repeat("a", 9000): false,
	} {
		if webAddress(u) != ok {
			t.Errorf("webAddress(%.40q) = %v", u, !ok)
		}
	}
	for u, ok := range map[string]bool{
		"https://a.fr": true, "HTTP://a.fr": true, "about:blank": true, "blob:https://a.fr/1": true, "data:text/html,x": true,
		"file:///C:/": false, "ms-settings:": false, "wails://localhost/": false, "mailto:a@b.fr": false, "": false,
	} {
		if navAllowed(u) != ok {
			t.Errorf("navAllowed(%q) = %v", u, !ok)
		}
	}
}

func TestOuvrirEtVideosReperees(t *testing.T) {
	tp := newTestPane(t)
	if tp.open("file:///etc/passwd") || tp.e.did("load file:///etc/passwd") {
		t.Fatal("une adresse qui n'est pas une page web s'ouvre")
	}
	if !tp.open("https://www.arte.tv/fr/videos/1/") || !tp.e.did("load https://www.arte.tv/fr/videos/1/") {
		t.Fatal("la page ne s'ouvre pas")
	}
	tp.refresh()
	long := strings.Repeat("é", 200)
	tp.message(`{"do":"found","cookie":"a=1","ua":"UA","found":[` +
		`{"url":"javascript:alert(1)"},{"url":"https://cdn.arte.tv/v.m3u8","hls":true,"label":"` + long + `"}]}`)
	st := tp.state()
	if len(st.Found) != 1 || st.Found[0].URL != "https://cdn.arte.tv/v.m3u8" || len(st.Found[0].Label) != 120 {
		t.Fatalf("vidéos repérées : %+v", st.Found)
	}
	tp.sent(t, `"found":[{"url":"https://cdn.arte.tv/v.m3u8"`)
	// Une autre page oublie les vidéos de la précédente et le dit au repérage.
	tp.e.load("https://www.arte.tv/fr/videos/2/")
	tp.refresh()
	if st := tp.state(); st.Found != nil || !tp.e.did("run window.__tivicast&&__tivicast.reset()") {
		t.Fatalf("la page suivante garde les vidéos : %+v", st.Found)
	}
	// Une ancre seulement : même page.
	tp.message(`{"do":"found","found":[{"url":"https://cdn.arte.tv/w.mp4"}]}`)
	tp.e.load("https://www.arte.tv/fr/videos/2/#suite")
	tp.refresh()
	if len(tp.state().Found) != 1 {
		t.Fatal("une ancre fait oublier les vidéos")
	}
	// Retour jusqu'à l'accueil du navigateur.
	tp.e.load("about:blank")
	tp.refresh()
	if st := tp.state(); st.Open || st.URL != "" {
		t.Fatalf("revenu à l'accueil, l'écran montre encore %+v", st)
	}
}

func TestMessagesDuSite(t *testing.T) {
	tp := newTestPane(t)
	tp.open("https://site.fr/")
	tp.refresh()
	for _, m := range []string{`pas du json`, `{"do":"inconnu"}`, `{"do":"found","found":` + strings.Repeat(" ", 130<<10) + `[]}`} {
		tp.message(m)
	}
	tp.message(`{"do":"page","icon":"https://site.fr/i.png","image":"file:///x.png"}`)
	tp.message(`{"do":"played"}`)
	tp.message(`{"do":"drm"}`)
	tp.message(`{"do":"broken"}`)
	st := tp.state()
	if st.Icon != "https://site.fr/i.png" || st.Image != "" || st.Played != 1 || !st.DRM || !st.Broken {
		t.Fatalf("état : %+v", st)
	}
	tp.message(`{"do":"key","what":"reload"}`)
	tp.message(`{"do":"key","what":"address"}`)
	if !tp.e.did("reload") || !tp.e.did("focus") {
		t.Fatalf("raccourcis : %q", tp.e.calls)
	}
	tp.sent(t, `webKey("address")`)
	tp.message(`{"do":"blank"}`)
	if p := tp.state().Problem; p == nil || p.Kind != "blank" {
		t.Fatalf("page vide non signalée : %+v", p)
	}
	tp.do("fresh")
	if st := tp.state(); st.Problem != nil || st.Broken {
		t.Fatalf("« Recharger la page » garde l'échec : %+v", st)
	}
}

func TestFenetresSurgissantes(t *testing.T) {
	tp := newTestPane(t)
	tp.open("https://site.fr/")
	tp.newWindow("https://lien.fr/", true)
	if !tp.e.did("load https://lien.fr/") {
		t.Fatal("un lien « nouvel onglet » cliqué ne s'ouvre pas ici")
	}
	tp.newWindow("ms-settings:", true)
	tp.newWindow("https://pub.fr/", false)
	if tp.e.did("load https://pub.fr/") || tp.state().Popup != "https://pub.fr/" {
		t.Fatal("une fenêtre ouverte par un script n'est pas bloquée et signalée")
	}
	tp.do("popup") // « Ouvrir quand même »
	if !tp.e.did("load https://pub.fr/") || tp.state().Popup != "" {
		t.Fatal("« Ouvrir quand même » n'ouvre pas la page")
	}
	tp.newWindow("https://pub2.fr/", false)
	time.Sleep(60 * time.Millisecond)
	if tp.state().Popup != "" {
		t.Fatal("le bandeau de la fenêtre bloquée ne s'en va pas")
	}
	// Blocage coupé dans le menu « ⋮ » : la fenêtre s'ouvre dans la vue.
	_ = setWebPrefs(webPrefs{Popups: false})
	defer setWebPrefs(webPrefs{Popups: true})
	tp.newWindow("https://pub3.fr/", false)
	if !tp.e.did("load https://pub3.fr/") || tp.state().Popup != "" {
		t.Fatal("blocage coupé, la fenêtre est encore bloquée")
	}
}

func TestPlaceDuSite(t *testing.T) {
	tp := newTestPane(t)
	tp.at = rect{X: 10, Y: 52, W: 800, H: 600, Show: true}
	tp.place()
	if tp.e.shown != nil {
		t.Fatal("vue montrée sans page ouverte")
	}
	tp.open("https://site.fr/")
	if r := tp.e.shown; r == nil || r.X != 10 || r.H != 600 || tp.e.full {
		t.Fatalf("vue mal posée : %+v", r)
	}
	tp.fail("https://site.fr/", "offline")
	if tp.e.shown != nil || tp.state().Problem.Kind != "offline" {
		t.Fatal("la vue reste par-dessus l'écran d'échec")
	}
	tp.fail("https://site.fr/", "") // pas un échec (chargement remplacé)
	tp.do("retry")
	if tp.state().Problem != nil || !tp.e.did("reload") {
		t.Fatal("« Réessayer » ne recharge pas")
	}
	tp.fullscreen(true)
	if !tp.e.full {
		t.Fatal("plein écran : la vue ne prend pas toute la fenêtre")
	}
	tp.fullscreen(false)
	tp.at.Show = false
	tp.place()
	if tp.e.shown != nil {
		t.Fatal("vue cachée demandée, toujours montrée")
	}
	tp.do("home")
	if st := tp.state(); st.Open || !tp.e.did("load about:blank") {
		t.Fatalf("« Accueil » : %+v", st)
	}
}

func TestRoutesDuSite(t *testing.T) {
	var current *pane
	mux := http.NewServeMux()
	paneRoutes(mux, func() *pane { return current })
	call := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	if c := call("POST", "/window/web/open", `{"url":"https://a.fr"}`).Code; c != http.StatusServiceUnavailable {
		t.Fatalf("vue pas prête : %d", c)
	}
	tp := newTestPane(t)
	current = tp.pane
	if c := call("POST", "/window/web/open", `{"url":"file:///x"}`).Code; c != http.StatusBadRequest {
		t.Fatalf("adresse refusée : %d", c)
	}
	call("POST", "/window/web/open", `{"url":"https://site.fr/page"}`)
	tp.refresh()
	call("POST", "/window/web/rect", `{"X":0,"Y":52,"W":640,"H":480,"Show":true}`)
	if tp.e.shown == nil || tp.e.shown.W != 640 {
		t.Fatal("rectangle non appliqué")
	}
	call("POST", "/window/web/rect", `{"Snap":true}`)
	tp.sent(t, "webSnap(1,true)")
	if w := call("GET", "/window/web/snap", ""); w.Body.String() != "png" || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("image du site : %q", w.Body.String())
	}
	if c := call("POST", "/window/web/play", `{"URL":"https://cdn.site.fr/v.mp4"}`).Code; c != http.StatusNotFound {
		t.Fatalf("vidéo inconnue lue : %d", c)
	}
	tp.message(`{"do":"found","cookie":"s=1","ua":"UA","found":[{"url":"https://cdn.site.fr/v.mp4"}]}`)
	w := call("POST", "/window/web/play", `{"URL":"https://cdn.site.fr/v.mp4","Here":true}`)
	if !strings.Contains(w.Body.String(), `"ok":true`) || len(tp.played) != 1 {
		t.Fatalf("lecture : %s", w.Body.String())
	}
	v := tp.played[0]
	if v.Page != "https://site.fr/page" || !v.Here || v.Headers["Cookie"] != "s=1" || v.Headers["User-Agent"] != "UA" {
		t.Fatalf("vidéo envoyée : %+v", v)
	}
	if !tp.e.did("run window.__tivicast&&__tivicast.pause()") {
		t.Fatal("le lecteur du site continue derrière la télé")
	}
	call("POST", "/window/web/do/back", "")
	if tp.e.did("back") {
		t.Fatal("retour sans page précédente")
	}
	if c := call("POST", "/window/web/outside", `{"URL":"javascript:x"}`).Code; c != http.StatusBadRequest {
		t.Fatalf("ouvrir ailleurs une adresse qui n'est pas web : %d", c)
	}
}

func TestEchecsDesPages(t *testing.T) {
	for status, want := range map[int32]string{0: "", 2: "ssl", 7: "timeout", 11: "offline", 13: "notfound", 14: "", 12: "other"} {
		if got := webView2Fail(status); got != want {
			t.Errorf("webView2Fail(%d) = %q, voulu %q", status, got, want)
		}
	}
	for _, c := range []struct {
		domain string
		code   int
		want   string
	}{
		{"NSURLErrorDomain", -999, ""}, {"NSURLErrorDomain", -1009, "offline"}, {"NSURLErrorDomain", -1003, "notfound"},
		{"NSURLErrorDomain", -1001, "timeout"}, {"NSURLErrorDomain", -1202, "ssl"}, {"NSURLErrorDomain", -1004, "other"},
		{"WebKitErrorDomain", 102, ""}, {"WebKitErrorDomain", 101, "other"},
	} {
		if got := cocoaFail(c.domain, c.code); got != c.want {
			t.Errorf("cocoaFail(%s, %d) = %q, voulu %q", c.domain, c.code, got, c.want)
		}
	}
}
