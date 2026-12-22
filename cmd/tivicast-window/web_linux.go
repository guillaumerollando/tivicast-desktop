package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// Le navigateur sous Linux, comme sur le téléphone : un écran de l'appli. Le rail, l'en-tête et la barre du navigateur
// (frontend/browser.js) restent ceux de l'appli ; le site s'affiche dans une deuxième vue WebKit, enfant de la même
// fenêtre, posée exactement sur la zone que la page de l'appli lui réserve (elle en donne le rectangle). La vue du site
// reste chargée quand on va sur un autre écran : on retrouve la page où on était, comme la vue web du téléphone.
//
//   - Fenêtre : GtkBox de Wails → GtkOverlay → [vue de l'appli] + [vue du site, par-dessus, avec des marges].
//   - Repérage des vidéos (sniff.js) : dans un monde isolé du site, qui seul parle au programme (gestionnaire de messages
//     « tivicast »). Le site ne voit ni ce script ni ce gestionnaire ; il peut au plus proposer une adresse de vidéo,
//     comme il le ferait en mettant une balise <video> dans sa page (le programme qui partage revérifie tout).
//     hook.js, dans le monde du site, lit les réponses de ses requêtes (listes HLS, configuration du lecteur d'Arte) et
//     ne fait que les signaler au monde isolé.
//   - Le site ne peut charger que des pages web : toute autre adresse (dont celles de l'appli) est refusée. Une fenêtre
//     qu'il ouvre s'ouvre ici si elle vient d'un lien cliqué, sinon elle est bloquée et signalée (« Ouvrir quand même »).
//   - Cookies et connexions : la même session WebKit que l'appli, gardée dans le dossier de données.

//go:embed sniff.js
var sniffScript string

//go:embed hook.js
var hookScript string

const world = "tivicast"

var wk struct {
	once sync.Once
	ok   bool

	overlayNew                                 func() uintptr
	overlaySetChild, overlayAdd                func(uintptr, uintptr)
	parent                                     func(uintptr) uintptr
	boxRemove, boxAppend                       func(uintptr, uintptr)
	setHexpand, setVexpand, setVisible         func(uintptr, int32)
	marginStart, marginEnd, marginTop, marginB func(uintptr, int32)
	width, height                              func(uintptr) int32
	grabFocus                                  func(uintptr) int32
	ref                                        func(uintptr) uintptr
	unref                                      func(uintptr)
	typeFromName                               func(string) uintptr
	newWithProps                               func(uintptr, uint32, unsafe.Pointer, unsafe.Pointer) uintptr
	valueInit                                  func(unsafe.Pointer, uintptr) uintptr
	valueSetObject                             func(unsafe.Pointer, uintptr)
	valueUnset                                 func(unsafe.Pointer)
	free                                       func(*byte)

	session, cookies          func(uintptr) uintptr
	cookieStore               func(uintptr, string, int32)
	cookiePolicy              func(uintptr, int32)
	ucmNew                    func() uintptr
	ucmType                   func() uintptr
	sessionType               func() uintptr
	scriptForWorld            func(string, int32, int32, string, uintptr, uintptr) uintptr
	scriptMain                func(string, int32, int32, uintptr, uintptr) uintptr
	addScript                 func(uintptr, uintptr)
	unrefScript               func(uintptr)
	registerHandler           func(uintptr, string, string) int32
	settingsOf                func(uintptr) uintptr
	loadURI                   func(uintptr, string)
	back, forward, reload     func(uintptr)
	terminate                 func(uintptr)
	stop                      func(uintptr)
	canBack, canForward       func(uintptr) int32
	uri, title                func(uintptr) *byte
	progress                  func(uintptr) float64
	loading                   func(uintptr) int32
	eval                      func(uintptr, string, int, string, uintptr, uintptr, uintptr, uintptr)
	ignore                    func(uintptr)
	navAction                 func(uintptr) uintptr
	actionRequest             func(uintptr) uintptr
	actionType                func(uintptr) int32
	actionGesture, actionRedi func(uintptr) int32
	requestURI                func(uintptr) *byte
	mimeSupported             func(uintptr) int32
	jsString                  func(uintptr) *byte
	snapshot                  func(uintptr, int32, int32, uintptr, uintptr, uintptr)
	snapshotEnd               func(uintptr, uintptr, uintptr) uintptr
	savePNG                   func(uintptr) uintptr
	bytesData                 func(uintptr, *uintptr) unsafe.Pointer
	bytesUnref                func(uintptr)
}

