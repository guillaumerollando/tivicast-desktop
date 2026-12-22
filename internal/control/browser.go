package control

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/history"
	"github.com/rollandostudio/tivicast-desktop/internal/home"
	"github.com/rollandostudio/tivicast-desktop/internal/lang"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// Navigateur : la fenêtre du navigateur repère les vidéos d'une page et les envoie ici, comme le fait l'appli du
// téléphone. Le site lui-même ne parle jamais à ce programme : seul le code Go de la fenêtre le fait.

// WebVideo : une vidéo repérée dans une page. Headers ne garde que les en-têtes dont un site a besoin pour la servir.
type WebVideo struct {
	URL, Page, Title, Image string
	HLS, Here               bool // Here : sur ce PC même si une télé est choisie
	Headers                 map[string]string
	Meta                    PageMeta // ce que la page dit de la série et de ses épisodes
}

// Favorite : un site gardé dans les favoris du navigateur (internal/home : en commun avec les téléphones).
type Favorite = home.Favorite

var webRefused = &apierr.Error{Status: http.StatusBadRequest, Code: "adresse_refusee", Message: "Cette adresse ne peut pas être lue."}

// Les seuls en-têtes transmis : ceux que les sites vérifient avant de servir une vidéo.
var webHeaders = []string{"Referer", "Origin", "User-Agent", "Cookie"}

func (s *Server) browserRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	e := s.Engine
	// Phrases du navigateur dans la langue du programme, et s'il y a une télé choisie.
	mux.HandleFunc("GET /api/browser", func(w http.ResponseWriter, _ *http.Request) {
		code := s.lang()
		texts := map[string]string{}
		var all map[string]any
		_ = json.Unmarshal(lang.Raw(code), &all)
		for k, v := range all {
			if t, ok := v.(string); ok && (strings.HasPrefix(k, "browser.") || strings.HasPrefix(k, "errors.")) {
				texts[k] = t
			}
		}
		answer(w, map[string]any{"lang": code, "tv": s.chosenTV().ID != "", "texts": texts})
	})
	mux.HandleFunc("POST /api/browser/play", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		var q WebVideo
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		out, err := s.watchWeb(r.Context(), q)
		if err != nil {
			if apierr.From(err) == apierr.Internal {
				e.Log.Error("lecture d'une page web impossible", "err", withoutAddress(err))
			}
			apierr.Write(w, err)
			return
		}
		answer(w, out)
	})
	mux.HandleFunc("GET /api/browser/favorites", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, s.favorites())
	})
	do("POST /api/browser/favorites", func(r *http.Request) error {
		var q struct {
			URL, Title, Icon, Image string
			Remove, Rename          bool // Rename : seulement le nom change, le favori garde sa place
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || webAddress(q.URL) == nil {
			return apierr.BadRequest
		}
		title := []rune(strings.TrimSpace(q.Title))
		if len(title) > 120 {
			title = title[:120]
		}
		return e.Home.EditSites(func(old []Favorite) []Favorite {
			list := []Favorite{}
			for _, f := range old {
				if f.URL != q.URL {
					list = append(list, f)
				} else if q.Rename && len(title) > 0 {
					f.Title = string(title)
					list = append(list, f)
				}
			}
			if !q.Remove && !q.Rename {
				f := Favorite{URL: q.URL, Title: string(title)}
				if webAddress(q.Icon) != nil && len(q.Icon) < 2048 {
					f.Icon = q.Icon
				}
				if webAddress(q.Image) != nil && len(q.Image) < 2048 {
					f.Image = q.Image
				}
				list = append([]Favorite{f}, list...) // le dernier ajouté en premier
			}
			return list
		})
	})
}

func (s *Server) favorites() []Favorite { return home.Sites(s.Engine.Config.Dir()) }

