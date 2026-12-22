package api

import (
	"net/http"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/profiles"
)

// profilesExchange : la liste des profils du téléphone (supprimés compris) et celui qu'il a choisi.
type profilesExchange struct {
	Profiles []profiles.Profile `json:"profiles"`
	Current  string             `json:"current,omitempty"`
}

// profilesReply : la liste réunie, et le profil dont ce PC échange l'historique avec ce téléphone.
type profilesReply struct {
	Profiles []profiles.Profile `json:"profiles"`
	Profile  string             `json:"profile"`
	Pinned   bool               `json:"pinned,omitempty"` // fixé dans les réglages du PC
}

// profiles met en commun la liste des profils : le téléphone donne la sienne, le PC rend les deux réunies.
func (s *Server) profiles(w http.ResponseWriter, r *http.Request, d config.Device) error {
	if s.Profiles == nil {
		return apierr.NotFound
	}
	var q profilesExchange
	if err := read(r, &q); err != nil {
		return err
	}
	if len(q.Profiles) > 200 {
		return apierr.BadRequest
	}
	all, _ := s.Profiles.Merge(q.Profiles)
	p, _ := s.Profiles.ForPhone(d.ID, q.Current)
	return reply(w, r, profilesReply{all, p, s.Profiles.Phones()[d.ID].Pinned})
}

// ProfilesChanged prévient les téléphones que la liste des profils a changé sur le PC.
func (s *Server) ProfilesChanged() {
	s.Catalog.Hub.Publish(events.Event{Type: events.ProfilesChanged})
}
