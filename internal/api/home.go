package api

import (
	"net/http"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/home"
)

// homeFromPhone reprend les favoris de l'accueil du téléphone (champ « home » de /v1/library), s'ils restent dans les limites.
func (s *Server) homeFromPhone(d config.Device, h *home.Phone) {
	if s.Home == nil || h == nil {
		return
	}
	if len(h.Order) > home.MaxKeys || len(h.Styles) > home.MaxKeys || len(h.Folders) > 200 || len(h.Channels) > home.MaxKeys ||
		len(h.Sites) > home.MaxSites || len(h.Ambiances) > 200 || !(home.Prefs{Styles: h.Styles}).Valid() {
		s.Log.Warn("favoris du téléphone refusés : trop grands", "appareil", d.ID)
		return
	}
	for _, k := range h.Order {
		if len(k) > 4096 {
			return
		}
	}
	h.Sites = keep(h.Sites, func(x home.PhoneSite) bool {
		return x.Key != "" && len(x.Key) < 2048 && webLink(x.URL) && len(x.Name) <= 300
	})
	h.Channels = keep(h.Channels, func(c home.PhoneChannel) bool { return c.URL != "" && len(c.URL) < 4096 && len(c.Name) <= 300 })
	h.Folders = keep(h.Folders, func(f home.Folder) bool {
		return f.Key != "" && len(f.Key) < 2048 && len(f.Host) < 256 && len(f.Ref) < 1024 && len(f.Title) <= 300 && len(f.Device) <= 300
	})
	s.Home.FromPhone(d.ID, *h)
}

func keep[T any](l []T, ok func(T) bool) []T {
	out := make([]T, 0, len(l))
	for _, x := range l {
		if ok(x) {
			out = append(out, x)
		}
	}
	return out
}

func webLink(u string) bool {
	return len(u) < 4096 && (len(u) > 8 && (u[:7] == "http://" || u[:8] == "https://"))
}

type homeOrders struct {
	Items []home.Order `json:"items"`
}

// homeOrders : ce qui a changé dans « Mes favoris » sur le PC, à refaire sur le téléphone.
func (s *Server) homeOrders(w http.ResponseWriter, r *http.Request, _ config.Device) error {
	if s.Home == nil {
		return apierr.NotFound
	}
	return reply(w, r, homeOrders{s.Home.Orders()})
}

// HomeChanged prévient les téléphones qu'un favori a changé sur le PC.
func (s *Server) HomeChanged() {
	s.Catalog.Hub.Publish(events.Event{Type: events.HomeChanged})
}