// watchWeb lit une vidéo d'une page sur la télé choisie, sinon dans un lecteur de ce PC.
func (s *Server) watchWeb(ctx context.Context, q WebVideo) (watched, error) {
	u := webAddress(q.URL)
	// Liste fabriquée dans la page (inline.go) : servie par le relais de ce PC, avec les en-têtes de son cadre.
	inline, isInline := s.inline.headersOf(q.URL)
	if isInline && s.Engine.Relay.IsInline(q.URL) {
		u, _ = url.Parse(q.URL)
		q.HLS = true
	} else if isInline = false; u == nil {
		return watched{}, webRefused
	}
	q.URL = u.String()
	headers := map[string]string{}
	for _, k := range webHeaders {
		if v := q.Headers[k]; v != "" && len(v) < 8<<10 && !strings.ContainsAny(v, "\r\n") {
			headers[k] = v
		}
	}
	if isInline {
		headers = inline
	}
	// L'historique retient la page : c'est elle qu'on retrouve, l'adresse de la vidéo change souvent.
	key := q.URL
	if p := webAddress(q.Page); p != nil {
		key = p.String()
	}
	poster := ""
	if webAddress(q.Image) != nil {
		poster = q.Image
	}
	title := strings.TrimSpace(q.Title)
	if title == "" {
		title = path.Base(u.Path)
	}
	e := s.Engine
	show := webSeries(key, title, q.Meta)
	if show.Title != "" {
		title = show.Title
	}
	start := e.History.Get(key).Resume()
	s.mu.Lock()
	s.names[key] = [2]string{title, poster}
	s.mu.Unlock()
	dash := strings.HasSuffix(strings.ToLower(u.Path), ".mpd")
	if t := s.chosenTV(); t.ID != "" && !q.Here {
		if dash { // ni les télés ni notre serveur ne lisent le DASH
			return watched{}, tvRefused
		}
		m := tv.Media{Key: key, Title: title, Poster: poster, Start: start}
		if q.HLS {
			// Comme une chaîne : un flux continu pour la télé, la liste HLS telle quelle pour Google Cast.
			m.Live, m.Mime = true, "video/mp2t"
			m.Path = e.Streams.Open(q.URL, headers, true, "video.ts")
			var err error
			if m.HLS, err = e.Relay.OpenAt(engine.RelayPath, q.URL, headers); err != nil {
				return watched{}, err
			}
			// Une vidéo (liste finie), pas un direct : comme le téléphone, elle reprend où on s'était arrêté et se
			// retient dans l'historique. Télé DLNA : flux continu à partir de la bonne place, renvoyé pour s'y déplacer ;
			// Google Cast : la liste HLS, lue à partir de Start.
			if info, err := e.Streams.Probe(ctx, q.URL, headers); err == nil && info.VOD && info.Dur > 0 {
				m.Live, m.Continuous, m.Dur = false, true, info.Dur
				m.Restart = func(at float64) tv.Media {
					x := m
					x.Start, x.Offset = at, info.At(at)
					x.Path = e.Streams.OpenFrom(q.URL, headers, "video.ts", at)
					return x
				}
				m = m.Restart(start)
			}
		} else {
			name := path.Base(u.Path)
			if !strings.Contains(name, ".") {
				name = "video.mp4"
			}
			m.Mime, m.Path = tv.FileMime(q.URL, ""), e.Streams.Open(q.URL, headers, false, name)
		}
		if err := s.cast(ctx, t.ID, m); err != nil {
			return watched{}, err
		}
		s.startedWeb(key, title, poster, show)
		return watched{TV: t.Name}, nil
	}
	play := system.Play{Start: start, Progress: func(pos, dur float64) { s.progress(key, pos, dur, false) }}
	name, err := s.openStream(e.Config.Get().Player, q.URL, headers, play)
	if err == nil {
		s.startedWeb(key, title, poster, show)
	}
	return watched{Player: name}, playerError(err)
}

// startedWeb : la vidéo d'une page est partie (télé ou lecteur du PC). Elle entre dans « Reprendre », comme sur le
// téléphone ; la position viendra de la télé (ou du lecteur, s'il la dit). Épisode N d'une série : les épisodes d'avant
// que la page montre sont marqués vus (règle de Guillaume), sa liste d'épisodes est gardée pour y revenir.
func (s *Server) startedWeb(key, title, poster string, show webShow) {
	h := s.Engine.History
	old := h.Get(key)
	e := old
	e.Key, e.Web, e.Started, e.Removed, e.Title = key, true, true, false, title
	if poster != "" {
		e.Poster = poster
	}
	if show.Series != "" {
		e.Series, e.Season, e.Episode = show.Series, show.Season, show.Episode
	}
	if old.Finished() { // revue : elle repart du début
		e.Pos, e.Done = 0, false
	}
	if id := history.SeriesID(key, show.Series); id != "" {
		h.SetEpisodes(id, show.Eps)
		at := time.Now().UnixMilli() - 1000
		var seen []history.Entry
		for _, x := range h.Episodes(id) {
			if x.URL == key || !(x.Season < show.Season || x.Season == show.Season && x.Episode < show.Episode) {
				continue
			}
			p := h.Get(x.URL)
			if p.Done {
				continue
			}
			p.Key, p.Web, p.Done, p.At = x.URL, true, true, at-int64(len(seen))
			p.Series, p.Season, p.Episode = show.Series, x.Season, x.Episode
			if p.Title == "" {
				p.Title = x.Title
			}
			seen = append(seen, p)
		}
		h.SetAt(seen)
	}
	s.Engine.Watched(e)
}

// webAddress rend une adresse web lisible, ou rien : pas de fichier local, ni ce PC lui-même (un site pourrait sinon
// faire lire au programme ses propres adresses).
func webAddress(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil || len(s) > 8<<10 || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return nil
	}
	if ip := net.ParseIP(h); ip != nil && (ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast()) {
		return nil
	}
	u.Fragment, u.RawFragment = "", ""
	return u
}

// withoutAddress retire l'adresse d'une erreur réseau : le journal ne dit jamais quels sites ont été visités.
func withoutAddress(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
