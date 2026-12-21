package main

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Page de site qui ne s'ouvre pas (Linux) : au lieu de la page d'erreur de WebKit, sans barre ni moyen de revenir
// (un écran presque noir), la fenêtre revient à l'accueil du navigateur, qui dit ce qui se passe et propose de
// réessayer, comme le téléphone.

var failLib struct {
	once                    sync.Once
	ok                      bool
	firstChild, nextSibling func(uintptr) uintptr
	isA                     func(uintptr, uintptr) int32
	viewType                func() uintptr
	connect                 func(uintptr, string, uintptr, uintptr, uintptr, int32) uint64
	quark                   func(uint32) string
	strlen                  func(unsafe.Pointer) int
}

func loadFailLib() {
	gtk, err1 := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	gobj, err2 := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	glib, err3 := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	wk, err4 := purego.Dlopen("libwebkitgtk-6.0.so.4", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return
	}
	purego.RegisterLibFunc(&failLib.firstChild, gtk, "gtk_widget_get_first_child")
	purego.RegisterLibFunc(&failLib.nextSibling, gtk, "gtk_widget_get_next_sibling")
	purego.RegisterLibFunc(&failLib.isA, gobj, "g_type_check_instance_is_a")
	purego.RegisterLibFunc(&failLib.connect, gobj, "g_signal_connect_data")
	purego.RegisterLibFunc(&failLib.quark, glib, "g_quark_to_string")
	purego.RegisterLibFunc(&failLib.strlen, glib, "strlen")
	purego.RegisterLibFunc(&failLib.viewType, wk, "webkit_web_view_get_type")
	failLib.ok = true
}

func webViewIn(w, t uintptr) uintptr {
	if failLib.isA(w, t) != 0 {
		return w
	}
	for c := failLib.firstChild(w); c != 0; c = failLib.nextSibling(c) {
		if v := webViewIn(c, t); v != 0 {
			return v
		}
	}
	return 0
}

func goString(p unsafe.Pointer) string {
	if p == nil {
		return ""
	}
	return string(unsafe.Slice((*byte)(p), failLib.strlen(p)))
}

// watchFailures branche, une fois la vue créée, les signaux d'échec de chargement de WebKit.
func (b *browser) watchFailures(w *application.WebviewWindow) {
	var once sync.Once
	w.OnWindowEvent(events.Linux.WindowLoadStarted, func(*application.WindowEvent) {
		once.Do(func() {
			application.InvokeAsync(func() {
				failLib.once.Do(loadFailLib)
				p := w.NativeWindow()
				if !failLib.ok || p == nil {
					return
				}
				v := webViewIn(uintptr(p), failLib.viewType())
				if v == 0 {
					return
				}
				// load-failed (vue, étape, adresse, erreur, données) : vrai = géré ici, WebKit ne montre rien.
				failed := purego.NewCallback(func(_ uintptr, _ int32, uri, gerr unsafe.Pointer, _ uintptr) uintptr {
					if gerr == nil {
						return 0
					}
					domain := failLib.quark(*(*uint32)(gerr))
					code := *(*int32)(unsafe.Add(gerr, 4))
					kind := failKind(domain, code, goString(*(*unsafe.Pointer)(unsafe.Add(gerr, 8))))
					if kind == "" {
						return 0
					}
					go b.failed(goString(uri), kind)
					return 1
				})
				// load-failed-with-tls-errors (vue, adresse, certificat, erreurs, données)
				tls := purego.NewCallback(func(_ uintptr, uri unsafe.Pointer, _ uintptr, _ uint32, _ uintptr) uintptr {
					go b.failed(goString(uri), "ssl")
					return 1
				})
				failLib.connect(v, "load-failed", failed, 0, 0, 0)
				failLib.connect(v, "load-failed-with-tls-errors", tls, 0, 0, 0)
			})
		})
	})
}
