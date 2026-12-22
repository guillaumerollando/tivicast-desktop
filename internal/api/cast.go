package api

import (
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// castReply est ce que ce PC passe sur une télé, vu par le téléphone. Jamais l'adresse de la vidéo : celle d'un abonnement
// contient un mot de passe.
type castReply struct {
	Playing bool    `json:"playing"`
	Title   string  `json:"title,omitempty"`
	Poster  string  `json:"poster,omitempty"`
	State   string  `json:"state,omitempty"`
	Pos     float64 `json:"pos"`
	Dur     float64 `json:"dur"`
	At      int64   `json:"at"`
	// Since : début de cette lecture (ms) ; avec TV, le téléphone reconnaît la même lecture d'un relevé à l'autre.
	Since  int64  `json:"since,omitempty"`
	Volume int    `json:"volume"`
	Live   bool   `json:"live"`
	TV     string `json:"tv,omitempty"`
	// Host : l'adresse de la télé sur le réseau, pour que le téléphone la reconnaisse parmi les siennes.
	Host string `json:"host,omitempty"`
	// Key : la clé commune de la vidéo (« pc:<identifiant> » fichier de ce PC, « smb:<appareil>/<chemin> » partage), pour que
	// le téléphone puisse la reprendre lui-même ; jamais une adresse (celle d'un abonnement contient un mot de passe).
	Key string `json:"key,omitempty"`
}

func (s *Server) castNow() castReply {
	var n *tv.Now
	if s.TV != nil {
		n = s.TV.Now()
	}
	if n == nil || n.From != "" { // la lecture d'un téléphone n'est pas à lui montrer comme celle de ce PC
		return castReply{Volume: -1}
	}
	out := castReply{Playing: true, Title: n.Title, Poster: publicImage(n.Poster), State: n.State, Pos: n.Pos, Dur: n.Dur, At: n.At, Since: n.Since,
		Volume: n.Volume, Live: n.Live, Key: sharedKey(n.Key)}
	if d, ok := s.TV.Find(n.TV); ok {
		out.TV, out.Host = d.Name, tv.HostOf(d)
	}
	return out
}

// castAnnounce : le téléphone dit ce qu'il passe sur une télé (playing faux : plus rien), dès qu'il commence à l'envoyer
// puis à chaque changement. Sur la télé où passait la vidéo de ce PC, ce PC la lâche ; son écran « En cours » montre la
// lecture du téléphone comme une des siennes. Même forme que GET /v1/cast.
func (s *Server) castAnnounce(w http.ResponseWriter, r *http.Request, d config.Device) error {
	var q struct {
		Playing bool    `json:"playing"`
		Title   string  `json:"title"`
		Poster  string  `json:"poster"`
		State   string  `json:"state"`
		Pos     float64 `json:"pos"`
		Dur     float64 `json:"dur"`
		Live    bool    `json:"live"`
		TV      string  `json:"tv"`
		Host    string  `json:"host"`
	}
	if err := read(r, &q); err != nil {
		return err
	}
	if s.TV == nil {
		return apierr.NotFound
	}
	s.TV.Announced(d.ID, d.Name, tv.Announce{Playing: q.Playing, Title: trim(q.Title, 300), Poster: publicImage(q.Poster), State: q.State,
		Pos: q.Pos, Dur: q.Dur, Live: q.Live, TV: trim(q.TV, 200), Host: trim(q.Host, 64)})
	return reply(w, r, s.castNow())
}

func trim(v string, n int) string {
	if len(v) > n {
		return v[:n]
	}
	return v
}

// sharedKey ne garde que les clés sans secret : fichier de ce PC ou partage réseau (son compte reste sur chaque appareil).
func sharedKey(key string) string {
	if strings.HasPrefix(key, "pc:") || strings.HasPrefix(key, "smb:") {
		return key
	}
	return ""
}

// publicImage ne garde une affiche que si son adresse ne cache rien : ni identifiant, ni paramètre.
func publicImage(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Host == "" {
		return ""
	}
	return address
}

func (s *Server) cast(w http.ResponseWriter, r *http.Request, _ config.Device) error {
	return reply(w, r, s.castNow())
}

func (s *Server) castOrder(w http.ResponseWriter, r *http.Request, _ config.Device) error {
	what := r.PathValue("what")
	switch what {
	case "toggle", "seek", "stop", "volume":
	default:
		return apierr.NotFound
	}
	var q struct {
		Value float64 `json:"value"`
	}
	if r.ContentLength != 0 {
		if err := read(r, &q); err != nil {
			return err
		}
	}
	if !s.castNow().Playing {
		return apierr.NotFound
	}
	if err := s.TV.Order(r.Context(), what, q.Value); err != nil && what != "stop" {
		s.Log.Info("la télé refuse l'ordre", "ordre", what, "err", err)
		return apierr.TVGone
	}
	return reply(w, r, s.castNow())
}

// CastChanged prévient les téléphones quand ce qui passe sur la télé a changé pour eux : autre vidéo, autre état, volume,
// ou une place qui ne suit plus l'écoulement du temps (avance, recul). Le reste, le téléphone le calcule.
func (s *Server) CastChanged() {
	n := s.castNow()
	s.mu.Lock()
	last := s.lastCast
	s.lastCast = n
	s.mu.Unlock()
	same := n.Playing == last.Playing && n.Title == last.Title && n.State == last.State && n.Volume == last.Volume &&
		n.TV == last.TV && n.Since == last.Since && math.Abs(n.Dur-last.Dur) < 2
	if same && last.State == tv.Playing {
		guess := last.Pos + float64(n.At-last.At)/1000
		same = math.Abs(n.Pos-guess) < 2.5
	} else if same {
		same = math.Abs(n.Pos-last.Pos) < 2.5
	}
	if !same {
		s.Catalog.Hub.Publish(events.Event{Type: events.CastChanged})
	}
}
