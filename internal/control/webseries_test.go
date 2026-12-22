package control

import (
	"encoding/json"
	"net/url"
	"strconv"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/history"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

// Une page d'épisode d'Arte (titre, JSON-LD, liens de la saison) : la série, la saison, l'épisode et les six épisodes.
func TestSerieArte(t *testing.T) {
	page := "https://www.arte.tv/fr/videos/132077-002-A/blood-saison-1-2-6/"
	m := PageMeta{OG: "Blood - Saison 1 (2/6) - Regarder la série | ARTE", LD: []LDVideo{{Name: "Blood - Saison 1 (2/6)", Series: "Blood - Saison 1 (2/6)"}}}
	for i, s := range []string{"1-6", "2-6", "3-6", "4-6", "5-6", "6-6"} {
		m.Links = append(m.Links, PageLink{URL: "https://www.arte.tv/fr/videos/132077-00" + string(rune('1'+i)) + "-A/blood-saison-1-" + s + "/", Text: "Blood - Saison 1"})
	}
	m.Links = append(m.Links, PageLink{URL: "https://www.arte.tv/fr/videos/125634-001-A/save-me-saison-1-1-6/", Text: "Save me"},
		PageLink{URL: "https://evil.example/fr/videos/132077-001-A/blood-saison-1-1-6/", Text: "Blood"})
	w := webSeries(page, "Blood - Saison 1 (2/6) - Regarder la série | ARTE", m)
	if w.Series != "Blood" || w.Season != 1 || w.Episode != 2 || w.Title != "Blood – Saison 1 (2/6)" {
		t.Fatalf("%+v", w)
	}
	if len(w.Eps) != 6 {
		t.Fatal(w.Eps)
	}
	for _, e := range w.Eps {
		if e.Season != 1 || e.Episode < 1 || e.Episode > 6 {
			t.Fatal(e)
		}
	}
	if seriesKey(page) != seriesKey("https://www.arte.tv/fr/videos/132077-005-A/blood-saison-1-5-6/") {
		t.Fatal("clé", seriesKey(page))
	}
	if e := findEp("https://www.arte.tv/fr/videos/132077-006-A/blood-saison-1-6-6/"); e == nil || e.number != 6 || e.next != "" {
		t.Fatal(e)
	}
	if e := findEp(page); e == nil || e.next != "https://www.arte.tv/fr/videos/132077-003-A/blood-saison-1-3-6/" {
		t.Fatal(e)
	}
}

// Les autres formes : « S01E03 », « Épisode 8 », un numéro dans l'adresse ; un film n'est pas une série.
func TestSerieTitres(t *testing.T) {
	for _, c := range []struct {
		page, title, series string
		season, ep          int
	}{
		{"https://site.example/watch/a8Kz93", "Dark S01E03 | Site", "Dark", 1, 3},
		{"https://anime.example/frieren/episode-8", "Frieren – Épisode 8 - Anime", "Frieren", 0, 8},
		{"https://anime.example/one-piece/episode-1120", "One Piece en streaming", "One Piece", 0, 1120},
		{"https://films.example/film/anna-karenine", "Anna Karénine - Regarder le film complet | ARTE", "", 0, 0},
		{"https://films.example/2024/movie", "Un film", "", 0, 0},
	} {
		w := webSeries(c.page, c.title, PageMeta{})
		if w.Series != c.series || w.Season != c.season || w.Episode != c.ep {
			t.Errorf("%s : %+v", c.title, w)
		}
	}
	// Liste connue : l'épisode suivant en vient ; sinon, l'adresse.
	eps := []history.WebEp{{URL: "https://a.example/s/e1", Season: 1, Episode: 1}, {URL: "https://a.example/s/e2", Season: 1, Episode: 2}, {URL: "https://a.example/s2/e1", Season: 2, Episode: 1}}
	if n, ok := webNext(history.Entry{Key: "https://a.example/s/e2", Season: 1, Episode: 2}, eps); !ok || n.URL != "https://a.example/s2/e1" {
		t.Fatal(n)
	}
	if _, ok := webNext(history.Entry{Key: "https://a.example/s2/e1", Season: 2, Episode: 1}, eps); ok {
		t.Fatal("fin de la liste")
	}
	if n, ok := webNext(history.Entry{Key: "https://anime.example/frieren/episode-8", Episode: 8}, nil); !ok || n.URL != "https://anime.example/frieren/episode-9" || n.Episode != 9 {
		t.Fatal(n)
	}
}

// Épisode 3 d'une série lancé depuis le navigateur : il entre dans « Reprendre » (lancé, même sans position), les
// épisodes 1 et 2 que la page montre sont vus ; « Retirer » le sort de « Reprendre ».
func TestSerieReprendre(t *testing.T) {
	s, c, _ := start(t)
	s.Stream = func(_, _ string, _ map[string]string, _ system.Relay, _ system.Play) (string, error) {
		return "VLC", nil
	}
	links := ""
	for i := 1; i <= 4; i++ {
		n := strconv.Itoa(i)
		links += `,{"URL":"https://anime.example/frieren/episode-` + n + `","Text":"Épisode ` + n + `"}`
	}
	body := `{"URL":"https://cdn.example.com/v.m3u8","Page":"https://anime.example/frieren/episode-3","Title":"Frieren – Épisode 3 - Anime",
		"Image":"https://anime.example/3.jpg","Meta":{"Links":[` + links[1:] + `]}}`
	if code, b := send(t, c, "POST", "/api/browser/play", body); code != 200 {
		t.Fatal(code, b)
	}
	var list []shownEntry
	_, b := send(t, c, "GET", "/api/history", "")
	if json.Unmarshal([]byte(b), &list) != nil || len(list) != 3 {
		t.Fatal(b)
	}
	cur := list[0]
	if !cur.Web || !cur.Started || cur.Done || cur.Episode != 3 || cur.Series != "Frieren" || cur.Page != "https://anime.example/frieren/episode-3" || !cur.Poster {
		t.Fatalf("%+v", cur)
	}
	if !list[1].Done || !list[2].Done || list[1].Episode+list[2].Episode != 3 {
		t.Fatal(list)
	}
	_, b = send(t, c, "GET", "/api/browser/episodes?sid="+url.QueryEscape(cur.SID), "")
	var eps []webItem
	if json.Unmarshal([]byte(b), &eps) != nil || len(eps) != 4 || eps[3].Episode != 4 {
		t.Fatal(b)
	}
	// Fini sur la télé : l'épisode 4 est proposé.
	s.progress(cur.Page, 1400, 1440, false)
	_, b = send(t, c, "GET", "/api/history", "")
	_ = json.Unmarshal([]byte(b), &list)
	if !list[0].Done || list[0].Next == nil || list[0].Next.Episode != 4 || list[0].Series != "Frieren" {
		t.Fatal(b)
	}
	// L'épisode 4 marqué vu depuis la fiche (pas encore lancé), puis l'épisode 3 retiré.
	send(t, c, "POST", "/api/seen", `{"IDs":["`+eps[3].ID+`"],"Done":true}`)
	send(t, c, "POST", "/api/seen", `{"IDs":["`+cur.ID+`"],"Forget":true}`)
	if h := s.Engine.History.Get("https://anime.example/frieren/episode-4"); !h.Done || !h.Web || h.Episode != 4 {
		t.Fatalf("%+v", h)
	}
	if h := s.Engine.History.Get(cur.Page); h.Started || h.Done || !h.Web {
		t.Fatalf("%+v", h)
	}
}
