package control

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/media"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// L'accueil, comme sur le téléphone : l'ordre de « Mes favoris » (et le nom, l'icône, la couleur choisis pour chacun),
// « Coller un lien » et « Fichiers » de « Caster autre chose ».

// HomePrefs : ce que l'utilisateur a réglé dans « Mes favoris ». Les clés sont celles du téléphone : « f: » dossier du
// réseau, « c: » chaîne, « s: » site, « a: » ambiance.
type HomePrefs struct {
	Order     []string            `json:"order"`
	Styles    map[string]FavStyle `json:"styles"`
	Hidden    []string            `json:"hidden"`    // chaînes retirées des favoris sur ce PC
	Dismissed []string            `json:"dismissed"` // suggestions « À découvrir » écartées (cartes hors sites)
}

// FavStyle : nom, icône et couleur d'un favori personnalisé.
type FavStyle struct {
	Name  string `json:"name,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Color string `json:"color,omitempty"`
}

var homeMu sync.Mutex

// Extensions lues directement (comme Mime.ext du téléphone) : le reste est d'abord regardé (liste de chaînes, HLS, page).
var linkVideo = map[string]bool{"mp4": true, "mkv": true, "webm": true, "avi": true, "mov": true, "ts": true, "mp3": true, "m4v": true, "flv": true}

// Fichiers du PC que « Fichiers » sait lire, et leur format.
var fileMimes = map[string]string{".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac", ".wav": "audio/wav",
	".ogg": "audio/ogg", ".opus": "audio/ogg"}

var fileVideos = map[string]bool{".mp4": true, ".m4v": true, ".mkv": true, ".avi": true, ".ts": true, ".m2ts": true, ".webm": true, ".mov": true,
	".mpg": true, ".mpeg": true, ".ogv": true, ".flv": true, ".wmv": true, ".3gp": true}

var linkClient = &http.Client{Timeout: 8 * time.Second}

func (s *Server) homeRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	mux.HandleFunc("GET /api/home", func(w http.ResponseWriter, _ *http.Request) { answer(w, s.homePrefs()) })
	do("POST /api/home", func(r *http.Request) error {
		var q HomePrefs
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Order) > 2000 || len(q.Styles) > 2000 || len(q.Hidden) > 2000 || len(q.Dismissed) > 200 {
			return apierr.BadRequest
		}
		for k, st := range q.Styles {
			if n := []rune(strings.TrimSpace(st.Name)); len(n) > 120 {
				st.Name = string(n[:120])
			}
			if len(st.Icon) > 32 || len(st.Color) > 16 {
				return apierr.BadRequest
			}
			q.Styles[k] = st
		}
		homeMu.Lock()
		defer homeMu.Unlock()
		b, _ := json.MarshalIndent(q, "", " ")
		return os.WriteFile(filepath.Join(s.Engine.Config.Dir(), "accueil.json"), b, 0o600)
	})
	// « Coller un lien » : {"url": "…", "here": true si sur ce PC}. Rend {"tv"|"player"} une fois lancé, {"list": true} pour
	// une liste de chaînes, {"page": true} pour une page web (la fenêtre l'ouvre dans son navigateur, qui repère ses vidéos).
	mux.HandleFunc("POST /api/home/link", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			URL  string
			Here bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		out, err := s.watchLink(r.Context(), strings.TrimSpace(q.URL), q.Here)
		if err != nil {
			if apierr.From(err) == apierr.Internal {
				s.Engine.Log.Error("lien impossible à lire", "err", withoutAddress(err))
			}
			apierr.Write(w, err)
			return
		}
		answer(w, out)
	})
	// « Fichiers » : {"path": "…"} choisi dans la fenêtre de choix du système, lu sur la télé choisie ou sur ce PC.
	mux.HandleFunc("POST /api/home/file", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Path string
			Here bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q) != nil || !filepath.IsAbs(q.Path) {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		out, err := s.watchPath(r.Context(), q.Path, q.Here)
		if err != nil {
			if apierr.From(err) == apierr.Internal {
				s.Engine.Log.Error("fichier impossible à lire", "err", err)
			}
			apierr.Write(w, err)
			return
		}
		answer(w, out)
	})
}

func (s *Server) homePrefs() HomePrefs {
	p := HomePrefs{Order: []string{}, Styles: map[string]FavStyle{}, Hidden: []string{}, Dismissed: []string{}}
	if b, err := os.ReadFile(filepath.Join(s.Engine.Config.Dir(), "accueil.json")); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	if p.Styles == nil {
		p.Styles = map[string]FavStyle{}
	}
	return p
}

type linked struct {
	watched
	List bool `json:"list,omitempty"`
	Page bool `json:"page,omitempty"`
}

// watchLink : comme le téléphone, un fichier vidéo évident part tout de suite ; sinon on regarde d'abord ce que c'est.
func (s *Server) watchLink(ctx context.Context, address string, here bool) (linked, error) {
	u := webAddress(address)
	if u == nil {
		return linked{}, webRefused
	}
	q := WebVideo{URL: u.String(), Here: here, Title: linkTitle(u)}
	if !linkVideo[strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), ".")] {
		kind, err := sniff(ctx, q.URL)
		if err != nil {
			return linked{}, webRefused
		}
		switch kind {
		case "list":
			return linked{List: true}, nil
		case "page":
			return linked{Page: true}, nil
		case "hls":
			q.HLS = true
		}
	}
	out, err := s.watchWeb(ctx, q)
	return linked{watched: out}, err
}

// linkTitle : le nom du fichier dans l'adresse, sinon l'adresse.
func linkTitle(u *url.URL) string {
	if name, err := url.PathUnescape(path.Base(u.Path)); err == nil && name != "/" && name != "." && name != "" {
		return name
	}
	return u.String()
}

// sniff lit le début de ce que donne l'adresse : liste de chaînes (M3U avec #EXTINF, sans balise HLS), liste HLS,
// page web, ou une vidéo.
func sniff(ctx context.Context, address string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := linkClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return "", apierr.NotFound
	}
	head, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	return sniffKind(res.Header.Get("Content-Type"), head), nil
}

func sniffKind(ctype string, head []byte) string {
	text := bytes.TrimLeft(bytes.TrimPrefix(head, []byte{0xef, 0xbb, 0xbf}), " \r\n\t")
	if bytes.HasPrefix(text, []byte("#EXTM3U")) {
		hls := false
		for _, tag := range []string{"#EXT-X-TARGETDURATION", "#EXT-X-STREAM-INF", "#EXT-X-MEDIA-SEQUENCE"} {
			hls = hls || bytes.Contains(text, []byte(tag))
		}
		if !hls && bytes.Contains(text, []byte("#EXTINF")) {
			return "list"
		}
		return "hls"
	}
	ct := strings.ToLower(ctype)
	if strings.Contains(ct, "mpegurl") {
		return "hls"
	}
	if strings.HasPrefix(ct, "text/html") || strings.Contains(ct, "xhtml") {
		return "page"
	}
	if l := bytes.ToLower(text[:min(len(text), 512)]); bytes.HasPrefix(l, []byte("<!doctype html")) || bytes.HasPrefix(l, []byte("<html")) {
		return "page"
	}
	return "video"
}

// watchPath lit un fichier du PC choisi par l'utilisateur : sur la télé choisie (lien comme pour un film partagé), sinon
// dans le lecteur de ce PC.
func (s *Server) watchPath(ctx context.Context, file string, here bool) (watched, error) {
	file = filepath.Clean(file)
	ext := strings.ToLower(filepath.Ext(file))
	mime := fileMimes[ext]
	if mime == "" && fileVideos[ext] {
		mime = tv.FileMime("f"+ext, "")
	}
	if mime == "" {
		return watched{}, apierr.BadRequest // ni vidéo ni son connus
	}
	if st, err := os.Stat(file); err != nil || !st.Mode().IsRegular() {
		return watched{}, apierr.FileNotFound
	}
	key := "fichier:" + file
	title := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	e := s.Engine
	start := e.History.Get(key).Resume()
	s.mu.Lock()
	s.names[key] = [2]string{title, ""}
	s.mu.Unlock()
	if t := e.Config.Get().TV; t.ID != "" && !here {
		g := e.Media.Grant(&media.Grant{Root: filepath.Dir(file), Path: filepath.Base(file), Mime: mime, Device: engine.OwnDevice, Video: true, TV: true})
		m := tv.Media{Key: key, Title: title, Mime: mime, Start: start, Path: g.URLPath(), Retype: g.Retype}
		return watched{TV: t.Name}, s.cast(ctx, t.ID, m)
	}
	open := s.Open
	if open == nil {
		open = system.PlayVideo
	}
	play := system.Play{Start: start, Progress: func(pos, dur float64) { s.progress(key, pos, dur, false) }}
	name, err := open(e.Config.Get().Player, file, mime, play)
	return watched{Player: name}, playerError(err)
}
