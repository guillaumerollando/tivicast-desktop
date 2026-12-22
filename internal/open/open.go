// Package open : les sources ouvertes, comme OpenSources.kt et FreeServices.kt du téléphone. Des catalogues publics,
// gratuits et légaux, sans compte :
//   - les services gratuits du pays (Arte, Plex, ARD, ZDF) : leur catalogue du moment vient de TMDB (données JustWatch,
//     à citer), « ses films et séries gratuits dans ce pays ». TMDB ne donne pas l'adresse du titre chez le service :
//     on ouvre sa page, ou la recherche du service sur ce titre, dans le navigateur de l'appli ;
//   - PeerTube : les vidéos de la chaîne du Blender Studio (son instance officielle) ;
//   - Internet Archive : ses collections tenues, domaine public ou Creative Commons.
//
// TMDB fait foi : un titre qu'il dit gratuit chez un service y est montré, sans autre vérification. Chaque catalogue est
// gardé 24 h sur le disque ; un catalogue injoignable garde l'ancien.
package open

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
)

// Les sources, avec les mêmes noms que le téléphone (OpenSources.Source).
const (
	Arte     = "ARTE"
	Plex     = "PLEX"
	ARD      = "ARD"
	ZDF      = "ZDF"
	PeerTube = "PEERTUBE"
	Archive  = "ARCHIVE"
	// Free : les films libres rangés dans l'appli (internal/online). Pas une source de ce paquet, mais synchronisée
	// avec le téléphone de la même façon (ordre « open » de /v1/sources).
	Free = "FREE"
)

// Service est un service gratuit dont TMDB connaît le catalogue. ID : son numéro chez TMDB. Ads : payé par la pub.
type Service struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	ID        int      `json:"-"`
	Site      string   `json:"site"`
	Ads       bool     `json:"ads,omitempty"`
	Countries []string `json:"-"`
}

// Plex : presque partout ; les pays où TMDB lui connaît un catalogue.
var plexCountries = []string{"FR", "BE", "CH", "LU", "MC", "DE", "AT", "ES", "IT", "PT", "NL", "GB", "IE", "US", "CA", "MX",
	"BR", "AR", "CL", "CO", "PE", "AU", "NZ", "PL", "CZ", "SK", "HU", "RO", "SE", "NO", "DK", "FI", "GR", "JP"}

// Services : ceux du téléphone, dans le même ordre.
var Services = []Service{
	{Arte, "Arte", 234, "arte.tv", false, []string{"FR", "DE", "AT", "CH", "BE", "LU", "MC", "ES", "IT", "PL", "GB"}},
	{Plex, "Plex", 538, "plex.tv", true, plexCountries},
	{ARD, "ARD Mediathek", 219, "ardmediathek.de", false, []string{"DE"}},
	{ZDF, "ZDF", 537, "zdf.de", false, []string{"DE", "AT", "CH"}},
}

// Sources : tout ce qu'on peut ajouter, dans l'ordre du téléphone.
var Sources = []string{PeerTube, Archive, Arte, Plex, ARD, ZDF}

// Known dit si code est une source ouverte (ou Free).
func Known(code string) bool { return code == Free || slices.Contains(Sources, code) }

func service(code string) (Service, bool) {
	for _, s := range Services {
		if s.Code == code {
			return s, true
		}
	}
	return Service{}, false
}

// Region : le pays où regarder ce service, vide s'il n'y existe pas.
func Region(code, country string) string {
	s, ok := service(code)
	if !ok {
		return ""
	}
	if slices.Contains(s.Countries, country) {
		return country
	}
	return ""
}

// Available : les sources qu'on peut ajouter dans ce pays (PeerTube et Internet Archive partout ; les services
// seulement là où ils existent, et seulement si TMDB est là pour dire leur catalogue).
func Available(country string, tmdb bool) []string {
	out := []string{}
	for _, c := range Sources {
		if _, isService := service(c); !isService || tmdb && Region(c, country) != "" {
			out = append(out, c)
		}
	}
	return out
}

