package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// L'album prend, comme le sélecteur du téléphone, les photos et les vidéos (formats de internal/photos).
const albumKinds = "*.jpg;*.jpeg;*.png;*.webp;*.mp4;*.m4v;*.mov;*.mkv;*.webm;*.avi;*.3gp"

// photoPicker : POST /window/pick-photos ouvre la fenêtre de choix de fichiers du système, plusieurs à la fois, avec
// seulement les photos et vidéos que l'album sait montrer. Le programme ne voit que les fichiers choisis.
func photoPicker(mux *http.ServeMux, win func() application.Window) {
	mux.HandleFunc("POST /window/pick-photos", func(w http.ResponseWriter, r *http.Request) {
		paths, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
			SetTitle(r.URL.Query().Get("title")).
			// Les deux casses : sur Linux, le filtre distingue « .jpg » de « .JPG ».
			AddFilter(r.URL.Query().Get("filter"), albumKinds+";"+strings.ToUpper(albumKinds)).
			AttachToWindow(win()).PromptForMultipleSelection()
		if err != nil || paths == nil {
			paths = []string{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string][]string{"paths": paths})
	})
}
