package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/history"
	"github.com/rollandostudio/tivicast-desktop/internal/media"
	"github.com/rollandostudio/tivicast-desktop/internal/nas"
	"github.com/rollandostudio/tivicast-desktop/internal/netx"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
	"github.com/rollandostudio/tivicast-desktop/internal/safefs"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

var (
	tvGone     = apierr.TVGone
	tvRefused  = &apierr.Error{Status: http.StatusBadGateway, Code: "tele_refuse", Message: "La télé ne sait pas lire cette vidéo."}
	nasGone    = &apierr.Error{Status: http.StatusBadGateway, Code: "source_injoignable", Message: "La source de cette vidéo ne répond pas."}
	tvShown    = &apierr.Error{Status: http.StatusBadGateway, Code: "tele_echec_montre", Message: "La télé ne lit pas cette vidéo (raison sur l'écran En cours)."}
	tvNotFound = &apierr.Error{Status: http.StatusNotFound, Code: "tele_introuvable", Message: "Aucune télé compatible trouvée à cette adresse."}
	tvPage     = &apierr.Error{Status: http.StatusConflict, Code: "chaine_page", Message: "Cette chaîne n'existe que sur sa page web."}
)

// video est de quoi lire une vidéo, d'où qu'elle vienne.
type video struct {
	key, title, poster, mime string
	root                     string // dossier partagé, pour un fichier de ce PC
	item                     catalog.Item
	src                      online.Source
}

const pcKey = "pc:"

func (s *Server) find(ctx context.Context, id string) (video, error) {
	e := s.Engine
	it, root, err := e.Catalog.Find(id)
	if err == nil {
		g := titles.Parse(it.Path)
		v := video{key: pcKey + it.ID, title: g.Title, mime: it.Mime, root: root, item: it}
		if m, ok := s.titles.Known(g.Key); ok && m.ID != 0 {
			v.title = m.Title
			if m.Poster != "" {
				v.poster = "https://image.tmdb.org/t/p/w342/" + m.Poster
			}
		}
		if g.Series && g.Sure {
			v.title += " " + episode(g)
		}
		f, _, err := safefs.Open(root, it.Path)
		if err != nil {
			return v, err
		}
		return v, f.Close()
	}
	if src, ok := e.Online.Source(ctx, id); ok {
		return video{key: src.Key, title: src.Title, poster: src.Poster, mime: src.Mime, src: src}, nil
	}
	if src, ok := s.services.Source(ctx, id); ok { // PeerTube, Internet Archive
		return video{key: src.Key, title: src.Title, poster: src.Poster, mime: src.Mime, src: src}, nil
	}
	if strings.HasPrefix(id, "h") { // commencée sur le téléphone
		for _, h := range e.History.All() {
			if orphan(h) == id && s.playable(h) {
				m := tv.FileMime(h.Key, "")
				return video{key: h.Key, title: h.Title, poster: h.Poster, mime: m, src: online.Source{URL: h.Key, Name: h.Title, Mime: m}}, nil
			}
		}
	}
	return video{}, err
}

func episode(g titles.Guess) string { return "S" + two(g.Season) + "E" + two(g.Episode) }
func two(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	b, _ := json.Marshal(n)
	return string(b)
}

func orphan(h history.Entry) string { return "h" + online.Hash(h.Key) }

// playable : une vidéo du téléphone que ce PC sait lire sans la ranger : celle d'un abonnement qu'il a, ou un lien direct
// (Link) vers un autre appareil que le téléphone.
func (s *Server) playable(h history.Entry) bool {
	return s.Engine.Online.Owned(h.Key) || h.Link && !h.Web && webAddress(h.Key) != nil
}

type watched struct {
	Player string `json:"player,omitempty"`
	TV     string `json:"tv,omitempty"`
}

// watch lit une vidéo sur la télé choisie, sinon dans un lecteur de ce PC, là où l'on s'était arrêté sauf restart.
// here : sur ce PC même si une télé est choisie (« Lire sur cet ordinateur » du clic droit).
func (s *Server) watch(ctx context.Context, id string, restart, here bool) (watched, error) {
	v, err := s.find(ctx, id)
	if err != nil {
		return watched{}, err
	}
	return s.watchVideo(ctx, v, restart, here)
}

