package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// Accueil du navigateur, comme sur le téléphone : mes sites (favoris), des sites gratuits et légaux à essayer, les
// pages gardées en favori (séries, films), et les logos des sites.

// starter : un site gratuit et légal proposé sur l'accueil du navigateur. Même liste, même ordre et mêmes pays que
// l'appli du téléphone (Starter.kt). Countries : pays où il est proposé (vide : partout).
type starter struct {
	Host      string   `json:"host"`
	Name      string   `json:"name"`
	URL       string   `json:"url"`
	Desc      string   `json:"desc"` // phrase de browser.* qui le présente
	Countries []string `json:"countries,omitempty"`
	icon      string
}

// Pays de l'Union européenne et voisins proches, où Arte est diffusée.
var europe = strings.Fields("FR DE AT CH BE LU NL IT ES PT PL IE GB DK SE FI NO CZ SK HU SI HR RO BG GR CY MT EE LV LT MC AD LI SM IS")

// Icônes publiées par les sites eux-mêmes ou par Wikimedia.
var starters = []starter{
	{"ardmediathek.de", "ARD Mediathek", "https://www.ardmediathek.de", "startArd", strings.Fields("DE AT CH LU LI"),
		"https://www.ardmediathek.de/apple-touch-icon.png"},
	{"zdf.de", "ZDF", "https://www.zdf.de", "startZdf", strings.Fields("DE AT CH"),
		"https://upload.wikimedia.org/wikipedia/commons/thumb/2/21/ZDF_logo%21_Logo_2021.svg/250px-ZDF_logo%21_Logo_2021.svg.png"},
	{"rtve.es", "RTVE Play", "https://www.rtve.es/play/", "startRtve", strings.Fields("ES AD"),
		"https://upload.wikimedia.org/wikipedia/commons/thumb/e/ee/Logo_RTVE.svg/250px-Logo_RTVE.svg.png"},
	{"arte.tv", "Arte", "https://www.arte.tv", "startArte", europe,
		"https://static-cdn.arte.tv/replay/favicons/favicon-194x194.png"},
	{"dw.com", "DW", "https://www.dw.com/en/live-tv/channel-english", "startDw", nil,
		"https://upload.wikimedia.org/wikipedia/commons/thumb/7/75/Deutsche_Welle_symbol_2012.svg/250px-Deutsche_Welle_symbol_2012.svg.png"},
	{"archive.org", "Internet Archive", "https://archive.org/details/feature_films", "startArchive", nil,
		"https://archive.org/offshoot_assets/apple-touch-icon.png"},
	{"sepiasearch.org", "PeerTube", "https://sepiasearch.org", "startPeertube", nil,
		"https://joinpeertube.org/img/icons/apple-touch-icon.png"},
	{"video.blender.org", "Blender Studio", "https://video.blender.org/c/blender_open_movies/videos?sort=-views", "startBlender", nil,
		"https://upload.wikimedia.org/wikipedia/commons/thumb/0/0c/Blender_logo_no_text.svg/250px-Blender_logo_no_text.svg.png"},
	{"commons.wikimedia.org", "Wikimedia Commons", "https://commons.wikimedia.org/w/index.php?title=Special:MediaSearch&type=video&search=film", "startCommons", nil,
		"https://commons.wikimedia.org/static/apple-touch/commons.png"},
	{"plus.nasa.gov", "NASA+", "https://plus.nasa.gov", "startNasa", nil,
		"https://plus.nasa.gov/wp-content/uploads/2023/03/cropped-nasa-png-placeholder.png?w=192"},
}

const (
	maxIcon  = 512 << 10
	maxImage = 4 << 20
)

var (
	iconMu     sync.Mutex
	iconMissed = map[string]time.Time{} // logos introuvables : redemandés au plus une fois par heure
	iconClient = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || webAddress(r.URL.String()) == nil { // jamais vers ce PC lui-même
			return http.ErrUseLastResponse
		}
		return nil
	}}
)

var dismissMu sync.Mutex