func loadWebLib() {
	failLib.once.Do(loadFailLib)
	gtk, e1 := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	gobj, e2 := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	glib, e3 := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	web, e4 := purego.Dlopen("libwebkitgtk-6.0.so.4", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	jsc, e5 := purego.Dlopen("libjavascriptcoregtk-6.0.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if !failLib.ok || e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil {
		return
	}
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{gtk, &wk.overlayNew, "gtk_overlay_new"},
		{gtk, &wk.overlaySetChild, "gtk_overlay_set_child"},
		{gtk, &wk.overlayAdd, "gtk_overlay_add_overlay"},
		{gtk, &wk.parent, "gtk_widget_get_parent"},
		{gtk, &wk.boxRemove, "gtk_box_remove"},
		{gtk, &wk.boxAppend, "gtk_box_append"},
		{gtk, &wk.setHexpand, "gtk_widget_set_hexpand"},
		{gtk, &wk.setVexpand, "gtk_widget_set_vexpand"},
		{gtk, &wk.setVisible, "gtk_widget_set_visible"},
		{gtk, &wk.marginStart, "gtk_widget_set_margin_start"},
		{gtk, &wk.marginEnd, "gtk_widget_set_margin_end"},
		{gtk, &wk.marginTop, "gtk_widget_set_margin_top"},
		{gtk, &wk.marginB, "gtk_widget_set_margin_bottom"},
		{gtk, &wk.width, "gtk_widget_get_width"},
		{gtk, &wk.height, "gtk_widget_get_height"},
		{gtk, &wk.grabFocus, "gtk_widget_grab_focus"},
		{gobj, &wk.ref, "g_object_ref"},
		{gobj, &wk.unref, "g_object_unref"},
		{gobj, &wk.typeFromName, "g_type_from_name"},
		{gobj, &wk.newWithProps, "g_object_new_with_properties"},
		{gobj, &wk.valueInit, "g_value_init"},
		{gobj, &wk.valueSetObject, "g_value_set_object"},
		{gobj, &wk.valueUnset, "g_value_unset"},
		{glib, &wk.free, "g_free"},
		{web, &wk.session, "webkit_web_view_get_network_session"},
		{web, &wk.cookies, "webkit_network_session_get_cookie_manager"},
		{web, &wk.cookieStore, "webkit_cookie_manager_set_persistent_storage"},
		{web, &wk.cookiePolicy, "webkit_cookie_manager_set_accept_policy"},
		{web, &wk.ucmNew, "webkit_user_content_manager_new"},
		{web, &wk.ucmType, "webkit_user_content_manager_get_type"},
		{web, &wk.sessionType, "webkit_network_session_get_type"},
		{web, &wk.scriptForWorld, "webkit_user_script_new_for_world"},
		{web, &wk.scriptMain, "webkit_user_script_new"},
		{web, &wk.addScript, "webkit_user_content_manager_add_script"},
		{web, &wk.unrefScript, "webkit_user_script_unref"},
		{web, &wk.registerHandler, "webkit_user_content_manager_register_script_message_handler"},
		{web, &wk.settingsOf, "webkit_web_view_get_settings"},
		{web, &wk.loadURI, "webkit_web_view_load_uri"},
		{web, &wk.back, "webkit_web_view_go_back"},
		{web, &wk.forward, "webkit_web_view_go_forward"},
		{web, &wk.reload, "webkit_web_view_reload"},
		{web, &wk.terminate, "webkit_web_view_terminate_web_process"},
		{web, &wk.stop, "webkit_web_view_stop_loading"},
		{web, &wk.canBack, "webkit_web_view_can_go_back"},
		{web, &wk.canForward, "webkit_web_view_can_go_forward"},
		{web, &wk.uri, "webkit_web_view_get_uri"},
		{web, &wk.title, "webkit_web_view_get_title"},
		{web, &wk.progress, "webkit_web_view_get_estimated_load_progress"},
		{web, &wk.loading, "webkit_web_view_is_loading"},
		{web, &wk.eval, "webkit_web_view_evaluate_javascript"},
		{web, &wk.ignore, "webkit_policy_decision_ignore"},
		{web, &wk.navAction, "webkit_navigation_policy_decision_get_navigation_action"},
		{web, &wk.actionRequest, "webkit_navigation_action_get_request"},
		{web, &wk.actionType, "webkit_navigation_action_get_navigation_type"},
		{web, &wk.actionGesture, "webkit_navigation_action_is_user_gesture"},
		{web, &wk.actionRedi, "webkit_navigation_action_is_redirect"},
		{web, &wk.requestURI, "webkit_uri_request_get_uri"},
		{web, &wk.mimeSupported, "webkit_response_policy_decision_is_mime_type_supported"},
		{jsc, &wk.jsString, "jsc_value_to_string"},
		{web, &wk.snapshot, "webkit_web_view_get_snapshot"},
		{web, &wk.snapshotEnd, "webkit_web_view_get_snapshot_finish"},
		{gtk, &wk.savePNG, "gdk_texture_save_to_png_bytes"},
		{glib, &wk.bytesData, "g_bytes_get_data"},
		{glib, &wk.bytesUnref, "g_bytes_unref"},
	} {
		purego.RegisterLibFunc(f.fn, f.lib, f.name)
	}
	wk.ok = true
}

