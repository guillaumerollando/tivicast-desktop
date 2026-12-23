package control

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/lang"
	"github.com/rollandostudio/tivicast-desktop/internal/open"
	"github.com/rollandostudio/tivicast-desktop/internal/photos"
	"github.com/rollandostudio/tivicast-desktop/internal/profiles"
	"github.com/rollandostudio/tivicast-desktop/internal/relay"
	"github.com/rollandostudio/tivicast-desktop/internal/rules"
	"github.com/rollandostudio/tivicast-desktop/internal/safefs"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/thumbs"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
	"github.com/rollandostudio/tivicast-desktop/internal/update"
)

const site = "https://rollandostudio.com"

// noPlayer et choosePlayer n'existent que pour la fenêtre : le téléphone ne lit rien sur ce PC.
var noPlayer = &apierr.Error{Status: http.StatusNotFound, Code: "lecteur_absent", Message: "Aucun lecteur vidéo sur ce PC."}

// choosePlayer : la fenêtre demande avec quoi ouvrir.
var choosePlayer = &apierr.Error{Status: http.StatusConflict, Code: "lecteur_a_choisir", Message: "Le programme par défaut n'est pas un lecteur reconnu."}

// Server répond à la fenêtre et aux autres lancements du programme.
type Server struct {
	Engine *engine.Engine
	// Show ouvre la fenêtre, Quit arrête le programme, Tray dit si l'icône est visible.
	Show func()
	Quit func()
	Tray func() bool
	// Open ouvre une vidéo dans un lecteur et rend son nom ; system.PlayVideo si rien n'est donné.
	Open func(player, file, mime string, p system.Play) (string, error)
	// Stream ouvre une chaîne dans un lecteur, Browse une page dans le navigateur ; ceux de system si rien n'est donné.
	Stream func(player, address string, headers map[string]string, relay system.Relay, p system.Play) (string, error)
	Browse func(address string) error
	// Reveal montre un fichier ou un dossier ; system.Reveal si rien n'est donné.
	Reveal func(path string, dir bool) error

	qr       qrCache
	settings atomic.Bool // demande d'ouvrir les réglages, à effacer par la fenêtre
	srv      *http.Server
	thumbs   *thumbs.Store
	photos   *photos.Store
	titles   *titles.Store
	services *open.Store // sources ouvertes : Arte, Plex, ARD, ZDF, PeerTube, Internet Archive (services.go)
	relay    relay.Relay
	inline   inlineStore // listes HLS fabriquées dans une page (inline.go)
	tv       *tv.Manager
	ageBook  *profiles.AgeBook // âge conseillé des titres, pour les profils enfants
	rules    *rules.Service
	mu       sync.Mutex
	names    map[string][2]string // titre et affiche des vidéos lancées
	casting  castState            // ce que l'écran « En cours » propose pour la vidéo envoyée à la télé
	update   *update.Checker      // nouvelle version publiée (update.go)
}

// socket : le dossier de session s'il existe (Linux), sinon le dossier de données. Les deux sont réservés à l'utilisateur.
func socket(dir string) string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); runtime.GOOS == "linux" && d != "" {
		if def, err := config.DefaultDir(); err == nil && def == dir {
			return filepath.Join(d, "tivicast-desktop.sock")
		}
	}
	return filepath.Join(dir, "programme.sock")
}

// Client rend un client HTTP relié au programme qui partage.
func Client(dir string) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socket(dir))
	}}}
}

// Call envoie un ordre au programme déjà lancé.
func Call(dir, path string) error {
	c := Client(dir)
	c.Timeout = 5 * time.Second
	res, err := c.Post("http://tivicast"+path, "application/json", nil)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return errors.New(res.Status)
	}
	return nil
}

