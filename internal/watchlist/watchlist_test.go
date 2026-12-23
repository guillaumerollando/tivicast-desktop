package watchlist

import (
	"testing"
	"time"
)

func e(id string, at int64, gone bool) Entry {
	return Entry{ID: id, Title: "T " + id, Added: at, At: at, Gone: gone}
}

func TestIDOf(t *testing.T) {
	for _, c := range []struct {
		typ       string
		tmdb      int
		key, want string
	}{
		{"movie", 27205, "x", "movie:27205"}, {"show", 1399, "", "show:1399"}, {"movie", 0, "pc:12", "k:pc:12"}, {"", 5, "w1", "k:w1"},
	} {
		if got := IDOf(c.typ, c.tmdb, c.key); got != c.want {
			t.Errorf("IDOf(%q, %d, %q) = %q, attendu %q", c.typ, c.tmdb, c.key, got, c.want)
		}
	}
}

// Les mêmes cas que WatchlistTest du téléphone : la fusion doit donner la même chose des deux côtés.
func TestMergeLePlusRecentGagne(t *testing.T) {
	now := int64(100 * 24 * time.Hour / time.Millisecond)
	if m := Merge([]Entry{e("movie:1", 10, false)}, []Entry{e("movie:1", 20, true)}, now); len(m) != 1 || !m[0].Gone {
		t.Fatalf("retiré plus tard ailleurs : %+v", m)
	}
	if m := Merge([]Entry{e("movie:1", 20, true)}, []Entry{e("movie:1", 30, false)}, now); m[0].Gone {
		t.Fatalf("remis plus tard : %+v", m)
	}
	a := Merge([]Entry{e("movie:1", 10, false), e("movie:2", 5, false)}, []Entry{e("movie:1", 20, true)}, now)
	b := Merge([]Entry{e("movie:1", 20, true)}, []Entry{e("movie:1", 10, false), e("movie:2", 5, false)}, now)
	if len(a) != len(b) || a[0] != b[0] || a[1] != b[1] {
		t.Fatalf("pas le même résultat dans les deux sens : %+v / %+v", a, b)
	}
}

func TestMergeOublieLesVieuxRetraits(t *testing.T) {
	day := int64(24 * time.Hour / time.Millisecond)
	m := Merge([]Entry{e("movie:1", 1*day, false), e("movie:2", 2*day, true)}, []Entry{e("movie:3", 700*day, false), e("movie:4", 600*day, true)}, 800*day)
	got := []string{}
	for _, x := range m {
		got = append(got, x.ID)
	}
	if len(got) != 3 || got[0] != "movie:3" || got[1] != "movie:4" || got[2] != "movie:1" {
		t.Fatalf("ordre ou oubli : %v", got)
	}
}

func TestStoreFenetreEtTelephone(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, nil)
	phones := 0
	s.OnPhones = func() { phones++ }
	if err := s.Set("", Entry{ID: "movie:7", Title: "Film", Type: "movie", TMDB: 7, Poster: "content://nas/x.jpg"}, true); err != nil {
		t.Fatal(err)
	}
	if l := s.List(""); len(l) != 1 || l[0].Poster != "content://nas/x.jpg" || l[0].At == 0 {
		t.Fatalf("ajout : %+v", l)
	}
	// Le téléphone retire le film plus tard et ajoute une série à un autre profil.
	later := time.Now().UnixMilli() + 1000
	all, changed, err := s.FromPhone(map[string][]Entry{"": {e("movie:7", later, true)}, "k3f": {e("show:9", later, false)}, "../x": {e("show:1", later, false)}})
	if err != nil || !changed || phones != 2 {
		t.Fatalf("fusion : changed=%v err=%v phones=%d", changed, err, phones)
	}
	if len(s.List("")) != 0 || len(s.List("k3f")) != 1 || all["../x"] != nil {
		t.Fatalf("après fusion : %+v", all)
	}
	// La même liste renvoyée : rien ne change, personne n'est prévenu.
	if _, changed, _ := s.FromPhone(map[string][]Entry{"": {e("movie:7", later, true)}}); changed {
		t.Fatal("renvoi identique compté comme un changement")
	}
	// Relu du disque.
	if again := Open(dir, nil); len(again.List("k3f")) != 1 || len(again.All()[""]) != 1 {
		t.Fatalf("relecture : %+v", again.All())
	}
	if s.Set("", Entry{ID: "bad id"}, true) == nil {
		t.Fatal("identifiant invalide accepté")
	}
}
