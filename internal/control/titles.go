package control

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
)

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

// titleRoutes : affiches, fiches et saisons montrées dans « Ma collection ».
func (s *Server) titleRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	give := func(w http.ResponseWriter, v any, err error) {
		if err != nil { // hors ligne, ou inconnu : la fenêtre montre ce qu'elle sait déjà
			w.WriteHeader(http.StatusNotFound)
			return
		}
		answer(w, v)
	}
	num := func(v string) int { n, _ := strconv.Atoi(v); return n }
	mux.HandleFunc("GET /api/titles", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		answer(w, s.titles.Since(s.lang(), since))
	})
	mux.HandleFunc("GET /api/titles/{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		d, err := s.titles.Detail(r.Context(), s.lang(), r.PathValue("kind") == "tv", num(r.PathValue("id")))
		give(w, d, err)
	})
	mux.HandleFunc("GET /api/titles/tv/{id}/{season}", func(w http.ResponseWriter, r *http.Request) {
		e, err := s.titles.Season(r.Context(), s.lang(), num(r.PathValue("id")), num(r.PathValue("season")))
		give(w, e, err)
	})
	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		l, err := s.titles.Search(r.Context(), s.lang(), q.Get("q"), q.Get("series") == "true")
		give(w, l, err)
	})
	do("POST /api/fix", func(r *http.Request) error {
		var q struct {
			Key    string
			Series bool
			ID     int
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || q.Key == "" || q.ID < 0 {
			return apierr.BadRequest
		}
		if s.titles.Fix(r.Context(), s.lang(), q.Key, q.Series, q.ID) != nil {
			return apierr.NotFound
		}
		return nil
	})
	mux.HandleFunc("GET /api/art/{size}/{name}", func(w http.ResponseWriter, r *http.Request) {
		file, err := s.titles.Image(r.Context(), r.PathValue("size"), r.PathValue("name"))
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "max-age=31536000, immutable") // une image de TMDB ne change jamais de contenu
		http.ServeFile(w, r, file)
	})
}