// Title est un film, une série ou une vidéo d'une source ouverte, comme la fenêtre le montre.
type Title struct {
	ID       string   `json:"id"`   // « fs:m123 » (TMDB), « pt:uuid », « ia:identifiant »
	Type     string   `json:"type"` // movie, show
	Title    string   `json:"title"`
	Year     int      `json:"year,omitempty"`
	Rating   float64  `json:"rating,omitempty"`
	Genres   []string `json:"genres,omitempty"`
	TMDB     int      `json:"tmdb,omitempty"`
	Poster   string   `json:"poster,omitempty"`   // image de TMDB (/api/art)
	Backdrop string   `json:"backdrop,omitempty"` // image de TMDB
	Image    string   `json:"img,omitempty"`      // autre image, servie à la fenêtre par /api/services/{id}/image
	HasImage bool     `json:"image,omitempty"`
	Wide     bool     `json:"wide,omitempty"` // l'image est une vignette, pas une affiche
	On       []string `json:"on"`             // les sources où le voir (services gratuits : leur site s'ouvre)
	Rank     int      `json:"rank"`           // place dans son catalogue (les plus connus d'abord)
	Minutes  int      `json:"minutes,omitempty"`
	Host     string   `json:"host,omitempty"` // PeerTube : son instance
}

// list est un catalogue gardé.
type list struct {
	At    int64   `json:"at"`
	Items []Title `json:"items"`
}

// Store lit les catalogues des sources ouvertes et les garde.
type Store struct {
	OnChange func()
	// TMDB interroge TMDB (titles.Store.API) ; nil : pas de services gratuits.
	TMDB func(ctx context.Context, path string, q url.Values, out any) error

	dir    string
	log    *slog.Logger
	client *http.Client
	ctx    context.Context
	stop   context.CancelFunc
	mu     sync.Mutex
	lists  map[string]list
	busy   map[string]bool
	failed map[string]time.Time
	media  map[string]online.Source // vidéos de PeerTube et d'Internet Archive déjà cherchées, par identifiant
	logos  map[string]string        // logo TMDB de chaque service, par « pays:code » (« FR:ARTE » → « /abc.jpg »)
	rev    int64
}

const (
	fresh    = 24 * time.Hour
	retry    = 30 * time.Minute
	maxBody  = 8 << 20
	fileName = "catalogues.json"
)

// New range les catalogues dans dir.
func New(dir string, log *slog.Logger) *Store {
	ctx, stop := context.WithCancel(context.Background())
	s := &Store{OnChange: func() {}, dir: dir, log: log, client: &http.Client{Timeout: 20 * time.Second}, ctx: ctx, stop: stop,
		lists: map[string]list{}, busy: map[string]bool{}, failed: map[string]time.Time{}, media: map[string]online.Source{}, logos: map[string]string{}, rev: 1}
	var saved struct {
		Lists map[string]list          `json:"lists"`
		Media map[string]online.Source `json:"media"`
		Logos map[string]string        `json:"logos"`
	}
	if b, err := os.ReadFile(filepath.Join(dir, fileName)); err == nil && json.Unmarshal(b, &saved) == nil {
		if saved.Lists != nil {
			s.lists = saved.Lists
		}
		if saved.Media != nil {
			s.media = saved.Media
		}
		if saved.Logos != nil {
			s.logos = saved.Logos
		}
	}
	return s
}

// Close arrête les demandes en cours.
func (s *Store) Close() { s.stop() }

// save écrit les catalogues. À appeler avec le verrou.
func (s *Store) save() {
	b, err := json.Marshal(struct {
		Lists map[string]list          `json:"lists"`
		Media map[string]online.Source `json:"media"`
		Logos map[string]string        `json:"logos"`
	}{s.lists, s.media, s.logos})
	if err != nil {
		return
	}
	if os.MkdirAll(s.dir, 0o700) == nil {
		_ = config.WriteFile(filepath.Join(s.dir, fileName), b)
	}
}