// watchVideo lit v sur la télé choisie (sauf here), sinon dans un lecteur de ce PC.
func (s *Server) watchVideo(ctx context.Context, v video, restart, here bool) (watched, error) {
	var err error
	start := 0.0
	if !restart {
		start = s.Engine.History.Get(v.key).Resume()
	}
	s.mu.Lock()
	s.names[v.key] = [2]string{v.title, v.poster}
	s.mu.Unlock()
	if t := s.chosenTV(); t.ID != "" && !here {
		m, g := s.media(v, start)
		if err = s.castVideo(ctx, v, m, t.ID, g); err == nil {
			s.startedVideo(v)
		}
		return watched{TV: t.Name}, err
	}
	play := system.Play{Start: start, Progress: func(pos, dur float64) { s.progress(v.key, pos, dur, false) }}
	name := ""
	player := s.Engine.Config.Get().Player
	if v.root != "" {
		open := s.Open
		if open == nil {
			open = system.PlayVideo
		}
		name, err = open(player, filepath.Join(v.root, filepath.FromSlash(v.item.Path)), v.mime, play)
	} else {
		address := v.src.URL
		if v.src.Host != nil {
			f, e := nas.Open(ctx, *v.src.Host, v.src.Path) // la vraie raison tout de suite, plutôt qu'un lecteur vide
			if e != nil {
				s.Engine.Log.Warn("disque réseau injoignable", "err", e)
				return watched{}, nasGone
			}
			f.Close()
			base, e := s.Engine.VideoBase("127.0.0.1")
			if e != nil {
				return watched{}, e
			}
			address = base + s.stream(v)
		}
		name, err = s.openStream(player, address, nil, play)
	}
	if err == nil {
		s.startedVideo(v)
	}
	return watched{Player: name}, playerError(err)
}

// startedVideo : une vidéo est partie (télé ou lecteur du PC). Elle entre tout de suite dans « Reprendre », avec son titre
// et son image, comme sur le téléphone (Library.addRecent) : un film libre lu dans le VLC de snap n'y entrait jamais, la
// position n'arrivant que du lecteur (retour du 22/12). Revue en entier : elle repart du début.
func (s *Server) startedVideo(v video) {
	old := s.Engine.History.Get(v.key)
	e := old
	e.Key, e.Started, e.Removed = v.key, true, false
	if v.title != "" {
		e.Title = v.title
	}
	if v.poster != "" {
		e.Poster = v.poster
	}
	if old.Finished() {
		e.Pos, e.Done = 0, false
	}
	s.Engine.Watched(e)
}

func (s *Server) openStream(player, address string, headers map[string]string, p system.Play) (string, error) {
	stream := s.Stream
	if stream == nil {
		stream = system.PlayStream
	}
	return stream(player, address, headers, s.relay.Open, p)
}

func playerError(err error) error {
	if errors.Is(err, system.ErrNoPlayer) {
		return noPlayer
	} else if errors.Is(err, system.ErrChoose) {
		return choosePlayer
	}
	return err
}

// stream sert une vidéo d'ailleurs par ce PC.
func (s *Server) stream(v video) string {
	if h := v.src.Host; h != nil {
		return s.Engine.Streams.OpenFile(func(ctx context.Context) (io.ReadSeekCloser, error) { return nas.Open(ctx, *h, v.src.Path) }, v.src.Name)
	}
	return s.Engine.Streams.Open(v.src.URL, nil, false, v.src.Name)
}

// media prépare une vidéo pour la télé (ses sous-titres : voir castVideo). g : le lien d'une vidéo de ce PC.
func (s *Server) media(v video, start float64) (tv.Media, *media.Grant) {
	m := tv.Media{Key: v.key, Title: v.title, Poster: v.poster, Mime: v.mime, Start: start}
	if v.root == "" {
		m.Path = s.stream(v)
		return m, nil
	}
	g := s.Engine.Media.Grant(&media.Grant{Root: v.root, Path: v.item.Path, Mime: v.mime, Device: engine.OwnDevice, Video: true, TV: true})
	m.Path, m.Retype = g.URLPath(), g.Retype
	return m, g
}

