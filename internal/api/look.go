package api

import (
	"net/http"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
)

// look met en commun la personnalisation (couleur et noir intégral) : le téléphone donne la sienne, le PC garde la plus
// récente et la rend, que le téléphone reprend si elle l'est plus que la sienne. Elle ne s'applique qu'avec le pack
// soutien, de chaque côté ; sans lui, elle est gardée sans effet, comme sur le téléphone.
func (s *Server) look(w http.ResponseWriter, r *http.Request, d config.Device) error {
	var q config.Look
	if err := read(r, &q); err != nil {
		return err
	}
	changed, err := s.Config.LookFromPhone(q)
	if err != nil {
		return err
	}
	if changed {
		s.Log.Info("personnalisation reprise du téléphone", "appareil", d.ID, "couleur", q.Accent, "noir", q.Oled)
		// Les autres téléphones reliés la reprennent aussi.
		s.LookChanged()
		if s.OnLook != nil {
			s.OnLook()
		}
	}
	return reply(w, r, s.Config.Look())
}

// LookChanged prévient les téléphones que la personnalisation a changé sur le PC.
func (s *Server) LookChanged() {
	s.Catalog.Hub.Publish(events.Event{Type: events.LookChanged})
}