// Rev change avec ce qu'il y a à montrer.
func (s *Store) Rev() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rev
}

// want : les catalogues d'une source, par clé.
type want struct {
	key  string
	load func(ctx context.Context) ([]Title, error)
}

func (s *Store) wanted(code, country, lang string) []want {
	if svc, ok := service(code); ok {
		region := Region(code, country)
		if region == "" || s.TMDB == nil {
			return nil
		}
		return []want{{"tmdb-" + code + "-" + region + "-" + lang, func(ctx context.Context) ([]Title, error) { return s.tmdbList(ctx, svc, region, lang) }}}
	}
	switch code {
	case PeerTube:
		// La chaîne des films du Blender Studio, pas tout le serveur (tutoriels, conférences).
		return []want{{"pt-blender-films", func(ctx context.Context) ([]Title, error) {
			return s.peertubeChannel(ctx, "video.blender.org", "/api/v1/video-channels/blender_open_movies/videos?sort=-publishedAt&count=40")
		}}}
	case Archive:
		var out []want
		for _, c := range archiveCollections {
			out = append(out, want{"ia-" + c, func(ctx context.Context) ([]Title, error) { return s.archiveCollection(ctx, c) }})
		}
		return out
	}
	return nil
}

// Titles rend les titres des sources on, et demande en arrière-plan ceux qui manquent ou ont plus de 24 h.
// Un titre présent chez deux services n'est montré qu'une fois, avec les deux endroits. loading : des catalogues arrivent.
func (s *Store) Titles(on []string, country, lang string) (out []Title, loading bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	at := map[string]int{}
	for _, code := range Sources {
		if !slices.Contains(on, code) {
			continue
		}
		for _, w := range s.wanted(code, country, lang) {
			l, ok := s.lists[w.key]
			if (!ok || now.Sub(time.UnixMilli(l.At)) > fresh) && !s.busy[w.key] && now.Sub(s.failed[w.key]) > retry {
				s.busy[w.key] = true
				go s.fetch(w)
			}
			loading = loading || s.busy[w.key] && !ok
			for _, t := range l.Items {
				if i, dup := at[t.ID]; dup {
					for _, c := range t.On {
						if !slices.Contains(out[i].On, c) {
							out[i].On = append(out[i].On, c)
						}
					}
					continue
				}
				t.On = append([]string{}, t.On...)
				at[t.ID] = len(out)
				out = append(out, t)
			}
		}
	}
	if out == nil {
		out = []Title{}
	}
	return out, loading
}

// Logo rend le logo TMDB d'un service (« /abc.jpg », image https://image.tmdb.org/t/p/w92/abc.jpg), comme le repère
// du téléphone ; "" tant qu'il n'est pas connu : la liste des services du pays est alors demandée une fois à TMDB, en
// arrière-plan, puis gardée.
func (s *Store) Logo(code, country string) string {
	_, ok := service(code)
	region := Region(code, country)
	if !ok || region == "" || s.TMDB == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.logos[region+":"+code]; ok {
		return p
	}
	key := "logos-" + region
	if !s.busy[key] && time.Since(s.failed[key]) > retry {
		s.busy[key] = true
		go s.fetchLogos(region, key)
	}
	return ""
}

func (s *Store) fetchLogos(region, key string) {
	ctx, cancel := context.WithTimeout(s.ctx, time.Minute)
	defer cancel()
	var r struct {
		Results []struct {
			ID   int    `json:"provider_id"`
			Logo string `json:"logo_path"`
		} `json:"results"`
	}
	err := s.TMDB(ctx, "watch/providers/movie", url.Values{"watch_region": {region}}, &r)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, key)
	if err != nil {
		s.failed[key] = time.Now()
		return
	}
	for _, svc := range Services {
		s.logos[region+":"+svc.Code] = "" // connu : pas de logo dans ce pays (le nom reste en texte)
		for _, p := range r.Results {
			if p.ID == svc.ID && strings.HasPrefix(p.Logo, "/") {
				s.logos[region+":"+svc.Code] = p.Logo
			}
		}
	}
	s.rev++
	s.save()
	go s.OnChange()
}

