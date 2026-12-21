package main

import (
	"encoding/json"
	"net/http"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Le haut des fenêtres : comme Chrome, l'appli y met son propre en-tête, sombre, au lieu de la barre du système.
//   - Linux et Windows : fenêtre sans cadre ; la page dessine les boutons réduire / agrandir / fermer (ronds à la façon
//     de GNOME, rectangulaires à la façon de Windows 11). On déplace la fenêtre par l'en-tête (--wails-draggable: drag)
//     et on l'agrandit d'un double-clic ; les bords restent tirables (le « runtime » de Wails dans la page principale,
//     browser.js dans le navigateur).
//   - macOS : barre du système transparente ; ses pastilles de couleur restent en haut à gauche, sur notre en-tête.

// framed ajoute aux options d'une fenêtre ce qu'il faut pour ce haut de fenêtre.
func framed(o application.WebviewWindowOptions) application.WebviewWindowOptions {
	o.Frameless = runtime.GOOS != "darwin"
	o.Mac.TitleBar = application.MacTitleBarHidden
	return o
}

// frame : ce que la page sait de son haut de fenêtre.
type frame struct {
	OS        string `json:"os"`
	Maximised bool   `json:"maximised"`
}

// windowDo exécute un ordre de bouton de fenêtre et rend l'état qui en résulte.
func windowDo(w application.Window, what string) frame {
	switch what {
	case "minimise":
		w.Minimise()
	case "maximise":
		w.ToggleMaximise()
	case "close":
		w.Close()
		return frame{OS: runtime.GOOS}
	}
	return frame{OS: runtime.GOOS, Maximised: w.IsMaximised()}
}

// frameRoutes : les boutons de fenêtre de la page principale.
func frameRoutes(mux *http.ServeMux, win func() application.Window) {
	answer := func(w http.ResponseWriter, f frame) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(f)
	}
	mux.HandleFunc("GET /window/frame", func(w http.ResponseWriter, _ *http.Request) { answer(w, windowDo(win(), "")) })
	for _, what := range []string{"minimise", "maximise", "close"} {
		mux.HandleFunc("POST /window/"+what, func(w http.ResponseWriter, _ *http.Request) { answer(w, windowDo(win(), what)) })
	}
}
