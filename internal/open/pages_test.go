package open

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakes : de faux serveurs d'Internet Archive, de PeerTube et de TMDB, qui comptent ce qu'on leur demande.
type fakes struct {
	mu      sync.Mutex
	tmdb    map[string][]int // chemin → pages demandées
	ptStart []int
}

func (f *fakes) servers(t *testing.T, s *Store) {
	// Internet Archive : 60 films, 30 dessins animés, 10 films muets, rien chez Prelinger.
	sizes := map[string]int{"feature_films": 60, "classic_cartoons": 30, "silent_films": 10, "prelinger": 0}
	ia := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		rows, _ := strconv.Atoi(q.Get("rows"))
		page, _ := strconv.Atoi(q.Get("page"))
		type doc struct {
			ID         string `json:"identifier"`
			Title      any    `json:"title"`
			Year       any    `json:"year"`
			Collection any    `json:"collection"`
		}
		var all []doc
		if strings.HasPrefix(q.Get("q"), "title:(") {
			if !strings.Contains(q.Get("q"), "night") || !strings.Contains(q.Get("q"), "collection:classic_cartoons") {
				t.Errorf("recherche : %s", q.Get("q"))
			}
			all = []doc{{"nosferatu", "Night of Nosferatu", "1922", []string{"silent_films"}}, {"felix", []string{"Felix at Night"}, 1925, []string{"classic_cartoons", "animationandcartoons"}}}
		} else {
			for c, n := range sizes {
				if strings.HasPrefix(q.Get("q"), "collection:"+c+" ") {
					for i := range n {
						all = append(all, doc{fmt.Sprintf("%s-%d", c, i), fmt.Sprintf("%s %d", c, i), "1930", c})
					}
				}
			}
		}
		from := min((page-1)*rows, len(all))
		docs := all[from:min(from+rows, len(all))]
		if docs == nil {
			docs = []doc{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{"numFound": len(all), "docs": docs}})
	}))
	// PeerTube : 150 vidéos sur la chaîne des films, et une recherche qui trouve aussi une vidéo d'une autre chaîne.
	pt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		video := func(i int, channel string) map[string]any {
			return map[string]any{"uuid": fmt.Sprintf("u%d", i), "name": fmt.Sprintf("Film %d", i), "duration": 600, "thumbnailPath": "/t.jpg", "channel": map[string]string{"name": channel}}
		}
		var data []map[string]any
		total := 0
		switch r.URL.Path {
		case "/api/v1/video-channels/" + blenderFilms + "/videos":
			start, _ := strconv.Atoi(q.Get("start"))
			count, _ := strconv.Atoi(q.Get("count"))
			f.mu.Lock()
			f.ptStart = append(f.ptStart, start)
			f.mu.Unlock()
			total = 150
			for i := start; i < min(start+count, total); i++ {
				data = append(data, video(i, blenderFilms))
			}
		case "/api/v1/search/videos":
			if q.Get("search") != "night" || q.Get("searchTarget") != "local" {
				t.Errorf("recherche PeerTube : %v", q)
			}
			data = []map[string]any{video(7, blenderFilms), video(900, "tutoriels")}
			total = 2
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total": total, "data": data})
	}))
	// TMDB : Arte a 12 pages de films (240), une page de séries ; la recherche trouve un film gratuit chez Arte, un film
	// seulement à louer, une personne.
	tm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		f.mu.Lock()
		f.tmdb[r.URL.Path] = append(f.tmdb[r.URL.Path], page)
		f.mu.Unlock()
		res := map[string]any{"results": []any{}, "total_pages": 1}
		switch r.URL.Path {
		case "/discover/movie":
			if q.Get("with_watch_providers") != "234" || q.Get("watch_region") != "FR" {
				t.Errorf("demande : %v", q)
			}
			var l []any
			for i := range 20 {
				l = append(l, map[string]any{"id": page*100 + i, "title": fmt.Sprintf("Film %d-%d", page, i), "poster_path": "/p.jpg"})
			}
			if page == 6 { // la popularité a bougé : un titre de la première page revient dans la deuxième
				l[0] = map[string]any{"id": 100, "title": "Film 1-0", "poster_path": "/p.jpg"}
			}
			res = map[string]any{"results": l, "total_pages": 12}
		case "/discover/tv":
			res = map[string]any{"results": []any{map[string]any{"id": 5, "name": "Série", "poster_path": "/s.jpg"}}, "total_pages": 1}
		case "/search/multi":
			if q.Get("query") != "night" {
				t.Errorf("recherche TMDB : %v", q)
			}
			res = map[string]any{"results": []any{
				map[string]any{"media_type": "movie", "id": 77, "title": "Night on Earth", "poster_path": "/n.jpg", "release_date": "1991-12-12"},
				map[string]any{"media_type": "movie", "id": 78, "title": "Night to rent", "poster_path": "/r.jpg"},
				map[string]any{"media_type": "person", "id": 79, "name": "Night Person"},
			}}
		case "/movie/77/watch/providers":
			res = map[string]any{"results": map[string]any{"FR": map[string]any{"free": []any{map[string]any{"provider_id": 234}}}}}
		case "/movie/78/watch/providers":
			res = map[string]any{"results": map[string]any{"FR": map[string]any{"rent": []any{map[string]any{"provider_id": 234}}}}}
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	t.Cleanup(func() { ia.Close(); pt.Close(); tm.Close() })
	oldIA, oldPT := archiveSite, peertubeSite
	archiveSite, peertubeSite = ia.URL, pt.URL
	t.Cleanup(func() { archiveSite, peertubeSite = oldIA, oldPT })
	s.TMDB = func(ctx context.Context, path string, q url.Values, out any) error {
		var v any
		if err := s.get(ctx, tm.URL+"/"+path+"?"+q.Encode(), &v); err != nil {
			return err
		}
		b, _ := json.Marshal(v)
		return json.Unmarshal(b, out)
	}
}