func cstr(p *byte) string { return goString(unsafe.Pointer(p)) }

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
	Open     bool        `json:"open"` // une page est ouverte (sinon l'accueil du navigateur)
	URL      string      `json:"url"`
	Title    string      `json:"title"`
	Progress float64     `json:"progress"`
	Loading  bool        `json:"loading"`
	Back     bool        `json:"back"`
	Forward  bool        `json:"forward"`
	Found    []webFound  `json:"found"`
	Problem  *webProblem `json:"problem"`
	Popup    string      `json:"popup"`  // fenêtre surgissante bloquée
	Broken   bool        `json:"broken"` // une vidéo lancée dans la page n'a pas pu se lire (modules manquants)
	DRM      bool        `json:"drm"`
	Played   int         `json:"played"` // augmente à chaque vidéo lancée par l'utilisateur dans la page
	Icon     string      `json:"icon"`
	Image    string      `json:"image"`
	Full     bool        `json:"full"` // vidéo du site en plein écran
}

type webProblem struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

// rect : la place du site dans la fenêtre, en pixels de la page de l'appli. Snap : un menu de l'appli va passer
// dessus ; la page reçoit d'abord une image du site (webSnap) à montrer à sa place, puis demande de le cacher.
type rect struct {
	X, Y, W, H float64
	Show, Snap bool
}

type siteView struct {
	b            *browser
	app, overlay uintptr // vue de l'appli, GtkOverlay
	view         uintptr // vue du site
	mu           sync.Mutex
	st           webState
	cookie, ua   string
	page         string // adresse sans ancre : une autre page oublie les vidéos de la précédente
	shown        string // adresse de la vue à la dernière lecture
	at           rect
	pushing      bool
	snap         []byte // image du site, montrée par la page pendant qu'un menu passe dessus
	snaps        int
	popupTimer   *time.Timer
}

var sites *siteView

// attach : la fenêtre de l'appli reçoit sa vue de site dès que sa page est chargée.
func (b *browser) attach(w *application.WebviewWindow) {
	b.win = w
	var once sync.Once
	w.OnWindowEvent(events.Linux.WindowLoadFinished, func(*application.WindowEvent) {
		once.Do(func() { application.InvokeAsync(func() { b.buildSite(w) }) })
	})
}

func (b *browser) rawMessage() func(application.Window, string, *application.OriginInfo) { return nil }