// cast envoie une vidéo, ou une photo (Mime image/…), à la télé.
func (s *Server) cast(ctx context.Context, id string, m tv.Media) error {
	send := s.tv.Play
	if strings.HasPrefix(m.Mime, "image/") {
		send = s.tv.ShowImage
	}
	err := send(ctx, id, m)
	switch {
	case errors.Is(err, tv.ErrGone):
		go s.tv.Search(true) // elle a pu changer d'adresse
		return tvGone
	case err != nil && ctx.Err() == nil:
		if n := s.tv.Now(); n != nil && n.Key == m.Key && n.Error != "" {
			return tvShown // l'écran « En cours » dit déjà pourquoi
		}
		return tvRefused
	}
	if d, ok := s.tv.Find(id); ok {
		s.keepTV(d)
	}
	return nil
}

// chosenTV : la télé choisie, si elle est allumée. Éteinte, elle reste retenue (montrée « éteinte ? ») mais la vidéo se
// lit sur ce PC, comme le téléphone lit sur lui-même ; rallumée, elle redevient la télé choisie d'elle-même.
func (s *Server) chosenTV() config.TV {
	t := s.Engine.Config.Get().TV
	if t.ID != "" && !s.tv.Awake(t.ID) {
		return config.TV{}
	}
	return t
}

func (s *Server) keepTV(d tv.Device) {
	t := config.TV{ID: d.ID, Name: d.Name, Location: d.Location, Cast: d.Cast}
	if c := s.Engine.Config.Get(); c.TV.ID == t.ID && c.TV != t {
		_ = s.Engine.Config.Update(func(c *config.Data) error { c.TV = t; return nil })
	}
}

func (s *Server) progress(key string, pos, dur float64, done bool) {
	s.mu.Lock()
	n := s.names[key]
	s.mu.Unlock()
	old := s.Engine.History.Get(key)
	// Started : lancée ici (startedVideo), elle reste dans « Reprendre » quand la position arrive.
	e := history.Entry{Key: key, Pos: pos, Dur: dur, Done: done, Title: n[0], Poster: n[1], Started: old.Started}
	if !done && old.Pos == pos && old.Dur == dur {
		return
	}
	e.Done = e.Finished()
	s.Engine.Watched(e)
}

// shownEntry : un relevé, pour la fenêtre. Orphan : une vidéo du téléphone que ce PC ne sait pas ranger.
type shownEntry struct {
	ID     string  `json:"id"`
	Pos    float64 `json:"pos"`
	Dur    float64 `json:"dur"`
	Done   bool    `json:"done"`
	Resume float64 `json:"resume"`
	At     int64   `json:"at"`
	Title  string  `json:"title,omitempty"`
	Poster bool    `json:"poster,omitempty"`
	Orphan bool    `json:"orphan,omitempty"`
	// Removed : retirée de « Reprendre » (ici ou sur un téléphone) ; un épisode fini n'y propose plus le suivant.
	Removed bool `json:"removed,omitempty"`
	// Vidéo d'un site (navigateur) : sa page, sa série (SID : site et nom), son épisode ; Started : lancée, à reprendre ;
	// Next : l'épisode suivant, une fois celui-ci fini.
	Web     bool     `json:"web,omitempty"`
	Page    string   `json:"page,omitempty"`
	Series  string   `json:"series,omitempty"`
	SID     string   `json:"sid,omitempty"`
	Season  int      `json:"season,omitempty"`
	Episode int      `json:"ep,omitempty"`
	Started bool     `json:"started,omitempty"`
	Next    *webItem `json:"next,omitempty"`
}

// webItem : un épisode d'une série d'un site, pour la fenêtre.
type webItem struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Title   string `json:"title,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"ep"`
}

// webID : l'identifiant, pour la fenêtre, d'une page vue dans le navigateur.
func webID(page string) string { return "w" + online.Hash(page) }

// webKeyOf retrouve la page d'un identifiant webID : dans l'historique, sinon dans les listes d'épisodes.
func (s *Server) webKeyOf(id string) (history.Entry, bool) {
	h := s.Engine.History
	for _, x := range h.All() {
		if x.Web && webID(x.Key) == id {
			return x, true
		}
	}
	for sid, eps := range h.AllEpisodes() {
		for _, e := range eps {
			if webID(e.URL) == id {
				return history.Entry{Key: e.URL, Web: true, Title: e.Title, Season: e.Season, Episode: e.Episode, Series: s.seriesName(sid)}, true
			}
		}
	}
	return history.Entry{}, false
}

