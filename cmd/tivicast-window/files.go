package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// filePicker : POST /window/pick-video ouvre la fenêtre de choix de fichiers du système pour « Fichiers » de l'accueil :
// une vidéo ou un son, comme le sélecteur du téléphone (video/*, audio/*). Le programme ne voit que le fichier choisi.
func filePicker(mux *http.ServeMux, win func() application.Window) {
	mux.HandleFunc("POST /window/pick-video", func(w http.ResponseWriter, r *http.Request) {
		var pattern []string
		for _, ext := range strings.Split("mp4 m4v mkv avi ts m2ts webm mov mpg mpeg ogv flv wmv 3gp mp3 m4a aac flac wav ogg opus", " ") {
			pattern = append(pattern, "*."+ext, "*."+strings.ToUpper(ext)) // sur Linux, le filtre distingue « .mkv » de « .MKV »
		}
		p, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
			SetTitle(r.URL.Query().Get("title")).
			AddFilter(r.URL.Query().Get("filter"), strings.Join(pattern, ";")).
			AttachToWindow(win()).PromptForSingleSelection()
		if err != nil {
			p = ""
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": p})
	})
}