func (b *browser) buildSite(w *application.WebviewWindow) {
	wk.once.Do(loadWebLib)
	p := w.NativeWindow()
	if !wk.ok || p == nil {
		return
	}
	app := webViewIn(uintptr(p), failLib.viewType())
	box := uintptr(0)
	if app != 0 {
		box = wk.parent(app)
	}
	if box == 0 {
		return
	}
	s := &siteView{b: b, app: app}
	// La vue de l'appli passe dans un GtkOverlay, à la même place.
	wk.ref(app)
	wk.boxRemove(box, app)
	s.overlay = wk.overlayNew()
	wk.overlaySetChild(s.overlay, app)
	wk.setHexpand(s.overlay, 1)
	wk.setVexpand(s.overlay, 1)
	wk.boxAppend(box, s.overlay)
	wk.unref(app)

	session := wk.session(app)
	// Les connexions aux sites durent d'un lancement à l'autre, comme sur le téléphone (cookies tiers acceptés aussi).
	if dir := filepath.Join(b.dir, "navigateur"); os.MkdirAll(dir, 0o700) == nil {
		cm := wk.cookies(session)
		wk.cookieStore(cm, filepath.Join(dir, "cookies.sqlite"), 1) // WEBKIT_COOKIE_PERSISTENT_STORAGE_SQLITE
		wk.cookiePolicy(cm, 0)                                      // WEBKIT_COOKIE_POLICY_ACCEPT_ALWAYS
	}
	ucm := wk.ucmNew()
	// Monde du site : seulement la lecture des réponses ; monde isolé : le repérage, qui parle au programme.
	hook := wk.scriptMain(hookScript, 0, 0, 0, 0)
	wk.addScript(ucm, hook)
	wk.unrefScript(hook)
	sniff := wk.scriptForWorld(sniffScript, 0, 0, world, 0, 0)
	wk.addScript(ucm, sniff)
	wk.unrefScript(sniff)
	wk.registerHandler(ucm, world, world)
	s.view = newWebView(ucm, session)
	if !smoothScroll() {
		gtkMore.once.Do(loadGtkMore)
		if gtkMore.ok {
			gtkMore.setSmooth(gtkMore.settings(s.view), 0)
		}
	}
	wk.setVisible(s.view, 0)
	wk.overlayAdd(s.overlay, s.view)
	s.connect(ucm)
	wk.grabFocus(app)
	sites = s
}

// newWebView : une vue WebKit avec ses scripts et la session donnée (propriétés fixées à la création).
func newWebView(ucm, session uintptr) uintptr {
	type gvalue [3]uint64
	var vals [2]gvalue
	names := [2]*byte{&[]byte("user-content-manager\x00")[0], &[]byte("network-session\x00")[0]}
	wk.valueInit(unsafe.Pointer(&vals[0]), wk.ucmType())
	wk.valueSetObject(unsafe.Pointer(&vals[0]), ucm)
	wk.valueInit(unsafe.Pointer(&vals[1]), wk.sessionType())
	wk.valueSetObject(unsafe.Pointer(&vals[1]), session)
	v := wk.newWithProps(failLib.viewType(), 2, unsafe.Pointer(&names[0]), unsafe.Pointer(&vals[0]))
	wk.valueUnset(unsafe.Pointer(&vals[0]))
	wk.valueUnset(unsafe.Pointer(&vals[1]))
	return v
}

// Les rappels de GTK : créés une seule fois (purego en a un nombre limité), pour l'unique vue du site.
var (
	cbNotify, cbLoad, cbFailed, cbTLS, cbPolicy, cbMessage, cbFull, cbUnfull, cbCrash, cbSnap uintptr
)

