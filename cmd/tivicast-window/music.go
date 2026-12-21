package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// musicKinds : les sons que FFmpeg lit pour « Ma musique » de l'Ambiance.
const musicKinds = "*.mp3;*.m4a;*.aac;*.flac;*.ogg;*.opus;*.wav"

// musicPicker : POST /window/pick-music ouvre la fenêtre de choix de fichiers du système, plusieurs à la fois, pour
// « Ma musique » de l'Ambiance (le sélecteur audio/* du téléphone). Le programme ne voit que les fichiers choisis.
func musicPicker(mux *http.ServeMux, win func() application.Window) {
	mux.HandleFunc("POST /window/pick-music", func(w http.ResponseWriter, r *http.Request) {
		paths, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
			SetTitle(r.URL.Query().Get("title")).
			AddFilter(r.URL.Query().Get("filter"), musicKinds+";"+strings.ToUpper(musicKinds)).
			AttachToWindow(win()).PromptForMultipleSelection()
		if err != nil || paths == nil {
			paths = []string{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string][]string{"paths": paths})
	})
}
