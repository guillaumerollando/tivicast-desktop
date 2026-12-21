package control

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/media"
	"github.com/rollandostudio/tivicast-desktop/internal/photos"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// photoRoutes : les photos choisies dans la fenêtre (fichiers ou dossier), montrées dans la fenêtre ou envoyées à la
// télé choisie. Seules ces photos sont servies.
func (s *Server) photoRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	mux.HandleFunc("GET /api/photos/selection", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s.photos.Selection())
	})
	// {"paths": […]} : ces fichiers ; {"folder": "…"} : les photos de ce dossier et de ses sous-dossiers.
	// Rend le nouveau choix, vide s'il n'y avait aucune photo lisible (le choix d'avant reste alors).
	mux.HandleFunc("POST /api/photos/selection", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Paths  []string
			Folder string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&q) != nil || (q.Folder == "") == (len(q.Paths) == 0) {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		var list []photos.Photo
		var err error
		if q.Folder != "" {
			list, err = s.photos.ChooseFolder(q.Folder)
		} else {
			list, err = s.photos.Choose(q.Paths)
		}
		if err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, list)
	})
	do("DELETE /api/photos/selection", func(*http.Request) error { return s.photos.Clear() })
	jpeg := func(get func(ctx context.Context, id string) (string, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			file, err := get(r.Context(), r.PathValue("photo"))
			if err != nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Cache-Control", "max-age=3600")
			http.ServeFile(w, r, file)
		}
	}
	mux.HandleFunc("GET /api/photos/{photo}/thumb", jpeg(s.photos.Thumb))
	mux.HandleFunc("GET /api/photos/{photo}/full", jpeg(s.photos.Full))
	// Sans télé choisie, il n'y a rien à faire : la fenêtre montre la photo elle-même.
	do("POST /api/photos/show", func(r *http.Request) error {
		var q struct{ Photo string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		t := s.Engine.Config.Get().TV
		if t.ID == "" {
			return nil
		}
		name, err := s.photos.Name(q.Photo)
		if err != nil {
			return err
		}
		file, err := s.photos.Full(r.Context(), q.Photo)
		if err != nil {
			return err
		}
		g := s.Engine.Media.Grant(&media.Grant{Root: s.photos.Dir(), Path: filepath.Base(file), Mime: "image/jpeg", Device: engine.OwnDevice})
		return s.cast(r.Context(), t.ID, tv.Media{Title: name, Path: g.URLPath(), Mime: "image/jpeg"})
	})
}