func (s *siteView) connect(ucm uintptr) {
	cbNotify = purego.NewCallback(func(_, _, _ uintptr) uintptr { s.refresh(); return 0 })
	cbLoad = purego.NewCallback(func(_, event, _ uintptr) uintptr {
		if event == 0 { // WEBKIT_LOAD_STARTED : un nouvel essai efface l'échec précédent
			s.mu.Lock()
			s.st.Problem = nil
			s.mu.Unlock()
		}
		s.refresh()
		return 0
	})
	cbFailed = purego.NewCallback(func(_, _ uintptr, uri, gerr unsafe.Pointer, _ uintptr) uintptr {
		if gerr == nil {
			return 0
		}
		domain := failLib.quark(*(*uint32)(gerr))
		code := *(*int32)(unsafe.Add(gerr, 4))
		kind := failKind(domain, code, goString(*(*unsafe.Pointer)(unsafe.Add(gerr, 8))))
		if kind == "" {
			return 0
		}
		s.fail(goString(uri), kind)
		return 1
	})
	cbTLS = purego.NewCallback(func(_ uintptr, uri unsafe.Pointer, _ uintptr, _ uint32, _ uintptr) uintptr {
		s.fail(goString(uri), "ssl")
		return 1
	})
	cbPolicy = purego.NewCallback(func(_, decision, kind, _ uintptr) uintptr { return s.decide(decision, kind) })
	cbMessage = purego.NewCallback(func(_, value, _ uintptr) uintptr {
		p := wk.jsString(value)
		msg := cstr(p)
		wk.free(p)
		s.message(msg)
		return 0
	})
	cbFull = purego.NewCallback(func(_, _ uintptr) uintptr { s.fullscreen(true); return 0 })
	cbUnfull = purego.NewCallback(func(_, _ uintptr) uintptr { s.fullscreen(false); return 0 })
	cbCrash = purego.NewCallback(func(_, reason, _ uintptr) uintptr {
		if reason == webTerminatedByAPI { // « fresh » : arrêt voulu, la page se recharge aussitôt
			return 0
		}
		s.mu.Lock()
		u := s.st.URL
		s.mu.Unlock()
		s.fail(u, "other")
		return 0
	})
	cbSnap = purego.NewCallback(func(_, result, _ uintptr) uintptr { s.snapped(result); return 0 })
	c := failLib.connect
	for _, n := range []string{"notify::uri", "notify::title", "notify::estimated-load-progress", "notify::is-loading"} {
		c(s.view, n, cbNotify, 0, 0, 0)
	}
	c(s.view, "load-changed", cbLoad, 0, 0, 0)
	c(s.view, "load-failed", cbFailed, 0, 0, 0)
	c(s.view, "load-failed-with-tls-errors", cbTLS, 0, 0, 0)
	c(s.view, "decide-policy", cbPolicy, 0, 0, 0)
	c(s.view, "enter-fullscreen", cbFull, 0, 0, 0)
	c(s.view, "leave-fullscreen", cbUnfull, 0, 0, 0)
	c(s.view, "web-process-terminated", cbCrash, 0, 0, 0)
	c(ucm, "script-message-received::"+world, cbMessage, 0, 0, 0)
}

func webAddress(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != "" && len(u) <= 8<<10
}

// decide : ce que le site a le droit d'ouvrir. Vrai : décidé ici.
func (s *siteView) decide(decision, kind uintptr) uintptr {
	switch kind {
	case 0, 1: // WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION, NEW_WINDOW_ACTION
		a := wk.navAction(decision)
		to := cstr(wk.requestURI(wk.actionRequest(a)))
		scheme, _, _ := strings.Cut(to, ":")
		if kind == 0 {
			switch strings.ToLower(scheme) {
			case "http", "https", "about", "blob", "data":
				return 0
			}
			wk.ignore(decision) // l'appli, des fichiers du PC, d'autres programmes : jamais
			return 1
		}
		wk.ignore(decision)
		if !webAddress(to) {
			return 1
		}
		// Lien « nouvel onglet » cliqué : il s'ouvre ici. Fenêtre ouverte par un script (pub) : bloquée, signalée.
		if wk.actionType(a) == 0 && wk.actionGesture(a) != 0 { // WEBKIT_NAVIGATION_TYPE_LINK_CLICKED
			wk.loadURI(s.view, to)
			return 1
		}
		s.mu.Lock()
		s.st.Popup = to
		if s.popupTimer != nil {
			s.popupTimer.Stop()
		}
		s.popupTimer = time.AfterFunc(6*time.Second, func() {
			s.mu.Lock()
			s.st.Popup = ""
			s.mu.Unlock()
			s.push()
		})
		s.mu.Unlock()
		s.push()
		return 1
	case 2: // WEBKIT_POLICY_DECISION_TYPE_RESPONSE : pas de téléchargement
		if wk.mimeSupported(decision) == 0 {
			wk.ignore(decision)
			return 1
		}
	}
	return 0
}

