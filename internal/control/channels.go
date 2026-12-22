package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/epg"
	"github.com/rollandostudio/tivicast-desktop/internal/relay"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

var channelDown = &apierr.Error{Status: http.StatusBadGateway, Code: "chaine_muette", Message: "Le serveur de cette chaîne ne répond pas."}

// shownChannel : ce que la fenêtre sait d'une chaîne. Pas son adresse : elle peut contenir un mot de passe.
type shownChannel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Group  string `json:"group,omitempty"`
	Logo   bool   `json:"logo,omitempty"`
	Fav    bool   `json:"fav,omitempty"`
	Seen   int64  `json:"seen,omitempty"`
	Label  string `json:"label,omitempty"`  // nom donné à la chaîne regardée
	Hidden bool   `json:"hidden,omitempty"` // masquée : hors de la mosaïque, dans « Chaînes masquées »
}

// nowNext : ce qui passe sur une chaîne (Now absent : aucun guide ne la connaît).
type nowNext struct {
	Now  *epg.Prog `json:"now,omitempty"`
	Next *epg.Prog `json:"next,omitempty"`
}

func (s *Server) channelRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	e := s.Engine
	store := e.Channels
	if e.Guide != nil {
		e.Guide.Country = func() string { return strings.ToLower(country()) }
	}
	mux.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		out := []shownChannel{}
		for _, c := range store.All() {
			out = append(out, shownChannel{c.ID(), c.Name, c.Group, c.Logo != "", c.Fav, c.Seen, c.Label, c.Hidden})
		}
		answer(w, out)
	})
	// Choix faits ici, repris tout de suite et donnés aux téléphones (home.Sync) : favori, masquée, récente, nom.
	type choice struct {
		On   bool
		Name string
	}
	read := func(r *http.Request) (channels.Channel, choice, error) {
		var q choice
		if r.ContentLength != 0 && json.NewDecoder(r.Body).Decode(&q) != nil {
			return channels.Channel{}, q, apierr.BadRequest
		}
		c, ok := store.Find(r.PathValue("id"))
		if !ok {
			return c, q, apierr.NotFound
		}
		return c, q, nil
	}
	devices := func() []config.Device { return e.Config.Get().Devices }
	do("POST /api/channels/{id}/fav", func(r *http.Request) error {
		c, body, err := read(r)
		if err != nil {
			return err
		}
		store.SetFav(c.ID(), body.On, devices())
		if e.Home != nil {
			if err := e.Home.ChannelFav(c.ID(), c, body.On); err != nil {
				return err
			}
		}
		e.Touch()
		return nil
	})
	do("POST /api/channels/{id}/hide", func(r *http.Request) error {
		c, body, err := read(r)
		if err != nil {
			return err
		}
		store.SetHidden(c.ID(), body.On, devices())
		if e.Home != nil {
			e.Home.ChannelOrder(map[bool]string{true: "hide", false: "unhide"}[body.On], c.URL, "")
		}
		e.Touch()
		return nil
	})
	do("POST /api/channels/{id}/forget", func(r *http.Request) error {
		c, _, err := read(r)
		if err != nil {
			return err
		}
		store.Forget(c.ID(), devices())
		if e.Home != nil {
			e.Home.ChannelOrder("forget", c.URL, "")
		}
		e.Touch()
		return nil
	})
	do("POST /api/channels/{id}/rename", func(r *http.Request) error {
		c, body, err := read(r)
		if err != nil {
			return err
		}
		if _, ok := store.Rename(c.ID(), body.Name, devices()); !ok {
			return apierr.BadRequest
		}
		if e.Home != nil {
			e.Home.ChannelOrder("rename", c.URL, strings.TrimSpace(body.Name))
		}
		e.Touch()
		return nil
	})
	// Programme : en ce moment et ensuite, pour les chaînes demandées (dans l'ordre : les guides de trois pays au plus,
	// ceux des premières, comme le téléphone), ou la grille d'une chaîne.
	mux.HandleFunc("POST /api/channels/now", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ IDs []string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&q) != nil || len(q.IDs) > 5000 {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		out := map[string]nowNext{}
		countries := []string{}
		for _, id := range q.IDs {
			c, ok := store.Find(id)
			if !ok || e.Guide == nil {
				continue
			}
			cc := e.Guide.CountryOf(c.Country)
			if !slices.Contains(countries, cc) {
				if len(countries) >= 3 {
					continue
				}
				countries = append(countries, cc)
			}
			if now, next, ok := e.Guide.NowNext(r.Context(), c.Name, cc, c.TvgID); ok {
				out[id] = nowNext{&now, next}
			}
			if r.Context().Err() != nil {
				return
			}
		}
		answer(w, out)
	})
	// La chaîne en cours sur la télé, si elle a été lancée d'ici (l'écran « En cours » ne connaît que l'empreinte de sa clé).
	mux.HandleFunc("GET /api/channels/cast", func(w http.ResponseWriter, _ *http.Request) {
		out := struct {
			ID string `json:"id,omitempty"`
		}{}
		if now := s.tv.Now(); now != nil && now.Live {
			if c, ok := store.Find(now.Key); ok {
				out.ID = c.ID()
			}
		}
		answer(w, out)
	})
	mux.HandleFunc("GET /api/channels/{id}/now", func(w http.ResponseWriter, r *http.Request) {
		c, ok := store.Find(r.PathValue("id"))
		out := nowNext{}
		if ok && e.Guide != nil {
			if now, next, ok := e.Guide.NowNext(r.Context(), c.Name, c.Country, c.TvgID); ok {
				out = nowNext{&now, next}
			}
		}
		answer(w, out)
	})
	mux.HandleFunc("GET /api/channels/{id}/schedule", func(w http.ResponseWriter, r *http.Request) {
		c, ok := store.Find(r.PathValue("id"))
		out := []epg.Prog{}
		if ok && e.Guide != nil {
			if p := e.Guide.Schedule(r.Context(), c.Name, c.Country, c.TvgID); p != nil {
				out = p
			}
		}
		answer(w, out)
	})
	mux.HandleFunc("GET /api/channels/{id}/logo", func(w http.ResponseWriter, r *http.Request) {
		file, err := store.Logo(r.Context(), r.PathValue("id"))
		logoReply(w, file, err)
	})
}

// logoReply envoie le logo gardé d'une chaîne, tel quel (PNG transparent, dessin SVG…).
func logoReply(w http.ResponseWriter, file string, err error) {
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
}

// watchChannel ouvre une chaîne sur la télé choisie, sinon sur ce PC (here : sur ce PC, même si une télé est choisie).
func (s *Server) watchChannel(ctx context.Context, id string, here bool) (watched, error) {
	c, ok := s.Engine.Channels.Find(id)
	if !ok {
		return watched{}, apierr.NotFound
	}
	e := s.Engine
	t := s.chosenTV()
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