// Chaque source se lit page par page : environ 100 titres par source et par type, puis la page suivante à la demande,
// jusqu'à la fin de la source ; une source finie ne demande plus rien.
func TestPages(t *testing.T) {
	s := New(t.TempDir(), slog.New(slog.DiscardHandler))
	f := &fakes{tmdb: map[string][]int{}}
	f.servers(t, s)
	changed := make(chan bool, 100)
	s.OnChange = func() { changed <- true }
	on := []string{Archive, PeerTube, Arte}
	settle := func(what string) ([]Title, Status) {
		deadline := time.After(5 * time.Second)
		for {
			l, st := s.Titles(on, "FR", "fr-FR")
			busy := st.Loading
			for _, x := range st.Sources {
				busy = busy || x.Loading
			}
			if !busy {
				return l, st
			}
			select {
			case <-changed:
			case <-deadline:
				t.Fatal(what, ": pages pas arrivées")
			}
		}
	}
	count := func(l []Title, code, kind string) int {
		n := 0
		for _, x := range l {
			if slices.Contains(x.On, code) && x.Type == kind {
				n++
			}
		}
		return n
	}
	state := func(st Status, code, kind string) State {
		for _, x := range st.Sources {
			if x.Code == code && x.Type == kind {
				return x
			}
		}
		t.Fatal("pas d'état pour", code, kind)
		return State{}
	}
	s.Titles(on, "FR", "fr-FR")
	l, st := settle("première page")
	if n := count(l, Archive, "movie"); n != 25+25+10 {
		t.Error("Internet Archive, première page :", n)
	}
	if n := count(l, PeerTube, "movie"); n != 100 {
		t.Error("PeerTube, première page :", n)
	}
	if n := count(l, Arte, "movie"); n != 100 {
		t.Error("Arte, première page :", n)
	}
	if !state(st, Archive, "movie").More || !state(st, PeerTube, "movie").More || !state(st, Arte, "movie").More || state(st, Arte, "show").More {
		t.Errorf("états après la première page : %+v", st.Sources)
	}
	// Les dessins animés vont dans « Animation ».
	for _, x := range l {
		if strings.HasPrefix(x.ID, "ia:") && strings.HasPrefix(x.ID, "ia:classic_cartoons") != slices.Contains(x.Genres, "animation") {
			t.Error("genre", x)
		}
	}
	if s.More([]string{Arte}, on, "show", "FR", "fr-FR") {
		t.Error("les séries d'Arte sont finies : rien à demander")
	}
	if s.More([]string{Archive}, []string{PeerTube}, "", "FR", "fr-FR") {
		t.Error("une source qui n'est pas ajoutée ne se lit pas")
	}
	// Page suivante, jusqu'au bout.
	want := map[int][3]int{2: {50 + 30 + 10, 150, 199}, 3: {60 + 30 + 10, 150, 239}}
	for page := 2; ; page++ {
		if !s.More(on, on, "", "FR", "fr-FR") {
			break
		}
		if page > 10 {
			t.Fatal("ne s'arrête pas")
		}
		l, st = settle(fmt.Sprint("page ", page))
		if w, ok := want[page]; ok {
			if got := [3]int{count(l, Archive, "movie"), count(l, PeerTube, "movie"), count(l, Arte, "movie")}; got != w {
				t.Errorf("page %d : %v au lieu de %v", page, got, w)
			}
		}
	}
	if n := count(l, Arte, "movie"); n != 239 {
		t.Error("Arte en entier :", n)
	}
	for _, x := range st.Sources {
		if x.More || x.Failed {
			t.Error("fini, mais :", x)
		}
	}
	f.mu.Lock()
	if got := slices.Sorted(slices.Values(f.tmdb["/discover/movie"])); !slices.Equal(got, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}) {
		t.Error("pages TMDB demandées :", got)
	}
	if !slices.Equal(f.ptStart, []int{0, 100}) {
		t.Error("pages PeerTube demandées :", f.ptStart)
	}
	f.mu.Unlock()
	// Places : chaque catalogue garde son ordre, sans trou ni doublon.
	ranks := map[string][]int{}
	for _, x := range l {
		ranks[x.On[0]+x.Type] = append(ranks[x.On[0]+x.Type], x.Rank)
	}
	if r := slices.Sorted(slices.Values(ranks[Arte+"movie"])); r[0] != 0 || r[len(r)-1] != len(r)-1 || len(slices.Compact(r)) != len(r) {
		t.Error("places chez Arte", r[:5], len(r))
	}
	// Gardé sur le disque avec ses pages : relancé, rien n'est redemandé et la fin est connue.
	s2 := New(s.dir, slog.New(slog.DiscardHandler))
	s2.TMDB = s.TMDB
	if l2, st2 := s2.Titles(on, "FR", "fr-FR"); len(l2) != len(l) || st2.Loading || s2.More(on, on, "", "FR", "fr-FR") {
		t.Error("pages pas gardées", len(l2), len(l), st2)
	}
}

