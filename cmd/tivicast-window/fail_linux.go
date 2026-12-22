package main

import (
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Outils GTK communs (vue WebKit de la fenêtre, chaînes de GLib) et genre d'échec d'une page de site : au lieu de la page
// d'erreur de WebKit (un écran presque noir), l'écran du navigateur dit ce qui se passe et propose de réessayer, comme
// le téléphone (web_linux.go).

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
