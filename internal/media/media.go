// Package media sert les vidéos à la télé, en HTTP simple (beaucoup de télés refuseraient le certificat du PC), par des
// liens temporaires : un jeton long et aléatoire, valable pour un seul fichier.
package media

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/mkv"
	"github.com/rollandostudio/tivicast-desktop/internal/safefs"
)

const (
	// Lifetime est la durée de vie d'un lien.
	Lifetime = 12 * time.Hour
	// Une télé en pause garde sa connexion ouverte sans rien lire : au bout de ce temps, ce n'est plus une lecture, et le
	// PC a de nouveau le droit de se mettre en veille.
	idleAfter   = 10 * time.Minute
	idleCheck   = time.Minute
	shownFor    = 2 * time.Minute // « En lecture » n'est plus montré après ce temps sans rien lire
	maxPerPhone = 100
)

// sidecar : les noms de sous-titres que les télés cherchent à côté d'une vidéo.
var sidecar = map[string]bool{".srt": true, ".smi": true, ".sami": true, ".ass": true, ".ssa": true, ".sub": true, ".vtt": true, ".txt": true}

// Grant est un lien vers un fichier.
type Grant struct {
	Token    string
	Root     string
	Path     string
	Mime     string
	Device   string
	Video    bool
	TV       bool   // demandé pour une télé : ce qu'elle refuse est caché au passage
	Subtitle string // lien des sous-titres, annoncé aux télés Samsung
	Expires  time.Time

	last    atomic.Int64           // dernier octet envoyé (ms), 0 si jamais lu
	shown   atomic.Pointer[string] // type annoncé à la télé, s'il diffère de Mime (voir Retype)
	caption atomic.Pointer[string] // sous-titres annoncés à la télé, choisis pendant la lecture (voir Caption)
}

// Caption annonce les sous-titres choisis pour cette vidéo (adresse complète, vide : aucun), en en-tête CaptionInfo.sec.
func (g *Grant) Caption(url string) { g.caption.Store(&url) }

// Retype annonce le fichier sous un autre nom du même format, celui que la télé déclare lire (une Philips attend
// « video/x-mkv », pas « video/x-matroska ») : la télé compare l'en-tête du fichier à ce qu'on lui a dit.
func (g *Grant) Retype(mime string) { g.shown.Store(&mime) }

func (g *Grant) served() string {
	if m := g.shown.Load(); m != nil {
		return *m
	}
	return g.Mime
}

// Title est le nom du fichier.
func (g *Grant) Title() string { return path.Base(g.Path) }

// URLPath est l'adresse du lien, sans l'hôte. Le nom est là pour les télés qui regardent l'extension.
func (g *Grant) URLPath() string {
	if g.TV { // comme le relais du téléphone : un nom court, sans accents ni espaces, que tous les lecteurs des télés lisent
		return "/m/" + g.Token + "/media" + strings.ToLower(path.Ext(g.Path))
	}
	return "/m/" + g.Token + "/" + url.PathEscape(g.Title())
}

type stream struct {
	g      *Grant
	cancel func()
}

// Server garde les liens et sert les fichiers.
type Server struct {
	log *slog.Logger
	now func() time.Time
	// OnPlaying est appelé quand la liste des lectures change ; faux : il n'y en a plus, la veille peut être rendue.
	OnPlaying func(bool)
	// OnMissing est appelé si un fichier ne s'ouvre plus : le catalogue est à vérifier.
	OnMissing func()
	// Text rend les sous-titres de la vidéo envoyée à la télé (nil : aucun). Beaucoup de télés cherchent un fichier du même
	// nom à côté de la vidéo (media.srt) : comme le relais du téléphone, on le leur sert.
	Text func(vtt bool) []byte

	mu      sync.Mutex
	grants  map[string]*Grant
	order   []*Grant
	streams map[*stream]struct{}
	playing bool
	shown   int
	timer   *time.Timer
}

// New prépare le serveur de vidéos.
func New(log *slog.Logger) *Server {
	return &Server{log: log, now: time.Now, OnPlaying: func(bool) {}, OnMissing: func() {},
		grants: map[string]*Grant{}, streams: map[*stream]struct{}{}}
}

// Grant crée un lien.
func (s *Server) Grant(g *Grant) *Grant {
	n := &Grant{Token: config.RandomID(32), Root: g.Root, Path: g.Path, Mime: g.Mime, Device: g.Device, Video: g.Video, TV: g.TV,
		Subtitle: g.Subtitle, Expires: s.now().Add(Lifetime)}
	s.mu.Lock()
	defer s.mu.Unlock()
	mine := 0
	for _, o := range s.order {
		if o.Device == n.Device {
			mine++
		}
	}
	// Ménage fait ici, sans tâche régulière : liens expirés, et les plus anciens si un téléphone en a trop.
	s.drop(func(o *Grant) bool {
		if !s.now().Before(o.Expires) {
			return true
		}
		if o.Device == n.Device && mine >= maxPerPhone {
			mine--
			return true
		}
		return false
	})
	s.grants[n.Token] = n
	s.order = append(s.order, n)
	return n
}

// Revoke retire les liens choisis et coupe tout de suite les lectures en cours.
func (s *Server) Revoke(match func(*Grant) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop(match)
}

func (s *Server) drop(match func(*Grant) bool) {
	kept := s.order[:0:0]
	for _, g := range s.order {
		if !match(g) {
			kept = append(kept, g)
			continue
		}
		delete(s.grants, g.Token)
		for st := range s.streams {
			if st.g == g {
				st.cancel()
			}
		}
	}
	s.order = kept
}

