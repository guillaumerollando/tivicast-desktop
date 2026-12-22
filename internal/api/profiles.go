package api

import (
	"net/http"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/profiles"
)

// profilesExchange : la liste des profils du téléphone (supprimés compris), son profil de départ, et celui qu'il a choisi.
type profilesExchange struct {
	Profiles []profiles.Profile `json:"profiles"`
	Main     *profiles.Profile  `json:"main,omitempty"` // absent : téléphone qui ne le donne pas
	Current  string             `json:"current,omitempty"`
}

// profilesReply : la liste réunie, le profil de départ, le profil dont ce PC échange l'historique avec ce téléphone, et
// celui sur lequel le PC lui demande de passer (choisi dans la fenêtre du PC ; absent : pas de demande).
type profilesReply struct {
	Profiles []profiles.Profile `json:"profiles"`
	Main     profiles.Profile   `json:"main"`
	Profile  string             `json:"profile"`
	Switch   *string            `json:"switch,omitempty"`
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
	all, main, _ := s.Profiles.Merge(q.Profiles, q.Main)
	p, _ := s.Profiles.ForPhone(d.ID, q.Current)
	out := profilesReply{Profiles: all, Main: main, Profile: p}
	if want, ok := s.Profiles.Asked(d.ID); ok {
		out.Switch = &want
	}
	return reply(w, r, out)
}

// ProfilesChanged prévient les téléphones que la liste des profils a changé sur le PC.
func (s *Server) ProfilesChanged() {
	s.Catalog.Hub.Publish(events.Event{Type: events.ProfilesChanged})
}
