package control

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/media"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// photoRoutes : l'album, les photos et vidéos choisies dans la fenêtre, montrées dans la fenêtre ou envoyées à la télé
// choisie. Seuls ces fichiers sont servis.
func (s *Server) photoRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	mux.HandleFunc("GET /api/photos/selection", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s.photos.Selection())
	})
	// {"paths": […]} : ces fichiers. Rend le nouveau choix, vide s'il n'y avait rien de lisible (le choix d'avant reste).
	mux.HandleFunc("POST /api/photos/selection", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Paths []string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&q) != nil || len(q.Paths) == 0 {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		list, err := s.photos.Choose(q.Paths)
		if err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, list)
	})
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
	// Une vidéo de l'album, lue dans la fenêtre quand aucune télé n'est choisie.
	mux.HandleFunc("GET /api/photos/{photo}/video", func(w http.ResponseWriter, r *http.Request) {
		file, mime, err := s.photos.Video(r.PathValue("photo"))
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", mime)
		http.ServeFile(w, r, file)
	})
	// Une vidéo de l'album que la fenêtre ne sait pas lire : dans le lecteur du PC, comme « Fichiers ».
	mux.HandleFunc("POST /api/photos/play", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Photo string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		file, _, err := s.photos.Video(q.Photo)
		if err != nil {
			apierr.Write(w, err)
			return
		}
		res, err := s.watchPath(r.Context(), file, true)
		if err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, res)
	})
	// Sans télé choisie, il n'y a rien à faire : la fenêtre montre la photo elle-même. Une vidéo part sur la télé comme
	// un film, lue en entier ; la réponse donne alors sa clé dans « cast » (/api/state), pour que la fenêtre voie quand
	// elle finit et passe à la suite de l'album.
	mux.HandleFunc("POST /api/photos/show", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Photo string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		key, err := s.showAlbum(r.Context(), q.Photo)
		if err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, map[string]string{"key": key})
	})
}

// showAlbum envoie un élément de l'album à la télé choisie ; pour une vidéo, rend la clé que montre l'état.
func (s *Server) showAlbum(ctx context.Context, id string) (string, error) {
	t := s.Engine.Config.Get().TV
	if t.ID == "" {
		return "", nil
	}
	name, err := s.photos.Name(id)
	if err != nil {
		return "", err
	}
	if file, mime, err := s.photos.Video(id); err == nil {
		key := "album:" + id
		g := s.Engine.Media.Grant(&media.Grant{Root: filepath.Dir(file), Path: filepath.Base(file), Mime: mime, Device: engine.OwnDevice, Video: true, TV: true})
		return online.Hash(key), s.cast(ctx, t.ID, tv.Media{Key: key, Title: name, Path: g.URLPath(), Retype: g.Retype, Mime: mime})
	}
	file, err := s.photos.Full(ctx, id)
	if err != nil {
		return "", err
	}
	g := s.Engine.Media.Grant(&media.Grant{Root: s.photos.Dir(), Path: filepath.Base(file), Mime: "image/jpeg", Device: engine.OwnDevice})
	return "", s.cast(ctx, t.ID, tv.Media{Title: name, Path: g.URLPath(), Mime: "image/jpeg"})
}