// Playing rend les vidéos en cours de lecture.
func (s *Server) Playing() []*Grant {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active(shownFor)
}

func (s *Server) active(within time.Duration) []*Grant {
	var out []*Grant
	limit := s.now().Add(-within).UnixMilli()
	for _, g := range s.order {
		if g.Video && g.last.Load() > limit {
			out = append(out, g)
		}
	}
	return out
}

// started note le début d'une lecture ; un minuteur ne tourne que tant qu'il y en a une.
func (s *Server) started() {
	s.mu.Lock()
	first := !s.playing
	s.playing = true
	if s.timer == nil {
		s.timer = time.AfterFunc(idleCheck, s.checkIdle)
	}
	s.mu.Unlock()
	if first {
		s.OnPlaying(true)
	}
}

func (s *Server) checkIdle() {
	s.mu.Lock()
	still := len(s.active(idleAfter)) > 0
	if still {
		s.timer = time.AfterFunc(idleCheck, s.checkIdle)
	} else {
		s.timer, s.playing = nil, false
	}
	shown := len(s.active(shownFor))
	changed := shown != s.shown
	s.shown = shown
	s.mu.Unlock()
	if !still || changed {
		s.OnPlaying(still)
	}
}

// ServeHTTP répond à GET /m/{jeton}/{nom}.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	// Le lecteur Google Cast est une page web : il exige ces en-têtes. Sans danger, le lien suffit déjà à lire le fichier.
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "*")
	h.Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges, Content-Type")
	token, _, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/m/"), "/")
	if !ok || !strings.HasPrefix(r.URL.Path, "/m/") {
		http.Error(w, "introuvable", http.StatusNotFound)
		return
	}
	s.mu.Lock()
	g := s.grants[token]
	s.mu.Unlock()
	if g == nil || !s.now().Before(g.Expires) {
		http.Error(w, "lien expiré", http.StatusNotFound)
		return
	}
	if ext := strings.ToLower(path.Ext(r.URL.Path)); g.TV && g.Video && s.Text != nil && sidecar[ext] && r.Method != http.MethodOptions {
		b := s.Text(ext == ".vtt")
		s.log.Info("la télé cherche des sous-titres", "nom", path.Base(r.URL.Path), "servis", b != nil)
		if b == nil {
			http.Error(w, "introuvable", http.StatusNotFound)
			return
		}
		h.Set("Content-Type", "text/srt; charset=utf-8")
		if ext == ".vtt" {
			h.Set("Content-Type", "text/vtt; charset=utf-8")
		}
		h.Set("Content-Length", fmt.Sprint(len(b)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(b)
		}
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
	case http.MethodOptions:
		h.Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		h.Set("Allow", "GET, HEAD, OPTIONS")
		http.Error(w, "méthode refusée", http.StatusMethodNotAllowed)
		return
	}
	if g.TV {
		s.log.Info("la télé vient chercher la vidéo", "méthode", r.Method, "morceau", r.Header.Get("Range"), "lecteur", r.UserAgent())
	}
	f, info, err := safefs.Open(g.Root, g.Path)
	if err != nil {
		s.log.Warn("vidéo illisible", "err", err)
		s.OnMissing()
		http.Error(w, "fichier introuvable", http.StatusNotFound)
		return
	}
	defer f.Close()

	h.Set("Content-Type", g.served())
	h.Set("Server", "Tivicast UPnP/1.0 DLNADOC/1.50")
	modified := info.ModTime()
	if g.TV {
		// Réponse simple, comme le relais du téléphone que les télés lisent : une liaison par demande, sans
		// validation de cache.
		h.Set("Connection", "close")
		modified = time.Time{}
	} else {
		h.Set("ETag", fmt.Sprintf(`"%x-%x"`, info.Size(), info.ModTime().UnixNano()))
	}
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	// Mêmes en-têtes que le relais du téléphone : avance rapide possible, lecture en continu. Écrits tels quels, car
	// certaines télés tiennent aux minuscules.
	h["transferMode.dlna.org"] = []string{"Streaming"}
	h["contentFeatures.dlna.org"] = []string{"DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000"}
	if c := g.caption.Load(); c != nil {
		if *c != "" {
			h["CaptionInfo.sec"] = []string{*c}
		}
	} else if g.Subtitle != "" {
		h["CaptionInfo.sec"] = []string{g.Subtitle}
	}
	if r.Method == http.MethodHead {
		http.ServeContent(w, r, "", modified, f)
		return
	}
	rc := http.NewResponseController(w)
	st := &stream{g: g, cancel: func() { _ = rc.SetWriteDeadline(time.Unix(1, 0)) }}
	s.mu.Lock()
	if s.grants[token] != g { // retiré entre-temps
		s.mu.Unlock()
		http.Error(w, "lien expiré", http.StatusNotFound)
		return
	}
	s.streams[st] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.streams, st)
		s.mu.Unlock()
	}()
	g.last.Store(s.now().UnixMilli())
	if g.Video {
		s.started()
	}
	body := io.ReadSeeker(&counted{f, g, s.now})
	if g.TV && g.Mime == "video/x-matroska" {
		if body, err = mkv.For(body); err != nil {
			http.Error(w, "vidéo illisible", http.StatusInternalServerError)
			return
		}
	}
	http.ServeContent(w, r, "", modified, body)
}

// counted note l'heure de chaque lecture, pour savoir si la télé lit encore.
type counted struct {
	f   *os.File
	g   *Grant
	now func() time.Time
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.f.Read(p)
	c.g.last.Store(c.now().UnixMilli())
	return n, err
}

func (c *counted) Seek(off int64, whence int) (int64, error) { return c.f.Seek(off, whence) }
