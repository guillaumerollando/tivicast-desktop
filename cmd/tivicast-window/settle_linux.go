package main

import (
	"os"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Deux réglages de la fenêtre que Wails ne propose pas (Linux), posés dès que sa page commence :
//   - La molette suit la main. WebKitGTK anime chaque cran de molette (« défilement doux ») et relance l'animation à
//     chaque nouveau cran : à la molette rapide, la page reste presque sur place puis rattrape d'un coup (mesuré :
//     50 px parcourus au lieu de 600 dans les 100 premières millisecondes), ce qui donne l'impression d'un défilement
//     freiné. Comme dans les applis GNOME, la page bouge désormais tout de suite de ce que demande la molette ; le pavé
//     tactile garde son élan, qui vient de GTK et non de cette animation.
//   - Le titre. Wails ne donne pas de titre aux fenêtres sans cadre : GNOME (aperçu des fenêtres, Alt+Tab) en
//     inventait un à partir de l'identifiant de l'appli. Windows et macOS reçoivent déjà le titre par Wails.

var gtkMore struct {
	once      sync.Once
	ok        bool
	settings  func(uintptr) uintptr
	setSmooth func(uintptr, int32)
	setTitle  func(uintptr, string)
}

func loadGtkMore() {
	failLib.once.Do(loadFailLib) // fail_linux.go : bibliothèques ouvertes, recherche de la vue WebKit
	gtk, err1 := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	wk, err2 := purego.Dlopen("libwebkitgtk-6.0.so.4", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if !failLib.ok || err1 != nil || err2 != nil {
		return
	}
	purego.RegisterLibFunc(&gtkMore.settings, wk, "webkit_web_view_get_settings")
	purego.RegisterLibFunc(&gtkMore.setSmooth, wk, "webkit_settings_set_enable_smooth_scrolling")
	purego.RegisterLibFunc(&gtkMore.setTitle, gtk, "gtk_window_set_title")
	gtkMore.ok = true
}

// smoothScroll : TIVICAST_SMOOTH_SCROLL=1 garde l'animation de la molette de WebKitGTK (pour comparer) ; la vue des
// sites suit la même règle (web_linux.go).
func smoothScroll() bool { return os.Getenv("TIVICAST_SMOOTH_SCROLL") == "1" }

// settle pose le titre de la fenêtre et coupe l'animation de la molette, à chaque page qui commence.
func settle(w *application.WebviewWindow, title string) {
	smooth := smoothScroll()
	w.OnWindowEvent(events.Linux.WindowLoadCommitted, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			gtkMore.once.Do(loadGtkMore)
			p := w.NativeWindow()
			if !gtkMore.ok || p == nil {
				return
			}
			gtkMore.setTitle(uintptr(p), title)
			if v := webViewIn(uintptr(p), failLib.viewType()); v != 0 && !smooth {
				gtkMore.setSmooth(gtkMore.settings(v), 0)
			}
		})
	})
}
