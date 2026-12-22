package open

// Les catalogues des sources ouvertes, lus page par page : une première page d'environ 100 titres par source et par
// type (films, séries), puis la suivante quand on arrive en bas de la grille de Rechercher (More), jusqu'à la fin de la
// source. Une source déjà lue en entier ne demande rien de plus. Search interroge les sources directement sur un mot.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	tmdbPages     = 5   // pages de 20 titres chez TMDB pour une page d'ici (≈ 100)
	tmdbLast      = 500 // TMDB ne va pas plus loin
	peertubeCount = 100 // le plus que PeerTube rend d'un coup
	archiveRows   = 25  // par collection : 4 collections, ≈ 100 films par page
	retryMore     = time.Minute
	keepFound     = 600 // titres trouvés par recherche gardés
)

// Les adresses des sources (remplacées par de faux serveurs dans les tests).
var (
	archiveSite  = "https://archive.org"
	peertubeSite = "https://video.blender.org"
)

// La chaîne des films du Blender Studio, pas tout le serveur (tutoriels, conférences).
const blenderFilms = "blender_open_movies"

// feed est un catalogue lu page par page. At : quand sa première page a été lue (il est relu depuis le début après 24 h).
type feed struct {
	At    int64   `json:"at"`
	Items []Title `json:"items"`
	Pages int     `json:"pages"` // pages déjà lues
	Done  bool    `json:"done"`  // la source n'a rien de plus
}

// want : un catalogue d'une source. load lit sa page n (à partir de 1) ; done : c'était la dernière.
type want struct {
	key  string
	code string
	kind string // movie, show
	load func(ctx context.Context, page int) (items []Title, done bool, err error)
}

// State dit où en est une source pour un type : reste-t-il des pages, une page arrive-t-elle, la dernière a-t-elle
// échoué. De quoi dire honnêtement « déjà chargés », « chargement de la suite » ou « fin de la liste ».
type State struct {
	Code    string `json:"code"`
	Type    string `json:"type"` // movie, show
	More    bool   `json:"more"`
	Loading bool   `json:"loading"`
	Failed  bool   `json:"failed"`
}

// Status accompagne les titres. Loading : la première page d'une source arrive (rien encore à montrer d'elle).
type Status struct {
	Loading bool    `json:"loading"`
	Sources []State `json:"sources"`
}

func (s *Store) wanted(code, country, lang string) []want {
	if svc, ok := service(code); ok {
		region := Region(code, country)
		if region == "" || s.TMDB == nil {
			return nil
		}
		var out []want
		for _, kind := range []string{"movie", "show"} {
			out = append(out, want{"tmdb-" + code + "-" + region + "-" + lang + "-" + kind, code, kind, func(ctx context.Context, page int) ([]Title, bool, error) {
				return s.tmdbPage(ctx, svc, region, lang, kind, page)
			}})
		}
		return out
	}
	switch code {
	case PeerTube:
		return []want{{"pt-" + blenderFilms, code, "movie", s.peertubePage}}
	case Archive:
		var out []want
		for _, c := range archiveCollections {
			out = append(out, want{"ia-" + c, code, "movie", func(ctx context.Context, page int) ([]Title, bool, error) {
				return s.archiveCollection(ctx, c, page)
			}})
		}
		return out
	}
	return nil
}

