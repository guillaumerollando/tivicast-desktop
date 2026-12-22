package api

import (
	"net/http"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/home"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
	"github.com/rollandostudio/tivicast-desktop/internal/open"
	"github.com/rollandostudio/tivicast-desktop/internal/sources"
)

// libraryPut : ce que le téléphone donne à /v1/library. Lists, Roots et Seen ne viennent que d'une appli qui sait
// synchroniser ses sources ; sans eux, rien n'est retiré ici.
type libraryPut struct {
	online.List
	Lists *[]sources.PhoneList `json:"lists"`
	Roots *[]sources.PhoneRoot `json:"roots"`
	Seen  int64                `json:"seen"`
	Home  *home.Phone          `json:"home"` // les favoris de l'accueil
	Pack  *bool                `json:"pack"` // le pack soutien acheté sur ce téléphone (absent : appli d'avant, rien ne change)
	Open  *openPut             `json:"open"` // ses sources ouvertes et les films libres (absent : appli d'avant, rien ne change)
}

// openPut : les sources ouvertes du téléphone (ARTE, PLEX, ARD, ZDF, PEERTUBE, ARCHIVE) et s'il montre les films libres.
type openPut struct {
	On   []string `json:"on"`
	Free *bool    `json:"free"`
}

// openFromPhone reprend les sources ouvertes du téléphone telles quelles, sauf celles qu'un ordre du PC change encore.
func (s *Server) openFromPhone(d config.Device, l libraryPut) {
	if s.Sources == nil || l.Open == nil || len(l.Open.On) > 20 {
		return
	}
	on := []string{}
	for _, c := range l.Open.On {
		if open.Known(c) && c != open.Free {
			on = append(on, c)
		}
	}
	free, change := s.Sources.OpenFromPhone(d.ID, on, l.Open.Free, l.Seen, s.Config.Get().FreeFilms)
	if !change {
		return
	}
	if err := s.Config.Update(func(c *config.Data) error { c.FreeFilms = free; return nil }); err != nil {
		s.Log.Warn("films libres du téléphone non gardés", "err", err)
		return
	}
	s.Online.Rebuild()
}

func (s *Server) fromPhone(d config.Device, l libraryPut) {
	if s.Sources == nil || l.Lists == nil || l.Roots == nil || len(*l.Lists) > 500 || len(*l.Roots) > 200 {
		return
	}
	lists := make([]sources.PhoneList, 0, len(*l.Lists))
	for _, x := range *l.Lists {
		if x.URL != "" && !sources.Web(x.URL) {
			x.URL = ""
		}
		if x.Guide != "" && !sources.Web(x.Guide) {
			x.Guide = ""
		}
		if x.ID != "" && len(x.ID) <= 64 && len(x.Name) <= 300 && len(x.PC) <= 64 {
			lists = append(lists, x)
		}
	}
	roots := make([]sources.PhoneRoot, 0, len(*l.Roots))
	for _, r := range *l.Roots {
		if r.Host >= 0 && r.Host < len(l.Hosts) && len(r.Ref) < 1024 && len(r.Title) <= 300 {
			roots = append(roots, r)
		}
	}
	s.Sources.FromPhone(d.ID, d.Name, lists, roots, l.Hosts, l.Seen)
}

type ordersReply struct {
	Items []sources.Order `json:"items"`
}

// sourceOrders : ce qui a été ajouté, changé ou retiré sur le PC, à appliquer par le téléphone (contient des mots de passe).
func (s *Server) sourceOrders(w http.ResponseWriter, r *http.Request, _ config.Device) error {
	if s.Sources == nil {
		return apierr.NotFound
	}
	return reply(w, r, ordersReply{s.Sources.Orders()})
}

// sourceFile : le texte d'une liste importée d'un fichier sur le PC.
func (s *Server) sourceFile(w http.ResponseWriter, r *http.Request, _ config.Device) error {
	if s.Sources == nil {
		return apierr.NotFound
	}
	b, err := s.Sources.FileText(r.PathValue("id"))
	if err != nil {
		return apierr.NotFound
	}
	return reply(w, r, struct {
		Text string `json:"text"`
	}{string(b)})
}

// SourcesChanged prévient les téléphones qu'un ordre de plus les attend.
func (s *Server) SourcesChanged() {
	s.Catalog.Hub.Publish(events.Event{Type: events.SourcesChanged})
}
