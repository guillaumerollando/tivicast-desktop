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

// sharedRoots : les dossiers partagés, où chercher aussi des albums.
func (s *Server) sharedRoots() []photos.Root {
	var out []photos.Root
	for _, f := range s.Engine.Config.Get().Folders {
		out = append(out, photos.Root{Path: f.Path, Name: f.Name})
	}
	return out
}

// photoRoutes : albums et photos du PC, montrés dans la fenêtre ou envoyés à la télé choisie.
func (s *Server) photoRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	mux.HandleFunc("GET /api/photos", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s.photos.Albums(r.URL.Query().Has("fresh")))
	})
	mux.HandleFunc("GET /api/photos/{album}", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.photos.Photos(r.PathValue("album"))
		if err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, list)
	})
	jpeg := func(get func(ctx context.Context, album, photo string) (string, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			file, err := get(r.Context(), r.PathValue("album"), r.PathValue("photo"))
			if err != nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Cache-Control", "max-age=3600")
			http.ServeFile(w, r, file)
		}
	}
	mux.HandleFunc("GET /api/photos/{album}/{photo}/thumb", jpeg(s.photos.Thumb))
	mux.HandleFunc("GET /api/photos/{album}/{photo}/full", jpeg(s.photos.Full))
	// Sans télé choisie, il n'y a rien à faire : la fenêtre montre la photo elle-même.
	do("POST /api/photos/show", func(r *http.Request) error {
		var q struct{ Album, Photo string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		t := s.Engine.Config.Get().TV
		if t.ID == "" {
			return nil
		}
		name, err := s.photos.Name(q.Album, q.Photo)
		if err != nil {
			return err
		}
		file, err := s.photos.Full(r.Context(), q.Album, q.Photo)
		if err != nil {
			return err
		}
		g := s.Engine.Media.Grant(&media.Grant{Root: s.photos.Dir(), Path: filepath.Base(file), Mime: "image/jpeg", Device: engine.OwnDevice})
		return s.cast(r.Context(), t.ID, tv.Media{Title: name, Path: g.URLPath(), Mime: "image/jpeg"})
	})
}
