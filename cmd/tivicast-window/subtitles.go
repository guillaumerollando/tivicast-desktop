package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// subtitleKinds : les sous-titres que l'écran « En cours » sait envoyer à la télé (comme le téléphone : SRT, VTT, ASS).
const subtitleKinds = "*.srt;*.vtt;*.ass;*.ssa;*.ttml;*.dfxp;*.xml"

// subtitlePicker : POST /window/pick-subtitle ouvre la fenêtre de choix de fichiers du système, pour « Ajouter un
// fichier » de sous-titres pendant une lecture sur la télé. Le programme ne voit que le fichier choisi.
func subtitlePicker(mux *http.ServeMux, win func() application.Window) {
	mux.HandleFunc("POST /window/pick-subtitle", func(w http.ResponseWriter, r *http.Request) {
		path, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
			SetTitle(r.URL.Query().Get("title")).
			AddFilter(r.URL.Query().Get("title"), subtitleKinds+";"+strings.ToUpper(subtitleKinds)).
			AttachToWindow(win()).PromptForSingleSelection()
		if err != nil {
			path = ""
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": path})
	})
}