// refresh relit l'état de la vue (fil de GTK).
func (s *siteView) refresh() {
	u := cstr(wk.uri(s.view))
	s.mu.Lock()
	prev := s.shown
	s.shown = u
	if s.st.Open && u == "about:blank" && webAddress(prev) { // revenu en arrière jusqu'à l'accueil du navigateur
		s.st = webState{Played: s.st.Played}
		s.page = ""
	}
	if s.st.Open && webAddress(u) {
		s.st.URL = u
		if page, _, _ := strings.Cut(u, "#"); page != s.page {
			if s.page != "" {
				s.forget()
			}
			s.page = page
		}
	}
	s.st.Title = cstr(wk.title(s.view))
	s.st.Progress = wk.progress(s.view)
	s.st.Loading = wk.loading(s.view) != 0
	s.st.Back, s.st.Forward = wk.canBack(s.view) != 0, wk.canForward(s.view) != 0
	s.mu.Unlock()
	s.push()
}

// forget : nouvelle page, on oublie ce qui venait de la précédente (s.mu tenu).
func (s *siteView) forget() {
	s.st.Found, s.st.Broken, s.st.DRM, s.st.Icon, s.st.Image = nil, false, false, "", ""
	s.cookie = ""
	wk.eval(s.view, "window.__tivicast&&__tivicast.reset()", -1, world, 0, 0, 0, 0)
}

func (s *siteView) fail(address, kind string) {
	if !webAddress(address) {
		return
	}
	s.mu.Lock()
	if s.st.Open {
		if page, _, _ := strings.Cut(address, "#"); page != s.page {
			s.forget()
			s.page = page
		}
		s.st.Problem = &webProblem{Kind: kind, URL: address}
	}
	s.mu.Unlock()
	s.place()
	s.push()
}

// webTerminatedByAPI : WEBKIT_WEB_PROCESS_TERMINATED_BY_API (le processus de la page arrêté par nous).
const webTerminatedByAPI = 2

func (s *siteView) fullscreen(on bool) {
	s.mu.Lock()
	s.st.Full = on
	s.mu.Unlock()
	s.place()
	s.push()
}

// message : ce que le repérage envoie (monde isolé de la page ; le site peut tout au plus y proposer des vidéos).
func (s *siteView) message(msg string) {
	if len(msg) > 128<<10 {
		return
	}
	var q struct {
		Do, What, Icon, Image, Cookie, UA string
		Found                             []webFound
	}
	if json.Unmarshal([]byte(msg), &q) != nil {
		return
	}
	s.mu.Lock()
	switch q.Do {
	case "found":
		var list []webFound
		for _, f := range q.Found {
			if webAddress(f.URL) && len(list) < 15 {
				f.Label, f.Host = clip(f.Label, 120), clip(f.Host, 80)
				list = append(list, f)
			}
		}
		s.st.Found, s.cookie, s.ua = list, clip(q.Cookie, 8<<10), clip(q.UA, 400)
	case "page":
		s.st.Icon, s.st.Image = webOrEmpty(q.Icon), webOrEmpty(q.Image)
	case "played":
		s.st.Played++
	case "broken":
		s.st.Broken = true
	case "drm":
		s.st.DRM = true
	case "blank":
		if s.st.Open && s.st.Problem == nil && webAddress(s.st.URL) {
			s.st.Problem = &webProblem{Kind: "blank", URL: s.st.URL}
		}
	case "key": // raccourci tapé dans le site, pour la barre de l'appli
		switch q.What {
		case "address", "escape":
			if q.What == "address" {
				wk.grabFocus(s.app)
			}
			s.mu.Unlock()
			what, _ := json.Marshal(q.What)
			go s.b.win.ExecJS("window.webKey&&webKey(" + string(what) + ")")
			return
		case "back":
			wk.back(s.view)
		case "forward":
			wk.forward(s.view)
		case "reload":
			wk.reload(s.view)
		}
	}
	s.mu.Unlock()
	s.place()
	s.push()
}