func (s *Store) fetch(w want) {
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Minute)
	defer cancel()
	items, err := w.load(ctx)
	s.mu.Lock()
	delete(s.busy, w.key)
	if err != nil || len(items) == 0 {
		s.failed[w.key] = time.Now()
		s.mu.Unlock()
		if s.ctx.Err() == nil {
			s.log.Info("source ouverte injoignable", "catalogue", w.key, "err", err)
		}
		return
	}
	s.lists[w.key] = list{At: time.Now().UnixMilli(), Items: items}
	// Les catalogues d'une autre langue ou d'un autre pays ne servent plus : seuls les 40 plus récents restent.
	if len(s.lists) > 40 {
		var oldest string
		for k, l := range s.lists {
			if oldest == "" || l.At < s.lists[oldest].At {
				oldest = k
			}
		}
		delete(s.lists, oldest)
	}
	s.rev++
	s.save()
	s.mu.Unlock()
	s.OnChange()
}

// Find rend un titre déjà lu, d'après son identifiant.
func (s *Store) Find(id string) (Title, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.find(id)
}

func (s *Store) find(id string) (Title, bool) {
	var found Title
	ok := false
	for _, l := range s.lists {
		for _, t := range l.Items {
			if t.ID != id {
				continue
			}
			if !ok {
				found, ok = t, true
				found.On = append([]string{}, t.On...)
				continue
			}
			for _, c := range t.On {
				if !slices.Contains(found.On, c) {
					found.On = append(found.On, c)
				}
			}
		}
	}
	return found, ok
}

// unsafeWords : comme le téléphone, ce qui n'a rien à faire sur l'accueil d'une famille.
var unsafeWords = regexp.MustCompile(`(?i)\b(sex|nude|nudi|naked|erotic|porn|xxx|nazi|nymph)`)

// get lit une réponse JSON. Les erreurs ne contiennent jamais l'adresse demandée.
func (s *Store) get(ctx context.Context, address string, out any) error {
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return errors.New("demande impossible")
	}
	r.Header.Set("Accept", "application/json")
	res, err := s.client.Do(r)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("réponse %s", res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(out)
}

// ---------------------------------------------------------------- services gratuits (TMDB)

type tmdbTitle struct {
	ID       int     `json:"id"`
	Title    string  `json:"title"`
	Name     string  `json:"name"`
	Released string  `json:"release_date"`
	Aired    string  `json:"first_air_date"`
	Poster   string  `json:"poster_path"`
	Backdrop string  `json:"backdrop_path"`
	Vote     float64 `json:"vote_average"`
	Genres   []int   `json:"genre_ids"`
}

// Genre traduit un numéro de genre de TMDB (titles.Genre) ; nil : aucun.
var Genre func(int) string = func(int) string { return "" }

