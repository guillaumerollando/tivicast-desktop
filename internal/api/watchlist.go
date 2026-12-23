package api

import (
	"net/http"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/watchlist"
)

type watchlistExchange struct {
	Lists map[string][]watchlist.Entry `json:"lists"`
}

// watchlist met en commun « À voir » : le téléphone donne ses listes (une par profil, retraits compris), le PC les réunit
// avec les siennes et rend toutes ses listes réunies.
func (s *Server) watchlist(w http.ResponseWriter, r *http.Request, d config.Device) error {
	if s.Watchlist == nil {
		return apierr.NotFound
	}
	var q watchlistExchange
	if err := read(r, &q); err != nil {
		return err
	}
	if len(q.Lists) > 200 {
		return apierr.BadRequest
	}
	all, changed, err := s.Watchlist.FromPhone(q.Lists)
	if err != nil {
		return err
	}
	if changed {
		s.Log.Info("« À voir » repris du téléphone", "appareil", d.ID)
	}
	return reply(w, r, watchlistExchange{all})
}

// WatchlistChanged prévient les téléphones que « À voir » a changé (sur le PC, ou repris d'un autre téléphone).
func (s *Server) WatchlistChanged() {
	s.Catalog.Hub.Publish(events.Event{Type: events.WatchlistChanged})
}