func (s *Server) websiteRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	mux.HandleFunc("GET /api/browser/home", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]any{"starters": starters, "favorites": s.favorites(), "dismissed": s.dismissed(), "muted": s.muted()})
	})
	// « Ne plus proposer » un site de la liste.
	do("POST /api/browser/dismiss", func(r *http.Request) error {
		var q struct{ Host string }
		if json.NewDecoder(r.Body).Decode(&q) != nil || q.Host == "" || len(q.Host) > 255 {
			return apierr.BadRequest
		}
		dismissMu.Lock()
		defer dismissMu.Unlock()
		list := s.dismissed()
		for _, h := range list {
			if h == q.Host {
				return nil
			}
		}
		b, _ := json.Marshal(append(list, q.Host))
		return config.WriteFile(filepath.Join(s.Engine.Config.Dir(), "sites-ecartes.json"), b)
	})
	// L'image d'une page gardée en favori (affiche, vignette d'épisode) : seulement celle d'un favori.
	mux.HandleFunc("GET /api/browser/image", func(w http.ResponseWriter, r *http.Request) {
		u, known := r.URL.Query().Get("u"), false
		for _, f := range s.favorites() {
			known = known || (f.Image != "" && f.Image == u)
		}
		var b []byte
		if known {
			b = s.pageImage(r.Context(), u)
		}
		if b == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		h := w.Header()
		h.Set("Content-Type", channels.ImageType(b))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		h.Set("Cache-Control", "max-age=604800")
		_, _ = w.Write(b)
	})
	// Le logo d'un site proposé ou mis en favori, demandé une fois puis gardé.
	mux.HandleFunc("GET /api/browser/icon/{host}", func(w http.ResponseWriter, r *http.Request) {
		b := s.siteIcon(r.Context(), strings.ToLower(r.PathValue("host")))
		if b == nil {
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

func (s *Server) dismissed() []string {
	list := []string{}
	if b, err := os.ReadFile(filepath.Join(s.Engine.Config.Dir(), "sites-ecartes.json")); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	return list
}

// iconSources : où chercher le logo d'un site. Seulement un site de la liste ou des favoris : la page ne fait pas
// demander n'importe quelle adresse au programme.
func (s *Server) iconSources(host string) []string {
	for _, st := range starters {
		if st.Host == host {
			return []string{st.icon}
		}
	}
	var out []string
	for _, f := range s.favorites() {
		u := webAddress(f.URL)
		if u == nil || strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") != host {
			continue
		}
		if f.Icon != "" && webAddress(f.Icon) != nil {
			out = append(out, f.Icon)
		}
		root := u.Scheme + "://" + u.Host
		return append(out, root+"/apple-touch-icon.png", root+"/favicon.ico")
	}
	return nil
}

func (s *Server) siteIcon(ctx context.Context, host string) []byte {
	if host == "" || strings.ContainsAny(host, `/\:`) || strings.Contains(host, "..") || strings.HasPrefix(host, ".") {
		return nil
	}
	file := filepath.Join(s.Engine.Config.Dir(), "logos-sites", host)
	if b, err := os.ReadFile(file); err == nil {
		return b
	}
	iconMu.Lock()
	wait := time.Since(iconMissed[host]) < time.Hour
	iconMu.Unlock()
	if wait {
		return nil
	}
	for _, src := range s.iconSources(host) {
		if b := fetchIcon(ctx, src); b != nil {
			_ = os.MkdirAll(filepath.Dir(file), 0o700)
			_ = config.WriteFile(file, b)
			return b
		}
	}
	if ctx.Err() == nil {
		iconMu.Lock()
		iconMissed[host] = time.Now()
		iconMu.Unlock()
	}
	return nil
}

// pageImage : l'image d'un favori, demandée une fois puis gardée.
func (s *Server) pageImage(ctx context.Context, address string) []byte {
	sum := sha256.Sum256([]byte(address))
	file := filepath.Join(s.Engine.Config.Dir(), "images-sites", hex.EncodeToString(sum[:12]))
	if b, err := os.ReadFile(file); err == nil {
		return b
	}
	b := fetchImage(ctx, address, maxImage)
	if b != nil {
		_ = os.MkdirAll(filepath.Dir(file), 0o700)
		_ = config.WriteFile(file, b)
	}
	return b
}

func fetchIcon(ctx context.Context, address string) []byte { return fetchImage(ctx, address, maxIcon) }

func fetchImage(ctx context.Context, address string, limit int) []byte {
	if webAddress(address) == nil {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 Tivicast")
	res, err := iconClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil || res.StatusCode != http.StatusOK || len(b) > limit || len(b) < 16 || channels.ImageType(b) == "" {
		return nil
	}
	return b
}