// seriesName : le nom d'une série tel que l'historique l'écrit (l'identifiant le met en minuscules).
func (s *Server) seriesName(sid string) string {
	for _, x := range s.Engine.History.All() {
		if x.Web && history.SeriesID(x.Key, x.Series) == sid {
			return x.Series
		}
	}
	_, name, _ := strings.Cut(sid, "|")
	return name
}

func (s *Server) watchRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	e := s.Engine
	fail := func(w http.ResponseWriter, err error) {
		if apierr.From(err) == apierr.Internal {
			e.Log.Error("lecture impossible", "err", err)
		}
		apierr.Write(w, err)
	}
	mux.HandleFunc("POST /api/watch/{id}", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		out, err := s.watch(r.Context(), r.PathValue("id"), q.Has("restart"), q.Has("here"))
		if err != nil {
			fail(w, err)
			return
		}
		answer(w, out)
	})
	mux.HandleFunc("POST /api/channels/{id}/watch", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		out, err := s.watchChannel(r.Context(), id, r.URL.Query().Has("here"))
		if err != nil {
			fail(w, err)
			return
		}
		e.Channels.Watched(id, e.Config.Get().Devices) // « Chaînes » de l'accueil : les dernières regardées
		e.Touch()
		answer(w, out)
	})
	mux.HandleFunc("GET /api/history", func(w http.ResponseWriter, _ *http.Request) {
		out := []shownEntry{}
		var lists map[string][]history.WebEp
		eps := func(sid string) []history.WebEp {
			if lists == nil {
				lists = e.History.AllEpisodes()
			}
			return lists[sid]
		}
		for _, h := range e.History.All() {
			x := shownEntry{Pos: h.Pos, Dur: h.Dur, Done: h.Finished(), Resume: h.Resume(), At: h.At, Title: h.Title, Poster: h.Poster != "", Removed: h.Removed, Started: h.Started}
			if id, ok := strings.CutPrefix(h.Key, pcKey); ok {
				x.ID = id
			} else if id, ok := e.Online.ByKey(h.Key); ok {
				x.ID = id
			} else if id, ok := s.services.ByKey(h.Key); ok {
				x.ID = id
			} else if h.Title != "" && s.playable(h) {
				x.ID, x.Orphan, x.Started = orphan(h), true, h.Started
			} else if h.Web && webAddress(h.Key) != nil {
				x.ID, x.Web, x.Page, x.Series, x.Season, x.Episode, x.Started = webID(h.Key), true, h.Key, h.Series, h.Season, h.Episode, h.Started
				x.SID = history.SeriesID(h.Key, h.Series)
				if x.SID != "" && x.Done {
					if n, ok := webNext(h, eps(x.SID)); ok {
						x.Next = &webItem{ID: webID(n.URL), URL: n.URL, Title: n.Title, Season: n.Season, Episode: n.Episode}
					}
				}
			} else {
				continue
			}
			out = append(out, x)
		}
		answer(w, out)
	})
	// Les épisodes d'une série vue dans le navigateur : ceux que ses pages ont montrés, et ceux déjà lancés.
	mux.HandleFunc("GET /api/browser/episodes", func(w http.ResponseWriter, r *http.Request) {
		sid := r.URL.Query().Get("sid")
		by := map[string]webItem{}
		for _, x := range e.History.Episodes(sid) {
			by[x.URL] = webItem{ID: webID(x.URL), URL: x.URL, Title: x.Title, Season: x.Season, Episode: x.Episode}
		}
		for _, h := range e.History.All() {
			if _, ok := by[h.Key]; !ok && h.Web && h.Episode > 0 && sid != "" && history.SeriesID(h.Key, h.Series) == sid {
				by[h.Key] = webItem{ID: webID(h.Key), URL: h.Key, Title: h.Title, Season: h.Season, Episode: h.Episode}
			}
		}
		out := make([]webItem, 0, len(by))
		for _, x := range by {
			out = append(out, x)
		}
		sort.Slice(out, func(i, j int) bool {
			a, b := out[i], out[j]
			return a.Season < b.Season || a.Season == b.Season && (a.Episode < b.Episode || a.Episode == b.Episode && a.URL < b.URL)
		})
		answer(w, out)
	})
	do("POST /api/seen", func(r *http.Request) error {
		var q struct {
			IDs    []string
			Done   bool
			Forget bool // « Retirer de Reprendre », « Série terminée » : retirée aussi des téléphones reliés
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.IDs) > 2000 {
			return apierr.BadRequest
		}
		webOf := func(id string) (history.Entry, bool) {
			if !strings.HasPrefix(id, "w") {
				return history.Entry{}, false
			}
			return s.webKeyOf(id)
		}
		for _, id := range q.IDs {
			key := ""
			if it, _, err := e.Catalog.Find(id); err == nil {
				key = pcKey + it.ID
			} else if src, ok := e.Online.Source(r.Context(), id); ok {
				key = src.Key
			} else if src, ok := s.services.Source(r.Context(), id); ok {
				key = src.Key
			} else if w, ok := webOf(id); ok {
				h := e.History.Get(w.Key)
				if !h.Web { // épisode de la liste, pas encore lancé
					h = w
				}
				h.Key, h.Done = w.Key, q.Done && !q.Forget
				if !h.Done {
					h.Pos = 0
				}
				h.Started = h.Started && !q.Forget
				h.Removed = q.Forget
				e.Watched(h)
				continue
			} else {
				for _, h := range e.History.All() {
					if orphan(h) == id {
						key = h.Key
					}
				}
			}
			if key == "" {
				continue
			}
			h := e.History.Get(key)
			h.Key, h.Done, h.Removed = key, q.Done, q.Forget
			if !q.Done {
				h.Pos, h.Started = 0, false // à revoir : plus dans « Reprendre » tant qu'elle n'est pas relancée
			}
			e.Watched(h)
		}
		return nil
	})
	// Films d'abonnement, films libres et disques réseau.
	mux.HandleFunc("GET /api/online", func(w http.ResponseWriter, _ *http.Request) {
		list, files, folders := e.Online.All()
		s.askOnline()
		rev, loading := e.Online.Rev()
		answer(w, map[string]any{"rev": rev, "loading": loading, "titles": list, "files": files, "folders": folders})
	})
	mux.HandleFunc("GET /api/online/{id}", func(w http.ResponseWriter, r *http.Request) {
		i, ok := e.Online.Info(r.Context(), r.PathValue("id"))
		if !ok {
			apierr.Write(w, apierr.NotFound)
			return
		}
		out := struct {
			titles.Detail
			Parts []online.Episode `json:"parts,omitempty"`
		}{Parts: i.Episodes}
		series := i.Type == "show"
		id := i.TMDB
		if id == 0 {
			g := titles.Guess{Title: i.Title.Title, Year: i.Year, Series: series, Key: "?" + i.ID}
			if i.Guess != nil {
				g = *i.Guess
			}
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			if m, err := s.titles.Lookup(ctx, s.lang(), g); err == nil {
				id = m.ID
			}
			cancel()
		}
		if id != 0 {
			if d, err := s.titles.Detail(r.Context(), s.lang(), series, id); err == nil {
				out.Detail = d
			}
		}
		if out.Overview == "" {
			out.Overview = i.Plot
		}
		if out.Runtime == 0 {
			out.Runtime = i.Minutes
		}
		if out.Rating == 0 {
			out.Rating = i.Rating
		}
		answer(w, out)
	})
	image := func(w http.ResponseWriter, r *http.Request, file string, err error) {
		var b []byte
		if err == nil {
			b, err = os.ReadFile(file)
		}
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "max-age=604800")
		_, _ = w.Write(b)
	}
	mux.HandleFunc("GET /api/online/{id}/poster", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if strings.HasPrefix(id, "h") || strings.HasPrefix(id, "w") {
			for _, h := range e.History.All() {
				if orphan(h) == id || h.Web && webID(h.Key) == id {
					file, err := e.Online.Cover(r.Context(), h.Poster)
					image(w, r, file, err)
					return
				}
			}
		}
		file, err := e.Online.Poster(r.Context(), id)
		if err != nil { // vidéo de PeerTube ou d'Internet Archive lancée d'une recherche : l'image notée à son lancement
			for _, h := range e.History.All() {
				if got, ok := s.services.ByKey(h.Key); ok && got == id && h.Poster != "" {
					file, err = e.Online.Cover(r.Context(), h.Poster)
					break
				}
			}
		}
		image(w, r, file, err)
	})
	// La télé. Une chaîne : son logo tel que ses tuiles le montrent, d'où qu'elle ait été lancée (Cover réduit les affiches
	// en JPEG sur du noir : un logo détouré venu du téléphone y prenait un fond noir, et un dessin SVG n'y passait pas).
	mux.HandleFunc("GET /api/cast/poster", func(w http.ResponseWriter, r *http.Request) {
		now := s.tv.Now()
		if now == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if now.Live && e.Channels != nil {
			if file, err := e.Channels.CastLogo(r.Context(), now.Key, now.Poster, now.Title); err == nil {
				logoReply(w, file, nil)
				return
			}
		}
		file, err := e.Online.Cover(r.Context(), now.Poster)
		image(w, r, file, err)
	})
	do("POST /api/tv/search", func(*http.Request) error { s.tv.Search(true); return nil })
	do("POST /api/tv", func(r *http.Request) error {
		var q struct{ ID string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		t := config.TV{}
		if q.ID != "" {
			d, ok := s.tv.Find(q.ID)
			if !ok {
				return apierr.NotFound
			}
			t = config.TV{ID: d.ID, Name: d.Name, Location: d.Location, Cast: d.Cast}
		}
		if err := e.Config.Update(func(c *config.Data) error { c.TV = t; return nil }); err != nil {
			return err
		}
		e.Touch()
		return nil
	})
	// L'aide (help.js) : les adresses de ce PC sur le réseau de la maison (« Ce PC est sur le réseau · 192.168.1.20 »).
	mux.HandleFunc("GET /api/help", func(w http.ResponseWriter, _ *http.Request) {
		ips := []string{}
		_, all := netx.Interfaces()
		for _, a := range all {
			if a.Is4() && a.IsPrivate() {
				ips = append(ips, a.String())
			}
		}
		answer(w, map[string]any{"ips": ips})
	})
	// « Ajouter une télé par adresse IP » (comme le téléphone) : trouvée, elle devient la télé choisie.
	mux.HandleFunc("POST /api/tv/add", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Address string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		d, err := s.tv.AddByIP(ctx, q.Address)
		if err != nil {
			apierr.Write(w, tvNotFound)
			return
		}
		t := config.TV{ID: d.ID, Name: d.Name, Location: d.Location, Cast: d.Cast}
		if err := e.Config.Update(func(c *config.Data) error { c.TV = t; return nil }); err != nil {
			apierr.Write(w, err)
			return
		}
		e.Touch()
		answer(w, d)
	})
	// « Se déconnecter de … » : la télé n'est plus choisie ; ce que ce PC y lisait s'arrête (elle revient à ce qu'elle
	// montrait avant), comme TvCast.disconnect du téléphone.
	do("POST /api/tv/disconnect", func(r *http.Request) error {
		id := e.Config.Get().TV.ID
		if n := s.tv.Now(); n != nil && id != "" && n.TV == id {
			_ = s.tv.Order(r.Context(), "stop", 0)
		}
		if err := e.Config.Update(func(c *config.Data) error { c.TV = config.TV{}; return nil }); err != nil {
			return err
		}
		e.Touch()
		return nil
	})
	do("POST /api/cast/{what}", func(r *http.Request) error {
		var q struct{ Value float64 }
		_ = json.NewDecoder(r.Body).Decode(&q)
		switch what := r.PathValue("what"); what {
		case "toggle", "stop", "seek", "volume":
			if s.tv.Order(r.Context(), what, q.Value) != nil && what != "stop" {
				return tvGone
			}
			return nil
		}
		return apierr.NotFound
	})
}

// askOnline demande à TMDB les affiches des films libres et des disques réseau.
func (s *Server) askOnline() {
	files, free := s.Engine.Online.Guesses()
	s.titles.Also(s.lang(), append(files, free...))
}
