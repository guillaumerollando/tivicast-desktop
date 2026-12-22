package open

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAdresses(t *testing.T) {
	if s := Slug("The Man from Earth"); s != "the-man-from-earth" {
		t.Error(s)
	}
	if s := Slug("Amélie & l'été"); s != "amelie-and-lete" {
		t.Error(s)
	}
	if s := ShortName("Flow, le chat qui n'avait plus peur de l'eau", "Flow"); s != "Flow" {
		t.Error(s)
	}
	if s := ShortName("Scarface", "Scarface"); s != "Scarface" {
		t.Error(s)
	}
	if Region(Arte, "FR") != "FR" || Region(ARD, "FR") != "" || Region(Plex, "US") != "US" {
		t.Error("pays des services")
	}
	got := strings.Join(Available("FR", true), ",")
	if got != "PEERTUBE,ARCHIVE,ARTE,PLEX" {
		t.Error("en France :", got)
	}
	if got := strings.Join(Available("DE", false), ","); got != "PEERTUBE,ARCHIVE" {
		t.Error("sans TMDB :", got)
	}
	if !Known(Free) || !Known(ZDF) || Known("NETFLIX") {
		t.Error("sources connues")
	}
}

// Le catalogue d'un service : films et séries de TMDB, avec leurs genres ; un titre présent chez deux services n'est
// montré qu'une fois, avec les deux endroits.
func TestCatalogue(t *testing.T) {
	s := New(t.TempDir(), slog.New(slog.DiscardHandler))
	Genre = func(id int) string { return map[int]string{37: "western", 18: "drama"}[id] }
	var mu sync.Mutex
	asked := map[string]int{}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(asked) }
	s.TMDB = func(_ context.Context, path string, q url.Values, out any) error {
		mu.Lock()
		asked[path+"|"+q.Get("with_watch_providers")]++
		mu.Unlock()
		res := `{"results":[],"total_pages":1}`
		switch {
		case path == "discover/movie" && q.Get("with_watch_providers") == "234":
			if q.Get("with_watch_monetization_types") != "free|ads" || q.Get("watch_region") != "FR" {
				t.Errorf("demande : %v", q)
			}
			res = `{"results":[{"id":1,"title":"Il était une fois dans l'Ouest","release_date":"1968-12-21","poster_path":"/a.jpg","genre_ids":[37,18],"vote_average":8.1},
				{"id":2,"title":"Sans affiche","poster_path":""}],"total_pages":1}`
		case path == "discover/tv" && q.Get("with_watch_providers") == "234":
			res = `{"results":[{"id":9,"name":"Occupied","first_air_date":"2015-10-05","poster_path":"/o.jpg","genre_ids":[18]}],"total_pages":1}`
		case path == "discover/movie" && q.Get("with_watch_providers") == "538":
			res = `{"results":[{"id":1,"title":"Il était une fois dans l'Ouest","poster_path":"/a.jpg"},{"id":3,"title":"À louer","poster_path":"/b.jpg"}],"total_pages":1}`
		case path == "movie/1/watch/providers":
			res = `{"results":{"FR":{"ads":[{"provider_id":538}]}}}`
		case path == "movie/3/watch/providers":
			res = `{"results":{"FR":{"rent":[{"provider_id":538}]}}}`
		case path == "movie/1":
			res = `{"title":"Once Upon a Time in the West"}`
		case path == "watch/providers/movie" && q.Get("watch_region") == "FR":
			res = `{"results":[{"provider_id":234,"logo_path":"/arte.jpg"},{"provider_id":538,"logo_path":"/plex.jpg"},{"provider_id":8,"logo_path":"/n.jpg"}]}`
		}
		return json.Unmarshal([]byte(res), out)
	}
	changed := make(chan bool, 10)
	s.OnChange = func() { changed <- true }
	if l, st := s.Titles([]string{Arte, Plex}, "FR", "fr-FR"); len(l) != 0 || !st.Loading {
		t.Fatal("rien avant les catalogues", l, st)
	}
	for range 4 { // films et séries de chacun
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			t.Fatal("catalogues pas arrivés")
		}
	}
	l, st := s.Titles([]string{Arte, Plex}, "FR", "fr-FR")
	if st.Loading || len(l) != 2 {
		t.Fatalf("%d titres : %+v", len(l), l)
	}
	for _, x := range st.Sources {
		if x.More || x.Loading || x.Failed {
			t.Error("une seule page chez TMDB : rien de plus", x)
		}
	}
	if l[0].ID != "fs:m1" || strings.Join(l[0].On, ",") != "ARTE,PLEX" || l[0].Year != 1968 || strings.Join(l[0].Genres, ",") != "western,drama" || l[0].Poster != "a.jpg" {
		t.Errorf("film : %+v", l[0])
	}
	if l[1].ID != "fs:s9" || l[1].Type != "show" {
		t.Errorf("série : %+v", l[1])
	}
	// Gardé : pas redemandé avant 24 h, même après un nouveau lancement.
	n := count()
	s2 := New(s.dir, slog.New(slog.DiscardHandler))
	s2.TMDB = s.TMDB
	if l, st := s2.Titles([]string{Arte}, "FR", "fr-FR"); len(l) != 2 || st.Loading || count() != n {
		t.Error("catalogue pas gardé", len(l), st)
	}
	u, err := s.Page(context.Background(), "fs:m1", Arte, "fr")
	if err != nil || u != "https://www.arte.tv/fr/search/?q=Il+%C3%A9tait+une+fois+dans+l%27Ouest" {
		t.Error(u, err)
	}
	if u, _ := s.Page(context.Background(), "fs:s9", ZDF, "de"); u != "https://www.zdf.de/suche?q=Occupied" {
		t.Error(u)
	}
	if _, err := s.Page(context.Background(), "fs:m1", PeerTube, "fr"); err == nil {
		t.Error("PeerTube n'a pas de page de titre")
	}
	// Logos des services (repère sur les affiches) : demandés une fois par pays, puis gardés.
	if p := s.Logo(Arte, "FR"); p != "" {
		t.Error("logo avant TMDB", p)
	}
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("logos pas arrivés")
	}
	if s.Logo(Arte, "FR") != "/arte.jpg" || s.Logo(Plex, "FR") != "/plex.jpg" || s.Logo(PeerTube, "FR") != "" {
		t.Error("logos", s.Logo(Arte, "FR"), s.Logo(Plex, "FR"))
	}
	n = count()
	s3 := New(s.dir, slog.New(slog.DiscardHandler))
	s3.TMDB = s.TMDB
	if s3.Logo(Arte, "FR") != "/arte.jpg" || count() != n {
		t.Error("logos pas gardés")
	}
}
