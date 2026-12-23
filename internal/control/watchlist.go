package control

import (
	"encoding/json"
	"net/http"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/watchlist"
)

// « À voir » dans la fenêtre : la liste du profil choisi sur ce PC, et le bouton de la fiche d'un titre (toutes sources).
// Ce qui change ici part aux téléphones reliés (watchlist_changed), qui le recopient sur leur télé.
func (s *Server) watchlistRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	mux.HandleFunc("GET /api/watchlist", func(w http.ResponseWriter, _ *http.Request) {
		e := s.Engine
		answer(w, struct {
			List []watchlist.Entry `json:"list"`
		}{e.Watchlist.List(e.Profiles.Current())})
	})
	// {"entry": {...}, "on": true} : met le titre de côté ; "on": false : l'en retire (retrouvé par entry.id).
	do("POST /api/watchlist", func(r *http.Request) error {
		var q struct {
			Entry watchlist.Entry `json:"entry"`
			On    bool            `json:"on"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		return s.Engine.Watchlist.Set(s.Engine.Profiles.Current(), q.Entry, q.On)
	})
}
