package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"sync/atomic"

	"github.com/rollandostudio/tivicast-desktop/internal/ambiance"
	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/lang"
	"github.com/rollandostudio/tivicast-desktop/internal/media"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// photoRoutes : l'album, les photos et vidéos choisies dans la fenêtre, montrées dans la fenêtre ou envoyées à la télé
// choisie. Seuls ces fichiers sont servis.
func (s *Server) photoRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	sl := &albumSlides{svc: ambiance.New(ambiance.Deps{
		DataDir: s.Engine.Config.Dir(), Version: engine.Version, Link: ambianceLink{s, slidesKey},
		Title: func() string { return lang.Text(s.lang(), "home.album") }, Log: s.Engine.Log,
	})}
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
	// elle finit et passe à la suite de l'album. Avec le diaporama fluide, une photo rend aussi la clé de son flux (la
	// fenêtre voit ainsi qu'on l'a quitté sur la télé). Fresh : l'album vient de s'ouvrir (le flux est réessayé).
	mux.HandleFunc("POST /api/photos/show", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Photo string
			Fresh bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		if q.Fresh {
			sl.failed.Store(false)
		}
		key, err := s.showAlbum(r.Context(), sl, q.Photo)
		if err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, map[string]string{"key": key})
	})
}

// slidesKey : la lecture du diaporama fluide de l'album, parmi celles que suit tv.Manager.
const slidesKey = "album-slides"

// albumSlides : le diaporama fluide de l'album (réglage « Diaporama fluide », comme le téléphone) : un flux vidéo fait
// par FFmpeg (internal/ambiance, album.go). failed : il n'a pas pu partir pour cet album, les photos vont une par une.
type albumSlides struct {
	svc    *ambiance.Service
	failed atomic.Bool
}

// showAlbum envoie un élément de l'album à la télé choisie ; pour une vidéo (ou le flux du diaporama fluide), rend la
// clé que montre l'état.
func (s *Server) showAlbum(ctx context.Context, sl *albumSlides, id string) (string, error) {
	t := s.Engine.Config.Get().TV
	if t.ID == "" {
		return "", nil
	}
	name, err := s.photos.Name(id)
	if err != nil {
		return "", err
	}
	if file, mime, err := s.photos.Video(id); err == nil {
		sl.svc.EndSlides() // comme le téléphone : la vidéo part seule, le flux des photos s'arrête
		key := "album:" + id
		g := s.Engine.Media.Grant(&media.Grant{Root: filepath.Dir(file), Path: filepath.Base(file), Mime: mime, Device: engine.OwnDevice, Video: true, TV: true})
		return online.Hash(key), s.cast(ctx, t.ID, tv.Media{Key: key, Title: name, Path: g.URLPath(), Retype: g.Retype, Mime: mime})
	}
	file, err := s.photos.Full(ctx, id)
	if err != nil {
		return "", err
	}
	// Diaporama fluide : la télé garde le même lecteur ouvert, la photo arrive par un fondu. Refusé (pas de FFmpeg,
	// télé qui ne lit pas le flux) : photos une par une jusqu'au prochain album, comme le téléphone.
	if s.Engine.Config.Get().SmoothSlides && !sl.failed.Load() {
		err := sl.svc.ShowSlide(ctx, file)
		if err == nil {
			return online.Hash(slidesKey), nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, ambiance.ErrNoSlides) {
			sl.failed.Store(true)
		}
	}
	sl.svc.EndSlides()
	g := s.Engine.Media.Grant(&media.Grant{Root: s.photos.Dir(), Path: filepath.Base(file), Mime: "image/jpeg", Device: engine.OwnDevice})
	return "", s.cast(ctx, t.ID, tv.Media{Title: name, Path: g.URLPath(), Mime: "image/jpeg"})
}
