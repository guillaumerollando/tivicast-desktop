// Package api : les commandes de l'appli, en HTTPS. Le contrat est dans openapi.yaml ; un test vérifie que les deux
// disent la même chose.
package api

import (
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/history"
	"github.com/rollandostudio/tivicast-desktop/internal/home"
	"github.com/rollandostudio/tivicast-desktop/internal/media"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
	"github.com/rollandostudio/tivicast-desktop/internal/pack"
	"github.com/rollandostudio/tivicast-desktop/internal/pairing"
	"github.com/rollandostudio/tivicast-desktop/internal/profiles"
	"github.com/rollandostudio/tivicast-desktop/internal/sources"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
	"github.com/rollandostudio/tivicast-desktop/internal/watchlist"
)

const (
	// Version du protocole, et plus ancienne version de l'appli encore acceptée.
	Version    = 1
	MinVersion = 1

	answerTime = 15 * time.Second
	pingEvery  = 40 * time.Second
	maxBody    = 16 << 10
	maxList    = 32 << 20 // liste de chaînes
	listTime   = time.Minute
	verifyAge  = 30 * time.Second
)

// Server répond aux téléphones.
type Server struct {
	Config    *config.Store
	Catalog   *catalog.Catalog
	Pairing   *pairing.Pairing
	Media     *media.Server
	Channels  *channels.Store
	Online    *online.Store
	History   *history.Store
	TV        *tv.Manager // ce que ce PC passe sur une télé
	Sources   *sources.Store
	Home      *home.Sync
	Pack      *pack.Store // le pack soutien de chaque téléphone relié
	Profiles  *profiles.Store
	Watchlist *watchlist.Store // « À voir », une liste par profil
	Log       *slog.Logger
	VideoPort int
	// OnDevices est appelé quand un appareil se relie, se retire, se connecte ou se déconnecte.
	OnDevices func()
	// OnLook est appelé quand la personnalisation reprise d'un téléphone change celle du PC.
	OnLook func()
	// Forget retire un appareil et coupe tout ce qu'il a en cours.
	Forget func(id string) error

	mu       sync.Mutex
	conns    map[string]map[chan struct{}]struct{} // téléphones à l'écoute ; fermer le canal les congédie
	lastCast castReply                             // dernier état de la télé annoncé aux téléphones

	art   func(key string) string                                        // SetArt
	still func(ctx context.Context, key string) (file string, err error) // SetArt
}

