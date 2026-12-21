package titles

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// faux TMDB : quelques titres, et le compte des demandes.
func fake(t *testing.T) (*Store, *atomic.Int64, *atomic.Bool) {
	t.Helper()
	calls, down := &atomic.Int64{}, &atomic.Bool{}
	movies := []map[string]any{
		{"id": 872585, "title": "Oppenheimer", "original_title": "Oppenheimer", "release_date": "2023-07-19", "poster_path": "/oppenheimer.jpg", "genre_ids": []int{18, 36}},
		{"id": 1, "title": "Vacances", "original_title": "Vacances", "release_date": "2019-01-01"},
		{"id": 2, "title": "Simple comme Sylvain", "original_title": "Simple comme Sylvain", "release_date": "2023-09-20"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if down.Load() {
			w.WriteHeader(503)
			return
		}
		q := r.URL.Query()
		var out any
		switch {
		case strings.HasPrefix(r.URL.Path, "/t/p/"):
			_, _ = w.Write([]byte("image"))
			return
		case r.URL.Path == "/3/search/movie":
			var l []any
			for _, m := range movies {
				hit := strings.Contains(strings.ToLower(m["title"].(string)), strings.ToLower(strings.Fields(q.Get("query"))[0])) || q.Get("query") == "The Nature of Love" && m["id"] == 2
				if y := q.Get("year"); hit && (y == "" || strings.HasPrefix(m["release_date"].(string), y)) {
					l = append(l, m)
				}
			}
			out = map[string]any{"results": l}
		case r.URL.Path == "/3/search/tv":
			out = map[string]any{"results": []any{map[string]any{"id": 70523, "name": "Dark", "original_name": "Dark", "first_air_date": "2017-12-01"}}}
		case r.URL.Path == "/3/movie/872585":
			out = json.RawMessage(`{"id":872585,"title":"Oppenheimer","release_date":"2023-07-19","runtime":181,"overview":"Un physicien.","genres":[{"id":18}],
				"images":{"logos":[{"file_path":"/logo_en.png","iso_639_1":"en"},{"file_path":"/logo_fr.svg","iso_639_1":"fr"}],"backdrops":[{"file_path":"/ecrit.jpg","iso_639_1":"fr"},{"file_path":"/fond.jpg","iso_639_1":null}]},
				"credits":{"cast":[{"name":"Cillian Murphy","character":"J. Robert Oppenheimer","profile_path":"/cm.jpg"}],"crew":[{"name":"Christopher Nolan","job":"Director"}]},
				"release_dates":{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"R"}]},{"iso_3166_1":"FR","release_dates":[{"certification":""},{"certification":"12"}]}]}}`)
		case r.URL.Path == "/3/tv/70523/season/1":
			out = json.RawMessage(`{"episodes":[{"episode_number":1,"name":"Secrets","runtime":52,"still_path":"/s1.jpg"}]}`)
		default:
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	s := New(t.TempDir(), slog.New(slog.DiscardHandler))
	s.base, s.img = srv.URL, srv.URL
	t.Cleanup(s.Close)
	return s, calls, down
}

func wait(t *testing.T, s *Store, n int) Page {
	t.Helper()
	for range 200 {
		if p := s.Since("fr", 0); len(p.Titles) >= n && !p.Pending {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("titres jamais arrivés")
	return Page{}
}

func want(s *Store, files ...string) []Guess {
	var l []Guess
	for _, f := range files {
		l = append(l, Parse(f))
	}
	s.Want("fr", l)
	return l
}

func TestIdentification(t *testing.T) {
	s, calls, _ := fake(t)
	files := []string{"Oppenheimer.2023.MULTi.2160p.mkv", "The.Nature.of.Love.2023.FRENCH.1080p.mkv", "Vacances 2019 à la mer.mp4", "Dark/Saison 1/S01E01.mkv", "Oppenheimer 1950.mkv"}
	l := want(s, files...)
	p := wait(t, s, len(files))
	for i, id := range []int{872585, 2, 0, 70523, 0} {
		if m := p.Titles[l[i].Key]; m.ID != id {
			t.Errorf("%s : %+v", files[i], m)
		}
	}
	n := calls.Load()
	want(s, files...)
	if s.Close(); calls.Load() != n {
		t.Error("titres redemandés")
	}
	// Gardés d'une fois sur l'autre.
	again := New(s.dir, s.log)
	if p := again.Since("fr", 0); p.Titles[l[0].Key].Poster != "oppenheimer.jpg" || len(p.Titles) != len(files) {
		t.Error(p)
	}
	if p := again.Since("fr", p.Seq+99); len(p.Titles) != 0 {
		t.Error("tout est relu :", p)
	}
}

func TestFicheEtSaison(t *testing.T) {
	s, calls, down := fake(t)
	ctx := context.Background()
	d, err := s.Detail(ctx, "fr", false, 872585)
	if err != nil || d.Runtime != 181 || d.Age != "12" || d.Logo != "logo_en.png" || d.Backdrop != "fond.jpg" || len(d.Cast) != 2 || d.Cast[0].Job != "director" {
		t.Errorf("%+v %v", d, err)
	}
	e, err := s.Season(ctx, "fr", 70523, 1)
	if err != nil || len(e) != 1 || e[0].Name != "Secrets" {
		t.Error(e, err)
	}
	n := calls.Load()
	down.Store(true)
	if d, err = s.Detail(ctx, "fr", false, 872585); err != nil || d.Title != "Oppenheimer" || calls.Load() != n {
		t.Error("fiche pas gardée", err)
	}
}

func TestCorrection(t *testing.T) {
	s, _, _ := fake(t)
	g := want(s, "Vacances.mp4")[0]
	if p := wait(t, s, 1); p.Titles[g.Key].ID != 1 {
		t.Fatal(p)
	}
	if err := s.Fix(context.Background(), "fr", g.Key, false, 0); err != nil {
		t.Fatal(err)
	}
	want(s, "Vacances.mp4")
	if p := wait(t, s, 1); p.Titles[g.Key].ID != 0 {
		t.Error("correction oubliée", p)
	}
	if err := s.Fix(context.Background(), "fr", g.Key, false, 872585); err != nil || s.Since("fr", 0).Titles[g.Key].Title != "Oppenheimer" {
		t.Error(err)
	}
}

func TestSansInternet(t *testing.T) {
	s, _, down := fake(t)
	down.Store(true)
	want(s, "Oppenheimer.2023.1080p.mkv")
	for range 200 {
		if s.Since("fr", 0).Offline {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p := s.Since("fr", 0); !p.Offline || p.Pending || len(p.Titles) != 0 {
		t.Error(p)
	}
}

func TestAffichesCoupees(t *testing.T) {
	s, calls, _ := fake(t)
	s.Enabled = func() bool { return false }
	want(s, "Oppenheimer.2023.1080p.mkv")
	_, e1 := s.Detail(context.Background(), "fr", false, 872585)
	_, e2 := s.Search(context.Background(), "fr", "x", false)
	_, e3 := s.Image(context.Background(), "w342", "oppenheimer.jpg")
	if calls.Load() != 0 || e1 == nil || e2 == nil || e3 == nil {
		t.Error("une demande est partie", calls.Load())
	}
}

func TestImages(t *testing.T) {
	s, calls, _ := fake(t)
	ctx := context.Background()
	f, err := s.Image(ctx, "w342", "oppenheimer.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "image" {
		t.Error(string(b))
	}
	_, _ = s.Image(ctx, "w342", "oppenheimer.jpg")
	if calls.Load() != 1 {
		t.Error("image redemandée")
	}
	for _, c := range [][2]string{{"original", "oppenheimer.jpg"}, {"w342", "../../titres.json"}, {"w342", "..%2Fsecret.jpg"}, {"w342", "dessin.svg"}} {
		if _, err := s.Image(ctx, c[0], c[1]); err == nil {
			t.Error("accepté :", c)
		}
	}
}

func TestHorsLigne(t *testing.T) {
	s, calls, down := fake(t)
	all := want(s, "Oppenheimer.2023.1080p.mkv", "Dark.S01E01.mkv")
	wait(t, s, 2)
	idle := func() {
		t.Helper()
		for range 500 {
			s.mu.Lock()
			on := s.syncing
			s.mu.Unlock()
			if !on {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("jamais fini")
	}
	s.Sync("fr", all)
	idle()
	// Tout est là sans que personne n'ait ouvert une fiche.
	down.Store(true)
	n, ctx := calls.Load(), context.Background()
	if _, err := s.Detail(ctx, "fr", false, 872585); err != nil {
		t.Error(err)
	}
	if e, err := s.Season(ctx, "fr", 70523, 1); err != nil || len(e) != 1 {
		t.Error(e, err)
	}
	if calls.Load() != n {
		t.Error("la fiche n'était pas gardée")
	}
	// Le film part, puis la série : leurs données aussi, pas celles des autres.
	s.mu.Lock()
	s.owned = map[string][]Guess{all[1].Key: all[1:]}
	left := s.forget()
	s.mu.Unlock()
	s.clean("fr", left, 0)
	if p := s.Since("fr", 0); len(p.Titles) != 1 || p.Titles[all[1].Key].ID != 70523 {
		t.Error(p.Titles)
	}
	if _, err := os.Stat(s.file("movie-872585.json")); err == nil {
		t.Error("fiche du film parti encore là")
	}
	if _, err := os.Stat(s.file("tv-70523-1.json")); err != nil {
		t.Error("saison effacée à tort")
	}
}