// tmdbList : les films et les séries gratuits d'un service dans ce pays, les plus connus d'abord (~140 titres).
func (s *Store) tmdbList(ctx context.Context, svc Service, region, lang string) ([]Title, error) {
	var out []Title
	var first error
	for _, k := range []struct {
		kind  string
		pages int
	}{{"movie", 5}, {"tv", 3}} {
		for page := 1; page <= k.pages; page++ {
			q := url.Values{"language": {lang}, "watch_region": {region}, "with_watch_providers": {strconv.Itoa(svc.ID)},
				"with_watch_monetization_types": {"free|ads"}, "sort_by": {"popularity.desc"}, "include_adult": {"false"}, "page": {strconv.Itoa(page)}}
			var r struct {
				Results []tmdbTitle `json:"results"`
				Pages   int         `json:"total_pages"`
			}
			if err := s.TMDB(ctx, "discover/"+k.kind, q, &r); err != nil {
				first = cmp.Or(first, err)
				break
			}
			for _, t := range r.Results {
				if x, ok := fromTMDB(t, k.kind == "tv", svc.Code); ok {
					x.Rank = len(out)
					out = append(out, x)
				}
			}
			if page >= r.Pages {
				break
			}
		}
	}
	if svc.Ads {
		// Plex loue aussi des films : « ce service + gratuit » ne lie pas les deux. Seul le détail du titre dit chez qui
		// il est gratuit (les chaînes publiques, elles, ne font rien payer).
		out = s.onlyFree(ctx, out, svc, region)
	}
	if len(out) == 0 {
		return nil, first
	}
	return out, nil
}

func fromTMDB(t tmdbTitle, series bool, code string) (Title, bool) {
	name := strings.TrimSpace(t.Title + t.Name)
	if name == "" || !strings.HasPrefix(t.Poster, "/") || unsafeWords.MatchString(name) {
		return Title{}, false
	}
	x := Title{ID: fmt.Sprintf("fs:%s%d", map[bool]string{true: "s", false: "m"}[series], t.ID), Type: map[bool]string{true: "show", false: "movie"}[series],
		Title: name, Rating: t.Vote, TMDB: t.ID, Poster: strings.TrimPrefix(t.Poster, "/"), Backdrop: strings.TrimPrefix(t.Backdrop, "/"), On: []string{code}}
	if d := t.Released + t.Aired; len(d) >= 4 {
		x.Year, _ = strconv.Atoi(d[:4])
	}
	for _, id := range t.Genres {
		if g := Genre(id); g != "" && !slices.Contains(x.Genres, g) {
			x.Genres = append(x.Genres, g)
		}
	}
	return x, true
}

// onlyFree garde les titres que TMDB dit gratuits chez svc dans ce pays (gratuit, ou gratuit avec pub).
func (s *Store) onlyFree(ctx context.Context, all []Title, svc Service, region string) []Title {
	keep := make([]bool, len(all))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i, t := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			var r struct {
				Results map[string]struct {
					Free []struct {
						ID int `json:"provider_id"`
					} `json:"free"`
					Ads []struct {
						ID int `json:"provider_id"`
					} `json:"ads"`
				} `json:"results"`
			}
			kind := map[bool]string{true: "tv", false: "movie"}[t.Type == "show"]
			if s.TMDB(ctx, fmt.Sprintf("%s/%d/watch/providers", kind, t.TMDB), url.Values{}, &r) != nil {
				keep[i] = true // TMDB ne répond pas : la liste du service fait foi
				return
			}
			c := r.Results[region]
			for _, p := range append(c.Free, c.Ads...) {
				keep[i] = keep[i] || p.ID == svc.ID
			}
		}()
	}
	wg.Wait()
	out := all[:0]
	for i, t := range all {
		if keep[i] {
			t.Rank = len(out)
			out = append(out, t)
		}
	}
	return out
}