// SetArt donne de quoi rendre aux téléphones l'image des cartes de « Reprendre » telle que la fenêtre la dessine : art,
// l'adresse de l'image d'une vidéo d'après sa clé (vide : celle de son relevé) ; still, l'image tirée d'un fichier de ce
// PC. Appelé une fois la fenêtre prête, l'API répondant peut-être déjà.
func (s *Server) SetArt(art func(key string) string, still func(ctx context.Context, key string) (string, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.art, s.still = art, still
}

func (s *Server) artFuncs() (func(string) string, func(context.Context, string) (string, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.art, s.still
}

// Route est une adresse de l'API.
type Route struct {
	Method, Path string
	open         bool // sans clé
	paused       bool // répond même en pause
	list         bool // reçoit une longue liste
	handle       func(*Server, http.ResponseWriter, *http.Request, config.Device) error
}

// Routes : toutes les adresses, comparées à openapi.yaml par un test.
var Routes = []Route{
	{Method: "GET", Path: "/v1/info", open: true, paused: true, handle: (*Server).info},
	{Method: "POST", Path: "/v1/pair", open: true, paused: true, handle: (*Server).pair},
	{Method: "DELETE", Path: "/v1/pair", paused: true, handle: (*Server).unpair},
	{Method: "GET", Path: "/v1/catalog", handle: (*Server).catalog},
	{Method: "POST", Path: "/v1/play", handle: (*Server).play},
	{Method: "GET", Path: "/v1/channels", handle: (*Server).channelsHash},
	{Method: "PUT", Path: "/v1/channels", list: true, handle: (*Server).putChannels},
	{Method: "GET", Path: "/v1/library", handle: (*Server).libraryHash},
	{Method: "PUT", Path: "/v1/library", list: true, handle: (*Server).putLibrary},
	{Method: "POST", Path: "/v1/history", list: true, handle: (*Server).history},
	{Method: "POST", Path: "/v1/poster", handle: (*Server).poster},
	{Method: "POST", Path: "/v1/profiles", handle: (*Server).profiles},
	{Method: "POST", Path: "/v1/look", handle: (*Server).look},
	{Method: "POST", Path: "/v1/watchlist", list: true, handle: (*Server).watchlist},
	{Method: "GET", Path: "/v1/cast", paused: true, handle: (*Server).cast}, // la pause coupe le partage, pas la télé du PC
	{Method: "PUT", Path: "/v1/cast", paused: true, handle: (*Server).castAnnounce},
	{Method: "POST", Path: "/v1/cast/{what}", paused: true, handle: (*Server).castOrder},
	{Method: "GET", Path: "/v1/sources", paused: true, handle: (*Server).sourceOrders},
	{Method: "GET", Path: "/v1/sources/{id}/file", paused: true, handle: (*Server).sourceFile},
	{Method: "GET", Path: "/v1/home", paused: true, handle: (*Server).homeOrders},
	{Method: "GET", Path: "/v1/events", paused: true, handle: (*Server).events},
}

// Handler assemble les adresses.
func (s *Server) Handler() http.Handler {
	s.conns = map[string]map[chan struct{}]struct{}{}
	mux := http.NewServeMux()
	for _, rt := range Routes {
		mux.HandleFunc(rt.Method+" "+rt.Path, func(w http.ResponseWriter, r *http.Request) {
			if err := s.serve(rt, w, r); err != nil {
				e := apierr.From(err)
				if e == apierr.Internal {
					s.Log.Error("demande en échec", "adresse", rt.Path, "err", err)
				} else {
					s.Log.Info("demande refusée", "adresse", rt.Path, "code", e.Code)
				}
				apierr.Write(w, e)
			}
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { apierr.Write(w, apierr.NotFound) })
	return mux
}

func (s *Server) serve(rt Route, w http.ResponseWriter, r *http.Request) error {
	if v := r.Header.Get("Tivicast-Api"); v != "" && rt.Path != "/v1/info" {
		if n, err := strconv.Atoi(v); err != nil || n < MinVersion {
			return apierr.VersionTooOld
		}
	}
	var d config.Device
	if !rt.open {
		var err error
		if d, err = s.Pairing.Check(r.Header.Get("Authorization")); err != nil {
			return err
		}
	}
	if !rt.paused && s.Config.Get().Paused {
		return apierr.Paused
	}
	rc := http.NewResponseController(w)
	limit, wait := int64(maxBody), answerTime
	if rt.list {
		limit, wait = maxList, listTime
	}
	_ = rc.SetReadDeadline(time.Now().Add(wait))
	_ = rc.SetWriteDeadline(time.Now().Add(wait))
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	return rt.handle(s, w, r, d)
}

func read(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return apierr.BadRequest
	}
	return nil
}

func reply(w http.ResponseWriter, r *http.Request, v any) error {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	var out io.Writer = w
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		defer z.Close()
		out = z
	}
	// Une erreur d'écriture veut dire que le téléphone est parti : rien à lui répondre.
	_ = json.NewEncoder(out).Encode(v)
	return nil
}

type infoReply struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	OS       string   `json:"os"`
	API      int      `json:"api"`
	MinAPI   int      `json:"minApi"`
	Pairing  bool     `json:"pairing"`
	Features []string `json:"features"`
}

func (s *Server) info(w http.ResponseWriter, r *http.Request, _ config.Device) error {
	c := s.Config.Get()
	_, pairing := s.Pairing.Current()
	return reply(w, r, infoReply{ID: c.PCID, Name: c.Name, OS: runtime.GOOS, API: Version, MinAPI: MinVersion, Pairing: pairing,
		Features: []string{"catalog", "play", "events", "channels", "library", "history", "cast", "cast_announce", "sources", "home", "profiles", "look", "open", "poster", "watchlist"}})
}

type pairReply struct {
	pairing.Result
	PC   string `json:"pc"`
	Name string `json:"name"`
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request, _ config.Device) error {
	var q pairing.Request
	if err := read(r, &q); err != nil {
		return err
	}
	res, err := s.Pairing.Pair(q)
	if err != nil {
		s.OnDevices()
		return err
	}
	s.Log.Info("appareil relié", "appareil", res.Device)
	c := s.Config.Get()
	// À partir du deuxième téléphone, la fenêtre propose de lui créer son profil.
	s.Profiles.Paired(res.Device, len(c.Devices)-1)
	s.OnDevices()
	return reply(w, r, pairReply{res, c.PCID, c.Name})
}

func (s *Server) unpair(w http.ResponseWriter, _ *http.Request, d config.Device) error {
	if err := s.Forget(d.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) catalog(w http.ResponseWriter, r *http.Request, _ config.Device) error {
	since := int64(0)
	if v := r.URL.Query().Get("since"); v != "" {
		var err error
		if since, err = strconv.ParseInt(v, 10, 64); err != nil {
			return apierr.BadRequest
		}
	}
	return reply(w, r, s.Catalog.Since(r.URL.Query().Get("epoch"), since))
}

type playSubtitle struct {
	URL  string `json:"url"`
	Mime string `json:"mime"`
	Lang string `json:"lang,omitempty"`
}

type playReply struct {
	URL       string         `json:"url"`
	Mime      string         `json:"mime"`
	Size      int64          `json:"size"`
	Expires   int64          `json:"expires"`
	Subtitles []playSubtitle `json:"subtitles"`
}

func (s *Server) play(w http.ResponseWriter, r *http.Request, d config.Device) error {
	var q struct {
		ID string `json:"id"`
	}
	if err := read(r, &q); err != nil {
		return err
	}
	it, root, err := s.Catalog.Find(q.ID)
	if err != nil {
		return err
	}
	// L'adresse par laquelle le téléphone a joint le PC : la télé, sur le même réseau, la joindra aussi.
	host := "127.0.0.1"
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
		host = a.IP.String()
	}
	base := "http://" + net.JoinHostPort(host, strconv.Itoa(s.VideoPort))
	out := playReply{Mime: it.Mime, Size: it.Size, Subtitles: []playSubtitle{}}
	first := ""
	for _, sub := range it.Subtitles {
		m := catalog.SubtitleMime(sub.Path)
		g := s.Media.Grant(&media.Grant{Root: root, Path: sub.Path, Mime: m, Device: d.ID})
		u := base + g.URLPath()
		out.Subtitles = append(out.Subtitles, playSubtitle{URL: u, Mime: m, Lang: sub.Lang})
		if first == "" && strings.HasPrefix(m, "text/srt") {
			first = u
		}
	}
	g := s.Media.Grant(&media.Grant{Root: root, Path: it.Path, Mime: it.Mime, Device: d.ID, Video: true, Subtitle: first})
	out.URL, out.Expires = base+g.URLPath(), g.Expires.UnixMilli()
	// Pause ou retrait arrivés pendant qu'on créait le lien : il ne doit pas leur survivre.
	if _, err := s.Pairing.Check(r.Header.Get("Authorization")); err != nil || s.Config.Get().Paused {
		s.Media.Revoke(func(o *media.Grant) bool { return o.Device == d.ID })
		if err == nil {
			err = apierr.Paused
		}
		return err
	}
	return reply(w, r, out)
}

type channelsReply struct {
	Hash string `json:"hash"`
}

// channelsHash dit au téléphone quelle liste de lui est déjà là, pour qu'il ne la renvoie pas pour rien.
func (s *Server) channelsHash(w http.ResponseWriter, r *http.Request, d config.Device) error {
	return reply(w, r, channelsReply{s.Channels.Hash(d.ID)})
}

func (s *Server) putChannels(w http.ResponseWriter, r *http.Request, d config.Device) error {
	var l channels.List
	if err := read(r, &l); err != nil {
		return err
	}
	if err := s.Channels.Put(d.ID, l, s.Config.Get().Devices); err != nil {
		return err
	}
	s.Log.Info("chaînes reçues", "appareil", d.ID, "nombre", len(l.Channels))
	s.OnDevices()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// libraryHash et putLibrary : les abonnements et les disques réseau du téléphone.
func (s *Server) libraryHash(w http.ResponseWriter, r *http.Request, d config.Device) error {
	return reply(w, r, channelsReply{s.Online.Hash(d.ID)})
}

func (s *Server) putLibrary(w http.ResponseWriter, r *http.Request, d config.Device) error {
	var l libraryPut
	if err := read(r, &l); err != nil {
		return err
	}
	if err := s.Online.Put(d.ID, l.List, s.Config.Get().Devices); err != nil {
		return apierr.BadRequest
	}
	s.openFromPhone(d, l)
	s.fromPhone(d, l)
	s.homeFromPhone(d, l.Home)
	if l.Pack != nil {
		s.Pack.FromPhone(d.ID, *l.Pack)
	}
	s.Log.Info("sources reçues", "appareil", d.ID, "abonnements", len(l.Accounts), "vidéos", len(l.Files))
	s.OnDevices()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type historyList struct {
	Entries []history.Entry `json:"entries"`
	// Profile : le profil choisi sur le téléphone (vide, ou téléphone d'avant les profils : celui de départ).
	Profile string `json:"profile,omitempty"`
	// Posters (réponse) : l'image connue ici de chaque vidéo envoyée sans image, par clé, même quand son relevé n'est
	// pas rendu (lue en dernier sur le téléphone). Un téléphone d'avant ce champ l'ignore.
	Posters map[string]string `json:"posters,omitempty"`
	// Art (réponse) : par clé, l'image de la carte « Reprendre » de ce PC (image de fond TMDB du titre reconnu, affiche
	// de l'abonnement…) quand ce n'est pas celle que le téléphone a envoyée : le téléphone montre la même. Pour chaque
	// vidéo envoyée ou rendue. Un téléphone d'avant ce champ l'ignore.
	Art map[string]string `json:"art,omitempty"`
}

// history échange les relevés : le téléphone envoie les siens et reçoit ceux qui sont plus récents ici. Ceux du profil qui
// lui correspond (internal/profiles) ; rien pour un profil supprimé.
func (s *Server) history(w http.ResponseWriter, r *http.Request, d config.Device) error {
	var q historyList
	if err := read(r, &q); err != nil {
		return err
	}
	profile, ok := s.Profiles.ForPhone(d.ID, q.Profile)
	if !ok {
		return reply(w, r, historyList{Entries: []history.Entry{}})
	}
	newer, posters, changed := s.History.Exchange(profile, q.Entries)
	if changed {
		s.Catalog.Hub.Publish(events.Event{Type: events.HistoryChanged})
		s.OnDevices()
	}
	return reply(w, r, historyList{Entries: newer, Posters: posters, Art: s.arts(q.Entries, newer)})
}

// arts : l'image de la carte de ce PC de chaque vidéo envoyée ou rendue, quand ce n'est pas celle que le téléphone a.
func (s *Server) arts(sent, newer []history.Entry) map[string]string {
	art, _ := s.artFuncs()
	if art == nil {
		return nil
	}
	theirs := map[string]string{}
	for _, e := range sent {
		theirs[e.Key] = e.Poster
	}
	out := map[string]string{}
	add := func(key string) {
		if _, done := out[key]; done || key == "" {
			return
		}
		if a := art(key); history.GoodPoster(a) && a != theirs[key] {
			out[key] = a
		}
	}
	for _, e := range newer {
		add(e.Key)
	}
	for k := range theirs {
		add(k)
	}
	return out
}

// poster rend l'image d'une vidéo de l'historique telle que ce PC l'a chargée (JPEG réduit) : un téléphone qui n'arrive
// pas à la charger lui-même (site qui refuse son navigateur) montre la même que le PC. Seulement une image que
// l'historique du profil de ce téléphone connaît : le PC ne charge pas n'importe quelle adresse pour un téléphone.
func (s *Server) poster(w http.ResponseWriter, r *http.Request, d config.Device) error {
	var q struct {
		URL     string `json:"url"`
		Key     string `json:"key,omitempty"` // « pc:<identifiant> » : l'image tirée de ce fichier, celle de sa carte
		Profile string `json:"profile,omitempty"`
	}
	if err := read(r, &q); err != nil {
		return err
	}
	if q.Key != "" {
		_, still := s.artFuncs()
		if still == nil || !strings.HasPrefix(q.Key, "pc:") {
			return apierr.NotFound
		}
		file, err := still(r.Context(), q.Key)
		if err != nil {
			return apierr.NotFound
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return apierr.NotFound
		}
		return reply(w, r, struct {
			Image string `json:"image"`
		}{base64.StdEncoding.EncodeToString(b)})
	}
	profile, ok := s.Profiles.ForPhone(d.ID, q.Profile)
	if !ok || s.Online == nil || !s.History.HasPoster(profile, q.URL) {
		return apierr.NotFound
	}
	file, err := s.Online.Cover(r.Context(), q.URL)
	if err != nil {
		return apierr.NotFound
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return apierr.NotFound
	}
	return reply(w, r, struct {
		Image string `json:"image"`
	}{base64.StdEncoding.EncodeToString(b)})
}

// Connected dit si un appareil est à l'écoute (appli à l'écran).
func (s *Server) Connected(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns[id]) > 0
}

// Dismiss prévient un appareil qu'il est retiré, et coupe ses événements.
func (s *Server) Dismiss(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for kick := range s.conns[id] {
		close(kick)
	}
	delete(s.conns, id)
}

func (s *Server) events(w http.ResponseWriter, r *http.Request, d config.Device) error {
	since := int64(-1)
	if v := r.URL.Query().Get("since"); v != "" {
		var err error
		if since, err = strconv.ParseInt(v, 10, 64); err != nil {
			return apierr.BadRequest
		}
	}
	// Le délai de 15 s ne vaut pas pour une connexion faite pour durer.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil // Accept a déjà répondu
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(c.CloseRead(context.Background()))
	defer cancel()
	s.mu.Lock()
	kick := make(chan struct{})
	if s.conns[d.ID] == nil {
		s.conns[d.ID] = map[chan struct{}]struct{}{}
	}
	s.conns[d.ID][kick] = struct{}{}
	s.mu.Unlock()
	if _, err := s.Pairing.Check(r.Header.Get("Authorization")); err != nil {
		s.Dismiss(d.ID) // retiré à l'instant même où il se connectait
	}
	s.OnDevices()
	defer func() {
		s.mu.Lock()
		delete(s.conns[d.ID], kick)
		s.mu.Unlock()
		s.OnDevices()
	}()

	sub, seq, missed, ok := s.Catalog.Hub.Subscribe(since)
	defer s.Catalog.Hub.Unsubscribe(sub)
	// L'appli vient de s'ouvrir : c'est le moment de vérifier les dossiers.
	s.Catalog.Verify(verifyAge)

	send := func(e events.Event) bool {
		b, _ := json.Marshal(e)
		wctx, done := context.WithTimeout(ctx, 10*time.Second)
		defer done()
		return c.Write(wctx, websocket.MessageText, b) == nil
	}
	paused := s.Config.Get().Paused
	if !send(events.Event{Seq: seq, Type: events.Hello, Time: time.Now().UnixMilli(), Epoch: s.Catalog.Epoch(), Paused: &paused}) {
		return nil
	}
	if !ok {
		missed = []events.Event{{Seq: seq, Type: events.Resync, Time: time.Now().UnixMilli()}}
	}
	for _, e := range missed {
		if !send(e) {
			return nil
		}
	}
	ping := time.NewTicker(pingEvery) // seulement tant qu'une appli est à l'écran
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-sub.C:
			if !ok {
				c.Close(websocket.StatusTryAgainLater, "trop lent, à reconnecter")
				return nil
			}
			if !send(e) {
				return nil
			}
			if e.Type == events.PCStopping {
				c.Close(websocket.StatusGoingAway, "pc_stopping")
				return nil
			}
		case <-kick:
			send(events.Event{Seq: s.Catalog.Hub.Seq(), Type: events.DeviceRemoved, Time: time.Now().UnixMilli()})
			c.Close(4001, "appareil_retire")
			return nil
		case <-ping.C:
			pctx, done := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(pctx)
			done()
			if err != nil {
				return nil
			}
			s.Catalog.Verify(5 * time.Minute)
		}
	}
}
