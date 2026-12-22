package main

import (
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Linux : « Effacer les cookies des sites » (webprefs.go) vide les cookies de la session WebKit des sites (gardés dans
// navigateur/cookies.sqlite) : on est déconnecté de tous les sites. Le reste (favoris, réglages de l'appli) ne bouge pas.
const webCanClear = true

var wdm struct {
	once             sync.Once
	ok               bool
	session, manager func(uintptr) uintptr
	clear            func(uintptr, uint32, int64, uintptr, uintptr, uintptr)
	typesType        func() uintptr
	classRef         func(uintptr) uintptr
	classUnref       func(uintptr)
	flagsByNick      func(uintptr, string) unsafe.Pointer
	cookies          uint32
	settings         func(uintptr) uintptr
	openWindows      func(uintptr, int32)
}

func loadWdm() {
	failLib.once.Do(loadFailLib)
	gobj, e1 := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	web, e2 := purego.Dlopen("libwebkitgtk-6.0.so.4", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if !failLib.ok || e1 != nil || e2 != nil {
		return
	}
	purego.RegisterLibFunc(&wdm.session, web, "webkit_web_view_get_network_session")
	purego.RegisterLibFunc(&wdm.manager, web, "webkit_network_session_get_website_data_manager")
	purego.RegisterLibFunc(&wdm.clear, web, "webkit_website_data_manager_clear")
	purego.RegisterLibFunc(&wdm.typesType, web, "webkit_website_data_types_get_type")
	purego.RegisterLibFunc(&wdm.classRef, gobj, "g_type_class_ref")
	purego.RegisterLibFunc(&wdm.classUnref, gobj, "g_type_class_unref")
	purego.RegisterLibFunc(&wdm.flagsByNick, gobj, "g_flags_get_value_by_nick")
	purego.RegisterLibFunc(&wdm.settings, web, "webkit_web_view_get_settings")
	purego.RegisterLibFunc(&wdm.openWindows, web, "webkit_settings_set_javascript_can_open_windows_automatically")
	// La valeur de « cookies » se lit dans WebKit même (elle a changé d'une version à l'autre).
	k := wdm.classRef(wdm.typesType())
	if v := wdm.flagsByNick(k, "cookies"); v != nil {
		wdm.cookies = *(*uint32)(v) // GFlagsValue.value
	}
	wdm.classUnref(k)
	wdm.ok = wdm.cookies != 0
}

// webClearCookies : vrai si l'effacement est lancé (il se fait en tâche de fond dans WebKit).
func webClearCookies() bool {
	s := sites
	if s == nil {
		return false
	}
	done := make(chan bool, 1)
	application.InvokeAsync(func() {
		wdm.once.Do(loadWdm)
		if !wdm.ok {
			done <- false
			return
		}
		m := wdm.manager(wdm.session(s.view))
		if m == 0 {
			done <- false
			return
		}
		wdm.clear(m, wdm.cookies, 0, 0, 0, 0) // timespan 0 : tout, depuis toujours
		done <- true
	})
	return <-done
}

// cbCreate : rappel de GTK, fait une seule fois (purego en a un nombre limité).
var cbCreate uintptr

// webSiteReady : la vue du site vient d'être faite (web_linux.go). Une fenêtre ouverte par un script (window.open, la
// pub qui s'ouvre au premier clic sur les sites de streaming) passe par le signal « create » de WebKit, pas par
// decide-policy : bloquée et signalée (« Ouvrir quand même »), ou ouverte dans la vue si le blocage est coupé dans le
// menu « ⋮ ». Sans ce rappel, WebKit la refusait sans rien dire, et couper le blocage n'aurait rien changé.
func webSiteReady(s *siteView) {
	wdm.once.Do(loadWdm)
	if wdm.settings == nil {
		return
	}
	wdm.openWindows(wdm.settings(s.view), 1) // y compris sans clic : elles arrivent toutes ici, et sont signalées
	if cbCreate == 0 {
		cbCreate = purego.NewCallback(func(_, action, _ uintptr) uintptr {
			to := cstr(wk.requestURI(wk.actionRequest(action)))
			if !webAddress(to) {
				return 0
			}
			s.mu.Lock()
			page := s.st.URL
			s.mu.Unlock()
			if !webPrefsNow().blocks(page) {
				wk.loadURI(s.view, to)
				return 0
			}
			s.mu.Lock()
			s.st.Popup = to
			s.st.Blocked = countBlocked(s.st.Blocked, to)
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
			return 0 // pas de nouvelle fenêtre : window.open rend null, comme un bloqueur de fenêtres
		})
	}
	failLib.connect(s.view, "create", cbCreate, 0, 0, 0)
}