// Page : l'adresse à ouvrir pour regarder ce titre chez ce service, dans la langue de l'appli.
func (s *Store) Page(ctx context.Context, id, code, lang string) (string, error) {
	t, ok := s.Find(id)
	svc, isService := service(code)
	if !ok || !isService || t.TMDB == 0 {
		return "", errors.New("titre inconnu")
	}
	english := func() string {
		if s.TMDB == nil {
			return ""
		}
		var r struct{ Title, Name string }
		kind := map[bool]string{true: "tv", false: "movie"}[t.Type == "show"]
		if s.TMDB(ctx, fmt.Sprintf("%s/%d", kind, t.TMDB), url.Values{"language": {"en-US"}}, &r) != nil {
			return ""
		}
		return r.Title + r.Name
	}
	short, _, _ := strings.Cut(lang, "-")
	switch svc.Code {
	case Arte:
		l := "en"
		if slices.Contains([]string{"fr", "de", "en", "es", "it", "pl"}, short) {
			l = short
		}
		return "https://www.arte.tv/" + l + "/search/?q=" + url.QueryEscape(ShortName(t.Title, english())), nil
	case Plex:
		return s.plexPage(ctx, t, english(), lang), nil
	case ARD:
		return "https://www.ardmediathek.de/suche/" + url.PathEscape(t.Title), nil
	case ZDF:
		return "https://www.zdf.de/suche?q=" + url.QueryEscape(t.Title), nil
	}
	return "", errors.New("service inconnu")
}

// ShortName : un sous-titre ajouté par la traduction (« Flow, le chat qui n'avait plus peur de l'eau ») perd la recherche
// d'Arte : le titre court, celui d'origine, tombe juste.
func ShortName(name, english string) string {
	if len(english) >= 3 && regexp.MustCompile(`(?i)^`+regexp.QuoteMeta(english)+`\s*[,:(–-].*`).MatchString(name) {
		return english
	}
	return name
}

// Slug : « The Man from Earth » → « the-man-from-earth ».
func Slug(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r), r == '\'', r == '’', r == '.':
		case r == '&':
			b.WriteString("and")
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(regexp.MustCompile(`-+`).ReplaceAllString(b.String(), "-"), "-")
}

// plexPage : la page du titre chez Plex (« /movie/rashomon-1950 »), sinon sa recherche. Vérifiée seulement au clic,
// jamais en série : Plex refuse les demandes en rafale.
func (s *Store) plexPage(ctx context.Context, t Title, english, lang string) string {
	prefix := ""
	if l := strings.ToLower(lang); l == "pt" || l == "pt-br" {
		prefix = "/pt-br"
	} else if slices.Contains([]string{"fr", "de", "es", "it", "nl"}, l) {
		prefix = "/" + l
	}
	name := cmp.Or(english, t.Title)
	path := "/" + map[bool]string{true: "show", false: "movie"}[t.Type == "show"] + "/" + Slug(name)
	tries := []string{path}
	if t.Year > 0 {
		tries = []string{fmt.Sprintf("%s-%d", path, t.Year), path} // avec l'année d'abord : un autre film du même titre peut répondre
	}
	for _, p := range tries {
		title, code := s.pageTitle(ctx, "https://watch.plex.tv"+p)
		if code == http.StatusNotFound {
			continue
		}
		if code != http.StatusOK || t.Year == 0 || strings.Contains(title, fmt.Sprintf("(%d)", t.Year)) {
			return "https://watch.plex.tv" + prefix + p
		}
	}
	return "https://watch.plex.tv" + prefix + "/search?q=" + url.QueryEscape(name)
}

// pageTitle : le titre d'une page, sans la lire en entier (celles de Plex font 1 Mo).
func (s *Store) pageTitle(ctx context.Context, address string) (string, int) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return "", 0
	}
	res, err := s.client.Do(r)
	if err != nil {
		return "", 0
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", res.StatusCode
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 400_000))
	html := string(b)
	_, after, _ := strings.Cut(html, "<title")
	_, after, _ = strings.Cut(after, ">")
	title, _, _ := strings.Cut(after, "</title>")
	return title, http.StatusOK
}

// ---------------------------------------------------------------- PeerTube

// peertubeChannel : les vidéos récentes d'une chaîne choisie et sûre (son instance officielle). Les films du Blender
// Studio vont dans « Animation ».
// notFilm : ce qui accompagne les films sur la chaîne (making of, bande-annonce, démonstration).
var notFilm = regexp.MustCompile(`(?i)making of|teaser|trailer|showcase|bande.annonce`)