func clip(t string, n int) string {
	if len(t) > n {
		return t[:n]
	}
	return t
}

func webOrEmpty(u string) string {
	if webAddress(u) {
		return u
	}
	return ""
}

// push envoie l'état à la page de l'appli, regroupé (une page qui charge change d'état sans arrêt).
func (s *siteView) push() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pushing {
		return
	}
	s.pushing = true
	time.AfterFunc(60*time.Millisecond, func() {
		s.mu.Lock()
		s.pushing = false
		st, _ := json.Marshal(s.st)
		s.mu.Unlock()
		s.b.win.ExecJS("window.webState&&webState(" + string(st) + ")")
	})
}

// place pose la vue du site sur le rectangle demandé, ou la cache (fil de GTK).
func (s *siteView) place() {
	s.mu.Lock()
	r, full, shown := s.at, s.st.Full, s.st.Open && s.st.Problem == nil
	s.mu.Unlock()
	if !shown || (!r.Show && !full) || (!full && (r.W < 1 || r.H < 1)) {
		wk.setVisible(s.view, 0)
		return
	}
	if full {
		r = rect{}
	}
	ow, oh := float64(wk.width(s.overlay)), float64(wk.height(s.overlay))
	px := func(v float64) int32 {
		if v < 0 || full {
			return 0
		}
		return int32(v + .5)
	}
	wk.marginStart(s.view, px(r.X))
	wk.marginTop(s.view, px(r.Y))
	wk.marginEnd(s.view, px(ow-r.X-r.W))
	wk.marginB(s.view, px(oh-r.Y-r.H))
	wk.setVisible(s.view, 1)
}

// snapped : l'image du site est prête ; la page la montre, puis demande de cacher le site.
func (s *siteView) snapped(result uintptr) {
	var png []byte
	if tex := wk.snapshotEnd(s.view, result, 0); tex != 0 {
		if b := wk.savePNG(tex); b != 0 {
			var n uintptr
			if p := wk.bytesData(b, &n); p != nil && n > 0 {
				png = append([]byte(nil), unsafe.Slice((*byte)(p), n)...)
			}
			wk.bytesUnref(b)
		}
		wk.unref(tex)
	}
	s.mu.Lock()
	s.snap = png
	s.snaps++
	n := s.snaps
	s.mu.Unlock()
	go s.b.win.ExecJS("window.webSnap&&webSnap(" + strconv.Itoa(n) + "," + strconv.FormatBool(png != nil) + ")")
}

// open charge une adresse demandée par la page de l'appli.
func (s *siteView) open(address string) bool {
	if !webAddress(address) {
		return false
	}
	s.mu.Lock()
	s.st.Open, s.st.Problem, s.st.URL = true, nil, address
	s.mu.Unlock()
	application.InvokeAsync(func() {
		wk.loadURI(s.view, address)
		s.place()
	})
	s.push()
	return true
}

