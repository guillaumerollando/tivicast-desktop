package main

import (
	"encoding/json"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// photoPicker : POST /window/pick-photos ouvre la fenêtre de choix de fichiers du système, plusieurs à la fois, avec
// seulement les images que le programme sait lire. Le programme ne voit que les fichiers choisis.
func photoPicker(mux *http.ServeMux, win func() application.Window) {
	mux.HandleFunc("POST /window/pick-photos", func(w http.ResponseWriter, r *http.Request) {
		paths, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
			SetTitle(r.URL.Query().Get("title")).
			// Les deux casses : sur Linux, le filtre distingue « .jpg » de « .JPG ».
			AddFilter(r.URL.Query().Get("filter"), "*.jpg;*.jpeg;*.png;*.webp;*.JPG;*.JPEG;*.PNG;*.WEBP").
			AttachToWindow(win()).PromptForMultipleSelection()
		if err != nil || paths == nil {
			paths = []string{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string][]string{"paths": paths})
	})
}