// L'année de publication sur le serveur n'est pas celle du film : elle n'est pas montrée.
func (s *Store) peertubeChannel(ctx context.Context, host, path string) ([]Title, error) {
	var r struct {
		Data []struct {
			UUID      string `json:"uuid"`
			Name      string `json:"name"`
			Thumbnail string `json:"thumbnailPath"`
			Preview   string `json:"previewPath"`
			Duration  int    `json:"duration"`
			Live      bool   `json:"isLive"`
		} `json:"data"`
	}
	if err := s.get(ctx, "https://"+host+path, &r); err != nil {
		return nil, err
	}
	var out []Title
	for _, v := range r.Data {
		name := strings.TrimSpace(v.Name)
		if v.UUID == "" || name == "" || v.Live || v.Duration < 120 || notFilm.MatchString(name) || unsafeWords.MatchString(name) {
			continue
		}
		t := Title{ID: "pt:" + v.UUID, Type: "movie", Title: name, Genres: []string{"animation"}, On: []string{PeerTube}, Wide: true, Host: host, Rank: len(out), Minutes: v.Duration / 60}
		if img := cmp.Or(v.Preview, v.Thumbnail); strings.HasPrefix(img, "/") {
			t.Image, t.HasImage = "https://"+host+img, true
		}
		out = append(out, t)
	}
	return out, nil
}

// ---------------------------------------------------------------- Internet Archive

// Les collections tenues par Internet Archive, comme l'accueil du téléphone. Les dessins animés vont dans « Animation » ;
// le reste n'a pas de genre connu (« Domaine public » sur l'accueil).
var archiveCollections = []string{"feature_films", "classic_cartoons", "silent_films", "prelinger"}

