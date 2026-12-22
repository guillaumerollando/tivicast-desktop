package control

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/relay"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

var channelDown = &apierr.Error{Status: http.StatusBadGateway, Code: "chaine_muette", Message: "Le serveur de cette chaîne ne répond pas."}

// shownChannel : ce que la fenêtre sait d'une chaîne. Pas son adresse : elle peut contenir un mot de passe.
type shownChannel struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
	Logo  bool   `json:"logo,omitempty"`
	Fav   bool   `json:"fav,omitempty"`
	Seen  int64  `json:"seen,omitempty"`
}

func (s *Server) channelRoutes(mux *http.ServeMux) {
	store := s.Engine.Channels
	mux.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		out := []shownChannel{}
		for _, c := range store.All() {
			out = append(out, shownChannel{c.ID(), c.Name, c.Group, c.Logo != "", c.Fav, c.Seen})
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
}

// watchChannel ouvre une chaîne sur la télé choisie, sinon sur ce PC (here : sur ce PC, même si une télé est choisie).
func (s *Server) watchChannel(ctx context.Context, id string, here bool) (watched, error) {
	c, ok := s.Engine.Channels.Find(id)
	if !ok {
		return watched{}, apierr.NotFound
	}
	e := s.Engine
	t := e.Config.Get().TV
	if here {
		t = config.TV{}
	}
	if c.Page != "" { // chaîne d'un site : l'adresse de son flux ne marche qu'un moment, sa page toujours
		if t.ID != "" {
			return watched{}, tvPage
		}
		browse := s.Browse
		if browse == nil {
			browse = system.OpenURL
		}
		return watched{}, browse(c.Page)
	}
	if !relay.Alive(ctx, c.URL, c.Headers) {
		return watched{}, channelDown
	}
	if t.ID == "" {
		name, err := s.openStream(e.Config.Get().Player, c.URL, c.Headers, system.Play{})
		return watched{Player: name}, playerError(err)
	}
	if !strings.HasPrefix(c.URL, "http") {
		return watched{}, tvRefused
	}
	m := tv.Media{Key: id, Title: c.Name, Poster: c.Logo, Mime: "video/mp2t", Live: true, Path: e.Streams.Open(c.URL, c.Headers, true, "direct.ts")}
	hls := c.URL
	if m := xtreamLive.FindStringSubmatch(hls); m != nil { // même chaîne, dans le seul format de direct que Google Cast lit
		hls = m[1] + "live/" + m[2] + ".m3u8"
	}
	if u, err := url.Parse(hls); err == nil && strings.Contains(u.Path, ".m3u8") {
		if m.HLS, err = e.Relay.OpenAt(engine.RelayPath, hls, c.Headers); err != nil {
			return watched{}, err
		}
	}
	return watched{TV: t.Name}, s.cast(ctx, t.ID, m)
}

var xtreamLive = regexp.MustCompile(`^(https?://[^/]+/)(?:live/)?([^/]+/[^/]+/\d+)(?:\.ts)?$`)
