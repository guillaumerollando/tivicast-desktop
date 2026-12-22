package control

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/open"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// Sources ouvertes (internal/open) : Arte, Plex, ARD, ZDF, PeerTube, Internet Archive, ajoutées ici ou sur le
// téléphone (ordre « open » de /v1/sources). Leurs titres vont dans les rangées de l'accueil comme les autres.
//
//	GET  /api/services              → {on, free, avail: [{code, name, site, ads}], titles, loading, state: [{code, type, more, loading, failed}]}
//	POST /api/services/{code} {on}  → ajoute ou retire une source (FREE : les films libres)
//	POST /api/services/more {sources, type} → {asked} : la page suivante de ces sources (bas de la grille de Rechercher)
//	GET  /api/services/search?q=&sources= → {titles, searched, failed} : la recherche tapée, directement chez les sources
//	POST /api/services/{id}/page {service} → {url} : où regarder ce titre chez ce service (navigateur de l'appli)
//	GET  /api/services/{id}/image   → l'image d'une vidéo de PeerTube ou d'Internet Archive, réduite et gardée

func (s *Server) startServices(dir string) {
	s.services = open.New(filepath.Join(dir, "sources-ouvertes"), s.Engine.Log)
	s.services.TMDB = s.titles.API
	s.services.OnChange = s.Engine.Touch
	open.Genre = titles.Genre
}

// tmdbLocale : la langue des textes de TMDB pour la langue de l'appli.
func (s *Server) tmdbLocale() string {
	if l := titles.Locale(s.lang()); l != "" {
		return l
	}
	return "en-US"
}

// pcCountry : le pays de ce PC (réglages du système), sinon celui de sa langue.
func (s *Server) pcCountry() string {
	if c := country(); c != "" {
		return c
	}
	return titles.Country(s.lang())
}

// servicesKey change avec ce que la fenêtre doit relire.
func (s *Server) servicesKey() string {
	if s.services == nil {
		return ""
	}
	return strconv.FormatInt(s.services.Rev(), 36) + "|" + strings.Join(s.Engine.Sources.Open(), ",") + "|" + s.lang()
}

type shownService struct {
	open.Service
	Region string `json:"region,omitempty"`
	// Logo : l'image TMDB du service, servie par /api/art/w92/… (repère sur les affiches, comme le téléphone).
	Logo string `json:"logo,omitempty"`
}

func (s *Server) servicesRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	e := s.Engine
	mux.HandleFunc("GET /api/services", func(w http.ResponseWriter, r *http.Request) {
		on := e.Sources.Open()
		c := e.Config.Get()
		tmdb := !c.NoTitles
		// Profil enfant : aucune source ouverte, à aucune page (comme les abonnements et les films libres).
		list, st := []open.Title{}, open.Status{Sources: []open.State{}}
		if !s.kid() {
			list, st = s.services.Titles(on, s.pcCountry(), s.tmdbLocale())
		}
		avail := []shownService{}
		for _, code := range open.Available(s.pcCountry(), tmdb) {
			svc := shownService{Service: open.Service{Code: code, Name: map[string]string{open.PeerTube: "PeerTube", open.Archive: "Internet Archive"}[code]}}
			for _, x := range open.Services {
				if x.Code == code {
					svc = shownService{Service: x, Region: open.Region(code, s.pcCountry())}
					if p := s.services.Logo(code, s.pcCountry()); p != "" {
						svc.Logo = "/api/art/w92/" + strings.TrimPrefix(p, "/")
					}
				}
			}
			avail = append(avail, svc)
		}
		answer(w, map[string]any{"on": on, "free": c.FreeFilms, "avail": avail, "titles": list, "loading": st.Loading, "state": st.Sources, "tmdb": tmdb})
	})
	mux.HandleFunc("POST /api/services/more", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Sources []string
			Type    string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&q) != nil || len(q.Sources) > 20 || q.Type != "" && q.Type != "movie" && q.Type != "show" {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		asked := !s.kid() && s.services.More(q.Sources, e.Sources.Open(), q.Type, s.pcCountry(), s.tmdbLocale())
		answer(w, map[string]bool{"asked": asked})
	})
	mux.HandleFunc("GET /api/services/search", func(w http.ResponseWriter, r *http.Request) {
		on := e.Sources.Open()
		if want := r.URL.Query().Get("sources"); want != "" {
			picked := strings.Split(want, ",")
			on = slices.DeleteFunc(on, func(c string) bool { return !slices.Contains(picked, c) })
		}
		if s.kid() || e.Config.Get().NoTitles {
			// Profil enfant : rien. Sans TMDB, seuls Internet Archive et PeerTube savent chercher.
			if s.kid() {
				on = nil
			} else {
				on = slices.DeleteFunc(on, func(c string) bool { return c != open.Archive && c != open.PeerTube })
			}
		}
		answer(w, s.services.Search(r.Context(), r.URL.Query().Get("q"), on, s.pcCountry(), s.tmdbLocale()))
	})
	do("POST /api/services/{code}", func(r *http.Request) error {
		var q struct{ On bool }
		code := r.PathValue("code")
		if json.NewDecoder(r.Body).Decode(&q) != nil || !open.Known(code) {
			return apierr.BadRequest
		}
		return s.setOpen(code, q.On)
	})
	mux.HandleFunc("POST /api/services/{id}/page", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Service string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		u, err := s.services.Page(r.Context(), r.PathValue("id"), q.Service, s.lang())
		if err != nil {
			apierr.Write(w, apierr.NotFound)
			return
		}
		answer(w, map[string]string{"url": u})
	})
	mux.HandleFunc("GET /api/services/{id}/image", func(w http.ResponseWriter, r *http.Request) {
		t, ok := s.services.Find(r.PathValue("id"))
		if !ok || t.Image == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		file, err := e.Online.Cover(r.Context(), t.Image)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "max-age=86400")
		http.ServeFile(w, r, file)
	})
}

// setOpen ajoute ou retire une source ouverte ici ; le téléphone le reprend par l'ordre « open ».
func (s *Server) setOpen(code string, on bool) error {
	e := s.Engine
	if code == open.Free {
		if err := e.Config.Update(func(c *config.Data) error { c.FreeFilms = on; return nil }); err != nil {
			return err
		}
		e.Online.Rebuild()
	} else if on && !slices.Contains(open.Available(s.pcCountry(), true), code) {
		return apierr.BadRequest
	}
	if err := e.Sources.SetOpen(code, on); err != nil {
		return err
	}
	e.Touch()
	return nil
}

// kid : le profil choisi ici est un profil enfant (ni abonnements, ni films libres, ni sources ouvertes).
func (s *Server) kid() bool {
	p, _ := s.Engine.Profiles.Chosen()
	return p.Kid()
}
