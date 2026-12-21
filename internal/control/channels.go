package control

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/relay"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

var channelDown = &apierr.Error{Status: http.StatusBadGateway, Code: "chaine_muette", Message: "Le serveur de cette chaîne ne répond pas."}

// shownChannel : ce que la fenêtre sait d'une chaîne. Pas son adresse : elle peut contenir un mot de passe.
type shownChannel struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
	Logo  bool   `json:"logo,omitempty"`
	Fav   bool   `json:"fav,omitempty"`
}

func (s *Server) channelRoutes(mux *http.ServeMux) {
	store := s.Engine.Channels
	mux.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		out := []shownChannel{}
		for _, c := range store.All() {
			out = append(out, shownChannel{c.ID(), c.Name, c.Group, c.Logo != "", c.Fav})
		}
		answer(w, out)
	})
	mux.HandleFunc("GET /api/channels/{id}/logo", func(w http.ResponseWriter, r *http.Request) {
		file, err := store.Logo(r.Context(), r.PathValue("id"))
		var b []byte
		if err == nil {
			b, err = os.ReadFile(file)
		}
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		h := w.Header()
		h.Set("Content-Type", channels.ImageType(b))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox") // dessin SVG venu d'ailleurs
		h.Set("Cache-Control", "max-age=604800")
		_, _ = w.Write(b)
	})
	mux.HandleFunc("POST /api/channels/{id}/watch", func(w http.ResponseWriter, r *http.Request) {
		name, err := s.watchChannel(r.Context(), r.PathValue("id"))
		if err != nil {
			if apierr.From(err) == apierr.Internal {
				s.Engine.Log.Error("chaîne impossible à ouvrir", "err", err)
			}
			apierr.Write(w, err)
			return
		}
		answer(w, map[string]string{"player": name})
	})
}

func (s *Server) watchChannel(ctx context.Context, id string) (string, error) {
	c, ok := s.Engine.Channels.Find(id)
	if !ok {
		return "", apierr.NotFound
	}
	if c.Page != "" { // chaîne d'un site : l'adresse de son flux ne marche qu'un moment, sa page toujours
		browse := s.Browse
		if browse == nil {
			browse = system.OpenURL
		}
		return "", browse(c.Page)
	}
	if !relay.Alive(ctx, c.URL, c.Headers) {
		return "", channelDown
	}
	stream := s.Stream
	if stream == nil {
		stream = system.PlayStream
	}
	name, err := stream(s.Engine.Config.Get().Player, c.URL, c.Headers, s.relay.Open)
	if errors.Is(err, system.ErrNoPlayer) {
		err = noPlayer
	}
	return name, err
}
