package history

import (
	"testing"
	"time"
)

// Vidéo d'un site lue en dernier sur le téléphone, qui n'a pas d'image : le PC a la sienne. Le relevé du téléphone, plus
// récent, gagne, mais ne l'efface pas ; et le PC la rend à part (posters), puisqu'il ne rend pas ce relevé.
func TestImageGardeeEtRendue(t *testing.T) {
	s := Open(t.TempDir())
	const page, img = "https://site.example/video/1", "https://img.example/1.jpg"
	now := time.Now().UnixMilli()
	s.Exchange(Main, []Entry{{Key: page, Web: true, Title: "Vidéo", Poster: img, At: now - 60_000}})
	for _, p := range []string{"", "https://image.tmdb.org/t/p/w1280null"} {
		newer, posters, changed := s.Exchange(Main, []Entry{{Key: page, Web: true, Title: "Vidéo", Pos: 120, Dur: 600, Poster: p, At: now}})
		if !changed && p == "" || len(newer) != 0 {
			t.Fatal(newer, changed)
		}
		if e := s.Get(page); e.Poster != img || e.Pos != 120 {
			t.Fatal("image effacée", e)
		}
		if posters[page] != img {
			t.Fatal("image non rendue", posters)
		}
	}
	// Le téléphone a son image : rien à lui rendre.
	if _, posters, _ := s.Exchange(Main, []Entry{{Key: page, Web: true, Title: "Vidéo", Pos: 120, Dur: 600, Poster: img, At: now}}); len(posters) != 0 {
		t.Fatal(posters)
	}
	// Un ancien appel (MergeFor) marche comme avant : un relevé plus ancien sur le téléphone, celui du PC est rendu.
	if newer, _ := s.Merge([]Entry{{Key: page, At: now - 1}}); len(newer) != 1 || newer[0].Poster != img {
		t.Fatal(newer)
	}
}

// Dans l'autre sens : le PC n'a pas d'image, le téléphone en a une, même avec un relevé plus ancien : le PC la prend
// sans changer la date de son relevé.
func TestImageDuTelephone(t *testing.T) {
	s := Open(t.TempDir())
	const page, img = "https://site.example/video/2", "https://img.example/2.jpg"
	s.Set(Entry{Key: page, Web: true, Title: "Vidéo", Pos: 300, Dur: 600})
	at := s.Get(page).At
	newer, posters, changed := s.Exchange(Main, []Entry{{Key: page, Web: true, Title: "Vidéo", Pos: 10, Dur: 600, Poster: img, At: at - 5000}})
	if !changed || len(newer) != 1 || len(posters) != 0 {
		t.Fatal(newer, posters, changed)
	}
	if e := s.Get(page); e.Poster != img || e.At != at || e.Pos != 300 {
		t.Fatal(e)
	}
	if !s.HasPoster(Main, img) || s.HasPoster(Main, "https://ailleurs.example/x.jpg") || s.HasPoster("autre", img) {
		t.Fatal("HasPoster")
	}
}