// Serve commence à répondre. À n'appeler qu'après avoir vérifié qu'aucun autre programme ne répond déjà.
func (s *Server) Serve(dir string) error {
	p := socket(dir)
	_ = os.Remove(p) // reste d'un arrêt brutal
	l, err := net.Listen("unix", p)
	if err != nil {
		return err
	}
	if err := os.Chmod(p, 0o600); err != nil && runtime.GOOS != "windows" {
		l.Close()
		return err
	}
	s.thumbs = thumbs.New(s.Engine.Catalog, filepath.Join(dir, "miniatures"))
	s.photos = photos.New(filepath.Join(dir, "photos"), filepath.Join(dir, "photos-choisies.json"))
	s.titles = titles.New(filepath.Join(dir, "affiches"), s.Engine.Log)
	s.titles.Enabled = func() bool { return !s.Engine.Config.Get().NoTitles }
	s.titles.OnChange = s.Engine.Touch
	go s.titles.Prune()
	s.startServices(dir)
	s.Engine.API.SetArt(s.cardArt, s.cardStill) // les cartes de « Reprendre » des téléphones prennent les images de la fenêtre
	go s.Engine.Online.Prune()
	s.names = map[string][2]string{}
	s.tv = s.Engine.TV
	s.tv.OnProgress = s.progress
	if t := s.Engine.Config.Get().TV; t.ID != "" {
		s.tv.Known(tv.Device{ID: t.ID, Name: t.Name, Location: t.Location, Cast: t.Cast})
	}
	s.startRules(dir)
	s.update = update.New(dir, engine.Version)
	s.update.Log, s.update.OnChange = s.Engine.Log, s.Engine.Touch
	s.update.Start()
	s.srv = &http.Server{Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = s.srv.Serve(l) }()
	return nil
}

// AskSettings demande à la fenêtre de montrer les réglages.
func (s *Server) AskSettings() {
	s.settings.Store(true)
	s.Engine.Touch()
}

