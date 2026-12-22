package main

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// folderPicker : POST /window/pick-folder ouvre la fenêtre de choix de dossier du système (Linux, Windows, Mac), ouverte
// sur ?dir= s'il existe, avec de quoi créer un dossier (« Vus »). Pour la destination de « Ranger les films vus » des
// règles de rangement. Le programme ne voit que le dossier choisi.
func folderPicker(mux *http.ServeMux, win func() application.Window) {
	mux.HandleFunc("POST /window/pick-folder", func(w http.ResponseWriter, r *http.Request) {
		d := application.Get().Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).CanCreateDirectories(true).
			SetTitle(r.URL.Query().Get("title")).AttachToWindow(win())
		if dir := r.URL.Query().Get("dir"); dir != "" {
			if i, err := os.Stat(dir); err == nil && i.IsDir() {
				d = d.SetDirectory(dir)
			}
		}
		p, err := d.PromptForSingleSelection()
		if err != nil {
			p = ""
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": p})
	})
}