// La recherche tapée interroge les sources directement. Un titre de TMDB n'est attribué qu'au service où il est gratuit ;
// sinon il n'est pas montré. Ce qui est trouvé se retrouve ensuite (lecture, page chez le service).
func TestRecherche(t *testing.T) {
	s := New(t.TempDir(), slog.New(slog.DiscardHandler))
	f := &fakes{tmdb: map[string][]int{}}
	f.servers(t, s)
	r := s.Search(context.Background(), "  night ", []string{Archive, PeerTube, Arte, Plex}, "FR", "fr-FR")
	ids := []string{}
	for _, x := range r.Titles {
		ids = append(ids, x.ID+"@"+strings.Join(x.On, "+"))
	}
	if got := strings.Join(ids, " "); got != "ia:nosferatu@ARCHIVE ia:felix@ARCHIVE pt:u7@PEERTUBE fs:m77@ARTE" {
		t.Error("trouvés :", got)
	}
	if !slices.Equal(r.Searched, []string{Archive, PeerTube, Arte, Plex}) || len(r.Failed) != 0 {
		t.Error("cherché chez", r.Searched, r.Failed)
	}
	if x, ok := s.Find("ia:felix"); !ok || x.Year != 1925 || !slices.Contains(x.Genres, "animation") {
		t.Error("retrouvé :", x, ok)
	}
	if u, err := s.Page(context.Background(), "fs:m77", Arte, "fr"); err != nil || !strings.HasPrefix(u, "https://www.arte.tv/fr/search/?q=") {
		t.Error(u, err)
	}
	// Gardé sur le disque : une carte de « Reprendre » retrouve son image après un redémarrage.
	if _, ok := New(s.dir, slog.New(slog.DiscardHandler)).Find("pt:u7"); !ok {
		t.Error("trouvé pas gardé")
	}
	// Une source injoignable est dite, les autres répondent.
	peertubeSite = "http://127.0.0.1:1"
	r = s.Search(context.Background(), "night", []string{Archive, PeerTube}, "FR", "fr-FR")
	if !slices.Equal(r.Failed, []string{PeerTube}) || !slices.Equal(r.Searched, []string{Archive}) || len(r.Titles) != 2 {
		t.Error("injoignable :", r.Searched, r.Failed, len(r.Titles))
	}
	if r := s.Search(context.Background(), "*", []string{Archive}, "FR", "fr-FR"); len(r.Titles) != 0 || len(r.Searched) != 0 {
		t.Error("rien à chercher", r)
	}
}