// Titles rend les titres déjà lus des sources on, et demande en arrière-plan la première page de celles qui manquent ou
// ont plus de 24 h. Un titre présent chez deux services n'est montré qu'une fois, avec les deux endroits.
func (s *Store) Titles(on []string, country, lang string) ([]Title, Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	at := map[string]int{}
	out := []Title{}
	st := Status{Sources: []State{}}
	for _, code := range Sources {
		if !slices.Contains(on, code) {
			continue
		}
		for _, w := range s.wanted(code, country, lang) {
			f, ok := s.feeds[w.key]
			if (!ok || now.Sub(time.UnixMilli(f.At)) > fresh) && !s.busy[w.key] && now.Sub(s.failed[w.key]) > retry {
				s.busy[w.key] = true
				go s.fetch(w, 1)
			}
			st.Loading = st.Loading || s.busy[w.key] && !ok
			st.add(State{Code: code, Type: w.kind, More: !ok || !f.Done, Loading: s.busy[w.key],
				Failed: !s.busy[w.key] && now.Sub(s.failed[w.key]) < retryMore})
			for _, t := range f.Items {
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
	return out, st
}

// add réunit les catalogues d'une même source et d'un même type (les 4 collections d'Internet Archive).
func (st *Status) add(x State) {
	for i, y := range st.Sources {
		if y.Code == x.Code && y.Type == x.Type {
			st.Sources[i] = State{Code: x.Code, Type: x.Type, More: x.More || y.More, Loading: x.Loading || y.Loading, Failed: x.Failed || y.Failed}
			return
		}
	}
	st.Sources = append(st.Sources, x)
}

// More demande la page suivante des catalogues des sources codes (parmi on), pour un type (movie, show ; vide : les
// deux). Rien pour une source lue en entier, ni pour un catalogue dont une page arrive déjà, ni avant sa première page.
// Rend vrai si une page est demandée.
func (s *Store) More(codes, on []string, kind, country, lang string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	asked := false
	for _, code := range codes {
		if !slices.Contains(on, code) {
			continue
		}
		for _, w := range s.wanted(code, country, lang) {
			f, ok := s.feeds[w.key]
			// Une page qui vient d'échouer est redemandée seulement sur demande (« Réessayer ») : la fenêtre ne la redemande
			// pas toute seule tant que l'état dit « échoué » (State.Failed).
			if kind != "" && w.kind != kind || !ok || f.Done || s.busy[w.key] {
				continue
			}
			s.busy[w.key] = true
			asked = true
			go s.fetch(w, f.Pages+1)
		}
	}
	if asked {
		s.rev++ // « chargement de la suite » se voit tout de suite
		go s.OnChange()
	}
	return asked
}

// fetch lit une page d'un catalogue et l'ajoute (la page 1 le remplace).
func (s *Store) fetch(w want, page int) {
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Minute)
	defer cancel()
	items, done, err := w.load(ctx, page)
	s.mu.Lock()
	delete(s.busy, w.key)
	if err != nil {
		s.failed[w.key] = time.Now()
		s.rev++
		s.mu.Unlock()
		if s.ctx.Err() == nil {
			s.log.Info("source ouverte injoignable", "catalogue", w.key, "page", page, "err", err)
		}
		s.OnChange()
		return
	}
	delete(s.failed, w.key)
	f := s.feeds[w.key]
	if page == 1 {
		f = feed{At: time.Now().UnixMilli()}
	} else if f.Pages != page-1 {
		s.mu.Unlock() // relu depuis le début entre-temps : cette page n'a plus sa place
		return
	}
	// Les listes triées par popularité bougent d'une page à l'autre : un titre déjà là n'est pas repris.
	have := map[string]bool{}
	for _, t := range f.Items {
		have[t.ID] = true
	}
	for _, t := range items {
		if !have[t.ID] {
			have[t.ID] = true
			t.Rank = len(f.Items)
			f.Items = append(f.Items, t)
		}
	}
	f.Pages, f.Done = page, done
	s.feeds[w.key] = f
	// Les catalogues d'une autre langue ou d'un autre pays ne servent plus : seuls les 40 plus récents restent.
	if len(s.feeds) > 40 {
		var oldest string
		for k, l := range s.feeds {
			if oldest == "" || l.At < s.feeds[oldest].At {
				oldest = k
			}
		}
		delete(s.feeds, oldest)
	}
	s.rev++
	s.save()
	s.mu.Unlock()
	s.OnChange()
}

// ---------------------------------------------------------------- services gratuits (TMDB)

// tmdbPage : une page des films ou des séries gratuits d'un service dans ce pays, les plus connus d'abord.
func (s *Store) tmdbPage(ctx context.Context, svc Service, region, lang, kind string, page int) ([]Title, bool, error) {
	path := map[string]string{"movie": "discover/movie", "show": "discover/tv"}[kind]
	var out []Title
	done := false
	for p := (page-1)*tmdbPages + 1; p <= page*tmdbPages && !done; p++ {
		q := url.Values{"language": {lang}, "watch_region": {region}, "with_watch_providers": {strconv.Itoa(svc.ID)},
			"with_watch_monetization_types": {"free|ads"}, "sort_by": {"popularity.desc"}, "include_adult": {"false"}, "page": {strconv.Itoa(p)}}
		var r struct {
			Results []tmdbTitle `json:"results"`
			Pages   int         `json:"total_pages"`
		}
		// Une page manquée au milieu ferait sauter des titres : la page entière sera redemandée.
		if err := s.TMDB(ctx, path, q, &r); err != nil {
			return nil, false, err
		}
		for _, t := range r.Results {
			if x, ok := fromTMDB(t, kind == "show", svc.Code); ok {
				out = append(out, x)
			}
		}
		done = p >= min(r.Pages, tmdbLast) || len(r.Results) == 0
	}
	if svc.Ads {
		// Plex loue aussi des films : « ce service + gratuit » ne lie pas les deux. Seul le détail du titre dit chez qui
		// il est gratuit (les chaînes publiques, elles, ne font rien payer).
		out = s.onlyFree(ctx, out, svc, region)
	}
	return out, done, nil
}

// ---------------------------------------------------------------- PeerTube

// notFilm : ce qui accompagne les films sur la chaîne (making of, bande-annonce, démonstration).
var notFilm = regexp.MustCompile(`(?i)making of|teaser|trailer|showcase|bande.annonce`)

type ptVideo struct {
	UUID      string `json:"uuid"`
	Name      string `json:"name"`
	Thumbnail string `json:"thumbnailPath"`
	Preview   string `json:"previewPath"`
	Duration  int    `json:"duration"`
	Live      bool   `json:"isLive"`
	Channel   struct {
		Name string `json:"name"`
	} `json:"channel"`
}

// peertubePage : une page des films de la chaîne du Blender Studio (son instance officielle), les plus récents d'abord.
// Les films du Blender Studio vont dans « Animation ».
func (s *Store) peertubePage(ctx context.Context, page int) ([]Title, bool, error) {
	start := (page - 1) * peertubeCount
	q := url.Values{"sort": {"-publishedAt"}, "count": {strconv.Itoa(peertubeCount)}, "start": {strconv.Itoa(start)}}
	var r struct {
		Total int       `json:"total"`
		Data  []ptVideo `json:"data"`
	}
	if err := s.get(ctx, peertubeSite+"/api/v1/video-channels/"+blenderFilms+"/videos?"+q.Encode(), &r); err != nil {
		return nil, false, err
	}
	return s.peertubeTitles(r.Data), start+len(r.Data) >= r.Total || len(r.Data) == 0, nil
}

// peertubeTitles garde les films (pas le direct, ni les bandes-annonces, ni ce qui dure moins de 2 minutes). L'année de
// publication sur le serveur n'est pas celle du film : elle n'est pas montrée.
func (s *Store) peertubeTitles(list []ptVideo) []Title {
	host := strings.TrimPrefix(strings.TrimPrefix(peertubeSite, "https://"), "http://")
	var out []Title
	for _, v := range list {
		name := strings.TrimSpace(v.Name)
		if v.UUID == "" || name == "" || v.Live || v.Duration < 120 || notFilm.MatchString(name) || unsafeWords.MatchString(name) {
			continue
		}
		t := Title{ID: "pt:" + v.UUID, Type: "movie", Title: name, Genres: []string{"animation"}, On: []string{PeerTube}, Wide: true, Host: host, Rank: len(out), Minutes: v.Duration / 60}
		if img := v.Preview; strings.HasPrefix(img, "/") {
			t.Image, t.HasImage = peertubeSite+img, true
		} else if img := v.Thumbnail; strings.HasPrefix(img, "/") {
			t.Image, t.HasImage = peertubeSite+img, true
		}
		out = append(out, t)
	}
	return out
}

// ---------------------------------------------------------------- Internet Archive

// Les collections tenues par Internet Archive, comme l'accueil du téléphone. Les dessins animés vont dans « Animation » ;
// le reste n'a pas de genre connu (« Domaine public » sur l'accueil).
var archiveCollections = []string{"feature_films", "classic_cartoons", "silent_films", "prelinger"}

// archiveScope : ces collections. Les films de « feature_films » seulement sous licence libre déclarée ; les autres sont
// du domaine public par nature (beaucoup n'ont pas le champ « licence » rempli).
func archiveScope(collection string) string {
	if collection == "feature_films" {
		return "collection:feature_films AND mediatype:movies AND (licenseurl:*publicdomain* OR licenseurl:*creativecommons*)"
	}
	return "collection:" + collection + " AND mediatype:movies"
}

func (s *Store) archiveCollection(ctx context.Context, collection string, page int) ([]Title, bool, error) {
	out, total, err := s.archiveSearch(ctx, archiveScope(collection), archiveRows, page)
	return out, page*archiveRows >= total, err
}

// archiveSearch : une page de résultats d'Internet Archive, les plus téléchargés d'abord, et leur nombre en tout.
func (s *Store) archiveSearch(ctx context.Context, q string, rows, page int) ([]Title, int, error) {
	address := archiveSite + "/advancedsearch.php?" + url.Values{"q": {q}, "fl[]": {"identifier", "title", "year", "collection"}, "sort[]": {"downloads desc"},
		"rows": {strconv.Itoa(rows)}, "page": {strconv.Itoa(page)}, "output": {"json"}}.Encode()
	var r struct {
		Response struct {
			Found int `json:"numFound"`
			Docs  []struct {
				ID         string          `json:"identifier"`
				Title      json.RawMessage `json:"title"`
				Year       json.RawMessage `json:"year"`
				Collection json.RawMessage `json:"collection"`
			} `json:"docs"`
		} `json:"response"`
	}
	if err := s.get(ctx, address, &r); err != nil {
		return nil, 0, err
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
		if slices.Contains(allTexts(d.Collection), "classic_cartoons") {
			t.Genres = []string{"animation"}
		}
		out = append(out, t)
	}
	if len(r.Response.Docs) == 0 { // plus rien : la fin, quel que soit le nombre annoncé
		return out, 0, nil
	}
	return out, r.Response.Found, nil
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,120}$`)

// firstText : un champ d'Internet Archive, tantôt texte, tantôt nombre, tantôt liste.
func firstText(raw json.RawMessage) string {
	if l := allTexts(raw); len(l) > 0 {
		return l[0]
	}
	return ""
}

func allTexts(raw json.RawMessage) []string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{s}
	}
	var l []string
	if json.Unmarshal(raw, &l) == nil {
		return l
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return []string{n.String()}
	}
	return nil
}

// ---------------------------------------------------------------- recherche tapée

// Found : ce qu'une recherche a trouvé directement chez les sources. Searched : celles qui ont répondu ; Failed : celles
// qui n'ont pas pu être jointes (leur part n'est que ce qui était déjà chargé).
type Found struct {
	Titles   []Title  `json:"titles"`
	Searched []string `json:"searched"`
	Failed   []string `json:"failed"`
}

// words : les mots d'une recherche, sans ce qui a un sens pour les moteurs de recherche des sources.
var notWord = regexp.MustCompile(`[^\p{L}\p{N}'’]+`)

// Search cherche q directement chez les sources on qui savent chercher : Internet Archive (ses collections tenues),
// PeerTube (la chaîne du Blender Studio) et les services gratuits par la recherche de TMDB. TMDB ne cherche pas dans le
// catalogue d'un service : un titre trouvé n'est attribué qu'aux services où son détail le dit gratuit dans ce pays,
// sinon il n'est pas montré.
func (s *Store) Search(ctx context.Context, q string, on []string, country, lang string) Found {
	q = strings.TrimSpace(notWord.ReplaceAllString(q, " "))
	res := Found{Titles: []Title{}, Searched: []string{}, Failed: []string{}}
	if len([]rune(q)) < 2 {
		return res
	}
	var services []Service
	for _, svc := range Services {
		if slices.Contains(on, svc.Code) && Region(svc.Code, country) != "" && s.TMDB != nil {
			services = append(services, svc)
		}
	}
	type part struct {
		codes  []string
		titles []Title
		err    error
	}
	var jobs []func() part
	if slices.Contains(on, Archive) {
		jobs = append(jobs, func() part {
			scope := make([]string, len(archiveCollections))
			for i, c := range archiveCollections {
				scope[i] = "(" + archiveScope(c) + ")"
			}
			l, _, err := s.archiveSearch(ctx, "title:("+q+") AND ("+strings.Join(scope, " OR ")+")", 100, 1)
			return part{[]string{Archive}, l, err}
		})
	}
	if slices.Contains(on, PeerTube) {
		jobs = append(jobs, func() part {
			var r struct {
				Data []ptVideo `json:"data"`
			}
			v := url.Values{"search": {q}, "count": {"100"}, "searchTarget": {"local"}}
			err := s.get(ctx, peertubeSite+"/api/v1/search/videos?"+v.Encode(), &r)
			var keep []ptVideo
			for _, x := range r.Data {
				if x.Channel.Name == blenderFilms {
					keep = append(keep, x)
				}
			}
			return part{[]string{PeerTube}, s.peertubeTitles(keep), err}
		})
	}
	if len(services) > 0 {
		jobs = append(jobs, func() part {
			codes := make([]string, len(services))
			for i, svc := range services {
				codes[i] = svc.Code
			}
			l, err := s.tmdbSearch(ctx, q, services, Region(services[0].Code, country), lang)
			return part{codes, l, err}
		})
	}
	parts := make([]part, len(jobs))
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Add(1)
		go func() { defer wg.Done(); parts[i] = job() }()
	}
	wg.Wait()
	at := map[string]int{}
	for _, p := range parts {
		if p.err != nil {
			res.Failed = append(res.Failed, p.codes...)
			continue
		}
		res.Searched = append(res.Searched, p.codes...)
		for _, t := range p.titles {
			if i, dup := at[t.ID]; dup {
				for _, c := range t.On {
					if !slices.Contains(res.Titles[i].On, c) {
						res.Titles[i].On = append(res.Titles[i].On, c)
					}
				}
				continue
			}
			at[t.ID] = len(res.Titles)
			res.Titles = append(res.Titles, t)
		}
	}
	s.mu.Lock()
	for _, t := range res.Titles {
		s.keep(t)
	}
	if len(res.Titles) > 0 {
		s.save()
	}
	s.mu.Unlock()
	return res
}

// tmdbSearch : les films et séries de TMDB qui répondent à q, gardés seulement là où TMDB les dit gratuits (gratuit, ou
// gratuit avec pub) chez un des services, dans ce pays (le même pour tous : celui de ce PC).
func (s *Store) tmdbSearch(ctx context.Context, q string, services []Service, region, lang string) ([]Title, error) {
	var r struct {
		Results []struct {
			tmdbTitle
			Media string `json:"media_type"`
		} `json:"results"`
	}
	if err := s.TMDB(ctx, "search/multi", url.Values{"query": {q}, "language": {lang}, "include_adult": {"false"}, "page": {"1"}}, &r); err != nil {
		return nil, err
	}
	var found []Title
	for _, x := range r.Results {
		if x.Media != "movie" && x.Media != "tv" {
			continue
		}
		if t, ok := fromTMDB(x.tmdbTitle, x.Media == "tv", ""); ok {
			found = append(found, t)
		}
	}
	keep := make([][]string, len(found))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i, t := range found {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			var p struct {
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
			if s.TMDB(ctx, fmt.Sprintf("%s/%d/watch/providers", kind, t.TMDB), url.Values{}, &p) != nil {
				return // inconnu : pas attribué
			}
			c := p.Results[region]
			for _, svc := range services {
				for _, x := range append(c.Free, c.Ads...) {
					if x.ID == svc.ID && !slices.Contains(keep[i], svc.Code) {
						keep[i] = append(keep[i], svc.Code)
					}
				}
			}
		}()
	}
	wg.Wait()
	var out []Title
	for i, t := range found {
		if len(keep[i]) > 0 {
			t.On, t.Rank = keep[i], len(out)
			out = append(out, t)
		}
	}
	return out, nil
}

// keep garde un titre trouvé par une recherche (pour le lancer, l'ouvrir chez son service, montrer son image). À appeler
// avec le verrou.
func (s *Store) keep(t Title) {
	if _, ok := s.found[t.ID]; !ok {
		s.order = append(s.order, t.ID)
	}
	s.found[t.ID] = t
	for len(s.order) > keepFound {
		delete(s.found, s.order[0])
		s.order = s.order[1:]
	}
}

func (s *Store) foundList() []Title {
	out := make([]Title, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.found[id])
	}
	return out
}