func (s *Store) archiveCollection(ctx context.Context, collection string) ([]Title, error) {
	q := "collection:" + collection + " AND mediatype:movies AND (licenseurl:*publicdomain* OR licenseurl:*creativecommons*)"
	if collection != "feature_films" { // domaine public par nature : beaucoup n'ont pas le champ « licence » rempli
		q = "collection:" + collection + " AND mediatype:movies"
	}
	address := "https://archive.org/advancedsearch.php?" + url.Values{"q": {q}, "fl[]": {"identifier", "title", "year"}, "sort[]": {"downloads desc"},
		"rows": {"30"}, "output": {"json"}}.Encode()
	var r struct {
		Response struct {
			Docs []struct {
				ID    string          `json:"identifier"`
				Title json.RawMessage `json:"title"`
				Year  json.RawMessage `json:"year"`
			} `json:"docs"`
		} `json:"response"`
	}
	if err := s.get(ctx, address, &r); err != nil {
		return nil, err
	}
	var out []Title
	for _, d := range r.Response.Docs {
		title := strings.TrimSpace(firstText(d.Title))
		if d.ID == "" || title == "" || unsafeWords.MatchString(title) || !safeID.MatchString(d.ID) {
			continue
		}
		t := Title{ID: "ia:" + d.ID, Type: "movie", Title: title, On: []string{Archive}, Rank: len(out), Image: "https://archive.org/services/img/" + d.ID, HasImage: true}
		if y := firstText(d.Year); len(y) >= 4 {
			t.Year, _ = strconv.Atoi(y[:4])
		}
		if collection == "classic_cartoons" {
			t.Genres = []string{"animation"}
		}
		out = append(out, t)
	}
	return out, nil
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,120}$`)

// firstText : un champ d'Internet Archive, tantôt texte, tantôt nombre, tantôt liste.
func firstText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var l []string
	if json.Unmarshal(raw, &l) == nil && len(l) > 0 {
		return l[0]
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}

// ---------------------------------------------------------------- lecture

// Source rend de quoi lire une vidéo de PeerTube ou d'Internet Archive (cherchée une fois, puis gardée).
func (s *Store) Source(ctx context.Context, id string) (online.Source, bool) {
	if !strings.HasPrefix(id, "pt:") && !strings.HasPrefix(id, "ia:") {
		return online.Source{}, false
	}
	s.mu.Lock()
	src, ok := s.media[id]
	t, known := s.find(id)
	s.mu.Unlock()
	if ok {
		return src, true
	}
	if !known {
		return online.Source{}, false
	}
	var err error
	if strings.HasPrefix(id, "pt:") {
		src, err = s.peertubeMedia(ctx, t)
	} else {
		src, err = s.archiveMedia(ctx, t)
	}
	if err != nil {
		s.log.Info("vidéo d'une source ouverte introuvable", "err", err)
		return online.Source{}, false
	}
	s.mu.Lock()
	s.media[id] = src
	s.save()
	s.mu.Unlock()
	return src, true
}

// ByKey retrouve une vidéo déjà lancée d'après son adresse (celle de l'historique).
func (s *Store) ByKey(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, src := range s.media {
		if src.Key == key {
			return id, true
		}
	}
	return "", false
}

// peertubeMedia : la liste HLS (toutes qualités), sinon le meilleur fichier.
func (s *Store) peertubeMedia(ctx context.Context, t Title) (online.Source, error) {
	var v struct {
		Playlists []struct {
			URL string `json:"playlistUrl"`
		} `json:"streamingPlaylists"`
		Files []struct {
			URL        string `json:"fileUrl"`
			Resolution struct {
				ID int `json:"id"`
			} `json:"resolution"`
		} `json:"files"`
	}
	if err := s.get(ctx, "https://"+t.Host+"/api/v1/videos/"+url.PathEscape(strings.TrimPrefix(t.ID, "pt:")), &v); err != nil {
		return online.Source{}, err
	}
	src := online.Source{Title: t.Title, Poster: t.Image, Name: t.Title + ".mp4", Mime: "video/mp4"}
	if len(v.Playlists) > 0 && web(v.Playlists[0].URL) {
		src.URL, src.Mime, src.Name = v.Playlists[0].URL, "application/vnd.apple.mpegurl", t.Title+".m3u8"
	} else {
		best := -1
		for _, f := range v.Files {
			if web(f.URL) && f.Resolution.ID > best {
				best, src.URL = f.Resolution.ID, f.URL
			}
		}
	}
	if src.URL == "" {
		return online.Source{}, errors.New("pas de vidéo")
	}
	src.Key = src.URL
	return src, nil
}

// archiveMedia : la vidéo MP4 la plus légère qui reste correcte (h.264, sinon 512 kb/s).
func (s *Store) archiveMedia(ctx context.Context, t Title) (online.Source, error) {
	id := strings.TrimPrefix(t.ID, "ia:")
	var m struct {
		Files []struct {
			Name   string `json:"name"`
			Format string `json:"format"`
		} `json:"files"`
	}
	if err := s.get(ctx, "https://archive.org/metadata/"+url.PathEscape(id), &m); err != nil {
		return online.Source{}, err
	}
	best, rank := "", 3
	for _, f := range m.Files {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".mp4") {
			continue
		}
		format := strings.ToLower(f.Format)
		r := 2
		if strings.Contains(format, "h.264") && !strings.Contains(format, "hd") {
			r = 0
		} else if strings.Contains(format, "512kb") {
			r = 1
		}
		if r < rank {
			best, rank = f.Name, r
		}
	}
	if best == "" {
		return online.Source{}, errors.New("pas de MP4")
	}
	parts := strings.Split(best, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	u := "https://archive.org/download/" + url.PathEscape(id) + "/" + strings.Join(parts, "/")
	title := t.Title
	if t.Year > 0 {
		title = fmt.Sprintf("%s (%d)", t.Title, t.Year)
	}
	return online.Source{Key: u, URL: u, Title: title, Poster: t.Image, Name: title + ".mp4", Mime: "video/mp4"}, nil
}

func web(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}