// Close arrête de répondre.
func (s *Server) Close() {
	if s.srv != nil {
		_ = s.srv.Close()
		s.rules.Close()
		s.titles.Close()
		s.services.Close()
		s.update.Close()
	}
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	e := s.Engine
	do := func(pattern string, fn func(r *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			if err := fn(r); err != nil {
				if apierr.From(err) == apierr.Internal {
					e.Log.Error("ordre en échec", "ordre", pattern, "err", err)
				}
				apierr.Write(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
	mux.HandleFunc("GET /api/state", s.serveState)
	do("POST /api/folders", func(r *http.Request) error {
		var q struct{ Path string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		if err := e.AddFolder(q.Path); err != nil {
			return err
		}
		return s.firstAutostart()
	})
	do("DELETE /api/folders/{id}", func(r *http.Request) error { return e.RemoveFolder(r.PathValue("id")) })
	do("DELETE /api/devices/{id}", func(r *http.Request) error { return e.RemoveDevice(r.PathValue("id")) })
	do("POST /api/pairing", func(*http.Request) error { return e.StartPairing() })
	do("DELETE /api/pairing", func(*http.Request) error { e.Pairing.Stop(); e.Touch(); return nil })
	do("POST /api/pause", func(*http.Request) error { return e.SetPaused(true) })
	do("POST /api/resume", func(*http.Request) error { return e.SetPaused(false) })
	do("POST /api/verify", func(*http.Request) error { e.Catalog.Verify(30 * time.Second); return nil })
	do("POST /api/settings", func(r *http.Request) error {
		var q struct {
			Name      *string
			Lang      *string
			Autostart *bool
			Posters   *bool
			Free      *bool
			Embed     *bool
			Smooth    *bool // diaporama fluide de l'album
			Player    *string
			Accent    *string
			Oled      *bool
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		if q.Name != nil {
			if err := e.SetName(*q.Name); err != nil {
				return err
			}
		}
		if q.Lang != nil {
			if *q.Lang != "" && lang.Raw(*q.Lang) == nil { // vide : celle du système
				return apierr.BadRequest
			}
			if err := e.Config.Update(func(c *config.Data) error { c.Lang = *q.Lang; return nil }); err != nil {
				return err
			}
		}
		if q.Posters != nil {
			if err := e.Config.Update(func(c *config.Data) error { c.NoTitles = !*q.Posters; return nil }); err != nil {
				return err
			}
		}
		if q.Accent != nil || q.Oled != nil {
			if !e.Pack.Unlocked() { // comme le téléphone : réservé au pack soutien
				return apierr.PackLocked
			}
			if q.Accent != nil && !slices.Contains(config.Accents, *q.Accent) {
				return apierr.BadRequest
			}
			if err := e.Config.SetLook(q.Accent, q.Oled); err != nil {
				return err
			}
			e.API.LookChanged() // les téléphones reliés la reprennent (POST /v1/look)
		}
		if q.Smooth != nil {
			if err := e.Config.Update(func(c *config.Data) error { c.SmoothSlides = *q.Smooth; return nil }); err != nil {
				return err
			}
		}
		if q.Embed != nil {
			if err := e.Config.Update(func(c *config.Data) error { c.NoEmbedSubs = !*q.Embed; return nil }); err != nil {
				return err
			}
		}
		if q.Free != nil {
			if err := s.setOpen(open.Free, *q.Free); err != nil { // le téléphone le reprend (ordre « open » de /v1/sources)
				return err
			}
		}
		if q.Player != nil {
			known := *q.Player == ""
			for _, p := range system.Players() {
				known = known || p.ID == *q.Player
			}
			if !known { // la fenêtre ne peut pas faire lancer n'importe quel programme
				return apierr.BadRequest
			}
			if err := e.Config.Update(func(c *config.Data) error { c.Player = *q.Player; return nil }); err != nil {
				return err
			}
		}
		if q.Autostart != nil {
			if err := system.SetAutostart(*q.Autostart); err != nil {
				return err
			}
		}
		e.Touch()
		return nil
	})
	// Seulement des destinations connues : la fenêtre ne peut pas faire ouvrir n'importe quoi.
	do("POST /api/open/{what}", func(r *http.Request) error {
		switch r.PathValue("what") {
		case "site":
			return system.OpenURL(site)
		case "tmdb":
			return system.OpenURL("https://www.themoviedb.org")
		case "vlc":
			return system.OpenURL("https://www.videolan.org/vlc/")
		case "bug":
			return system.OpenURL(s.bugMail())
		case "update":
			return system.OpenURL(update.Page)
		case "journal":
			return system.OpenURL((&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(e.Config.Dir()), "/")}).String())
		}
		return apierr.NotFound
	})
	mux.HandleFunc("GET /api/catalog", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		p := e.Catalog.Since(r.URL.Query().Get("epoch"), since)
		out := struct {
			catalog.Page
			Guesses map[string]titles.Guess `json:"guesses"` // ce que dit le nom de chaque fichier
		}{p, map[string]titles.Guess{}}
		list := make([]titles.Guess, 0, len(p.Items))
		for _, it := range p.Items {
			g := titles.Parse(it.Path)
			out.Guesses[it.ID] = g
			list = append(list, g)
		}
		s.titles.Want(s.lang(), list)
		s.keep()
		answer(w, out)
	})
	mux.HandleFunc("GET /api/thumbs/{id}", func(w http.ResponseWriter, r *http.Request) {
		file, err := s.thumbs.File(r.Context(), r.PathValue("id"))
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, file)
	})
	s.titleRoutes(mux, do)
	s.channelRoutes(mux, do)
	s.watchRoutes(mux, do)
	s.servicesRoutes(mux, do)
	s.castRoutes(do)
	s.browserRoutes(mux, do)
	s.inlineRoutes(mux)
	s.webReportRoutes(do)
	s.websiteRoutes(mux, do)
	s.photoRoutes(mux, do)
	s.homeRoutes(mux, do)
	s.watchlistRoutes(mux, do)
	s.sourceRoutes(mux, do)
	s.ambianceRoutes(mux, do)
	s.profileRoutes(mux, do)
	s.ruleRoutes(mux, do)
	mux.HandleFunc("GET /api/lang/{code}", func(w http.ResponseWriter, r *http.Request) {
		b := lang.Raw(r.PathValue("code"))
		if b == nil {
			apierr.Write(w, apierr.NotFound)
			return
		}
		b = profiles.WithTexts(r.PathValue("code"), b)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	})
	mux.HandleFunc("GET /api/players", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, struct {
			Current string          `json:"current"`
			Players []system.Player `json:"players"`
		}{e.Config.Get().Player, system.Players()})
	})
	// Montrer une vidéo ou un dossier dans le gestionnaire de fichiers. Tivicast lui-même ne touche jamais aux fichiers.
	do("POST /api/reveal", func(r *http.Request) error {
		var q struct{ ID, Folder, Dir string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		reveal := s.Reveal
		if reveal == nil {
			reveal = system.Reveal
		}
		if q.ID != "" {
			it, root, err := e.Catalog.Find(q.ID)
			if err != nil {
				return err
			}
			f, _, err := safefs.Open(root, it.Path)
			if err != nil {
				return err
			}
			f.Close()
			return reveal(filepath.Join(root, filepath.FromSlash(it.Path)), false)
		}
		for _, f := range e.Config.Get().Folders {
			if f.ID == q.Folder {
				p, err := safefs.Dir(f.Path, q.Dir)
				if err != nil {
					return err
				}
				return reveal(p, true)
			}
		}
		return apierr.FolderNotFound
	})
	do("DELETE /api/view", func(*http.Request) error { s.settings.Store(false); return nil })
	// Message de nouvelle version fermé : il ne revient qu'à la version suivante.
	do("POST /api/update/dismiss", func(r *http.Request) error {
		var q struct{ Version string }
		if json.NewDecoder(r.Body).Decode(&q) != nil || s.update == nil {
			return apierr.BadRequest
		}
		return s.update.Dismiss(q.Version)
	})
	do("POST /api/show", func(*http.Request) error { s.Show(); return nil })
	do("POST /api/quit", func(*http.Request) error { go s.Quit(); return nil })
	return mux
}

// serveState rend l'état ; avec ?after=N, il attend qu'il change (la fenêtre n'interroge jamais en boucle).
func (s *Server) serveState(w http.ResponseWriter, r *http.Request) {
	after, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if v, ch := s.Engine.Changed(); err == nil && v == after {
		select {
		case <-ch:
			time.Sleep(50 * time.Millisecond) // plusieurs changements arrivent souvent ensemble
		case <-time.After(50 * time.Second):
		case <-r.Context().Done():
			return
		}
	}
	answer(w, s.state())
}

// firstAutostart règle le lancement avec la session au premier dossier partagé. Ensuite, c'est l'utilisateur qui décide.
// Un programme d'essai (--data ailleurs que le vrai dossier) n'y touche pas : il remplacerait le vrai.
func (s *Server) firstAutostart() error {
	if s.Engine.Config.Get().AutostartSet {
		return nil
	}
	if def, err := config.DefaultDir(); err != nil || def != s.Engine.Config.Dir() {
		return nil
	}
	if err := system.SetAutostart(true); err != nil {
		s.Engine.Log.Warn("lancement avec la session non réglé", "err", err)
		return nil // le partage, lui, marche
	}
	defer s.Engine.Touch()
	return s.Engine.Config.Update(func(c *config.Data) error { c.AutostartSet = true; return nil })
}

// keep garde les fiches et les images de toute la collection pour qu'elle marche sans Internet, et efface celles des
// vidéos parties. Un disque débranché ne compte pas : ses vidéos restent dans le catalogue.
func (s *Server) keep() {
	p := s.Engine.Catalog.Since("", 0)
	for _, f := range p.Folders {
		if f.Scanning { // liste incomplète : la fenêtre relira le catalogue à la fin
			return
		}
	}
	all := make([]titles.Guess, 0, len(p.Items))
	for _, it := range p.Items {
		all = append(all, titles.Parse(it.Path))
	}
	s.titles.Sync(s.lang(), all)
	go s.thumbs.Prune()
}

func (s *Server) lang() string { return Lang(s.Engine.Config.Get().Lang) }

// bugMail prépare le mail « Signaler un problème ». L'utilisateur voit tout ce qui part, et décide de joindre le journal.
func (s *Server) bugMail() string {
	st := s.state()
	items, missing := 0, []string{}
	for _, f := range st.Folders {
		items += f.Items
		if !f.Available {
			missing = append(missing, f.Code)
		}
	}
	body := lang.Text(st.Lang, "bugIntro") + "\r\n\r\n\r\n\r\n" + strings.Repeat("-", 20) + "\r\n" + strings.Join([]string{
		"Tivicast PC " + st.App,
		"OS: " + st.OS + "/" + runtime.GOARCH,
		"Lang: " + st.Lang,
		"Status: " + st.Status + ", firewall: " + st.Firewall,
		"Folders: " + strconv.Itoa(len(st.Folders)) + ", videos: " + strconv.Itoa(items) + ", errors: " + strings.Join(missing, " "),
		"Phones: " + strconv.Itoa(len(st.Devices)),
	}, "\r\n") + "\r\n" + lang.Text(st.Lang, "bugLog") + "\r\n" + filepath.Join(s.Engine.Config.Dir(), "journal.txt")
	q := url.Values{"subject": {"[Bug] Tivicast pour PC " + st.App}, "body": {body}}
	return "mailto:support@rollandostudio.com?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}