func (s *siteView) do(what string) {
	application.InvokeAsync(func() {
		switch what {
		case "back": // depuis l'accueil du navigateur : retour à la page qu'on avait quittée
			if wk.canBack(s.view) != 0 {
				s.mu.Lock()
				s.st.Open = true
				s.mu.Unlock()
				wk.back(s.view)
			}
		case "forward":
			wk.forward(s.view)
		case "reload", "retry":
			s.mu.Lock()
			p := s.st.Problem
			s.st.Problem = nil
			s.mu.Unlock()
			if p != nil && p.URL != cstr(wk.uri(s.view)) {
				wk.loadURI(s.view, p.URL)
			} else {
				wk.reload(s.view)
			}
		case "fresh": // après l'installation des modules de lecture : un processus neuf, qui les voit (GStreamer
			// ne relit la liste des modules qu'à son démarrage ; un simple rechargement garde l'ancien processus).
			s.mu.Lock()
			s.st.Problem, s.st.Broken = nil, false
			s.mu.Unlock()
			u := cstr(wk.uri(s.view))
			wk.terminate(s.view)
			if webAddress(u) {
				wk.loadURI(s.view, u)
			}
		case "home": // retour à l'accueil du navigateur, comme le téléphone
			s.mu.Lock()
			s.st = webState{Played: s.st.Played}
			s.page = ""
			s.mu.Unlock()
			wk.stop(s.view)
			wk.loadURI(s.view, "about:blank")
		case "popup": // « Ouvrir quand même »
			s.mu.Lock()
			u := s.st.Popup
			s.st.Popup = ""
			s.mu.Unlock()
			if u != "" {
				wk.loadURI(s.view, u)
			}
		case "pause": // la vidéo part sur la télé : le lecteur du site ne continue pas derrière
			wk.eval(s.view, "window.__tivicast&&__tivicast.pause()", -1, world, 0, 0, 0, 0)
		case "nudge": // « Chercher encore » : le lecteur du site démarre, son coupé
			wk.eval(s.view, "window.__tivicast&&__tivicast.nudge()", -1, world, 0, 0, 0, 0)
		}
		s.place()
		s.refresh()
	})
}

// webRoutes : ce que la page de l'appli demande à la vue du site.
func (b *browser) webRoutes(mux *http.ServeMux) {
	ready := func(w http.ResponseWriter) *siteView {
		if sites == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return sites
	}
	mux.HandleFunc("GET /window/web", func(w http.ResponseWriter, _ *http.Request) {
		var st webState
		if s := sites; s != nil {
			s.mu.Lock()
			st = s.st
			s.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"embedded": true, "state": st})
	})
	mux.HandleFunc("POST /window/web/open", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ URL string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q)
		if s := ready(w); s != nil && !s.open(q.URL) {
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	mux.HandleFunc("POST /window/web/do/{what}", func(w http.ResponseWriter, r *http.Request) {
		if s := ready(w); s != nil {
			s.do(r.PathValue("what"))
		}
	})
	mux.HandleFunc("POST /window/web/rect", func(w http.ResponseWriter, r *http.Request) {
		var q rect
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&q)
		if s := ready(w); s != nil {
			if q.Snap {
				application.InvokeAsync(func() { wk.snapshot(s.view, 0, 0, 0, cbSnap, 0) }) // WEBKIT_SNAPSHOT_REGION_VISIBLE
				return
			}
			s.mu.Lock()
			s.at = q
			s.mu.Unlock()
			application.InvokeAsync(s.place)
		}
	})
	mux.HandleFunc("GET /window/web/snap", func(w http.ResponseWriter, _ *http.Request) {
		s := ready(w)
		if s == nil {
			return
		}
		s.mu.Lock()
		png := s.snap
		s.mu.Unlock()
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(png)
	})
	// Lire une vidéo de la liste : sur la télé choisie, ou sur ce PC ({"here": true}, ou sans télé).
	mux.HandleFunc("POST /window/web/play", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			URL  string
			Here bool
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q)
		s := ready(w)
		if s == nil {
			return
		}
		s.mu.Lock()
		var f *webFound
		for i := range s.st.Found {
			if s.st.Found[i].URL == q.URL {
				f = &s.st.Found[i]
			}
		}
		var v control.WebVideo
		if f != nil {
			v = control.WebVideo{URL: f.URL, Page: s.st.URL, Title: s.st.Title, Image: s.st.Image, HLS: f.HLS, Here: q.Here,
				Headers: headers(f.URL, s.st.URL, s.ua, s.cookie)}
		}
		s.mu.Unlock()
		if f == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		text, ok := b.play(v)
		if ok {
			s.do("pause")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": ok, "text": text})
	})
	mux.HandleFunc("POST /window/web/outside", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ URL string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q)
		if !webAddress(q.URL) || application.Get().Browser.OpenURL(q.URL) != nil {
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	codecRoutes(mux)
}
