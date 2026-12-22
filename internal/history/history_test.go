package history

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReprise(t *testing.T) {
	for _, c := range []struct {
		e    Entry
		want float64
	}{{Entry{Pos: 10, Dur: 6000}, 0}, {Entry{Pos: 600, Dur: 6000}, 595}, {Entry{Pos: 5800, Dur: 6000}, 0}, {Entry{Pos: 1100, Dur: 1200}, 1095}, {Entry{Pos: 1110, Dur: 1200}, 0}, {Entry{Pos: 600, Dur: 6000, Done: true}, 0}} {
		if got := c.e.Resume(); got != c.want {
			t.Errorf("%+v : %v", c.e, got)
		}
	}
}

func TestFusion(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	s.Set(Entry{Key: "pc:a", Pos: 100, Dur: 1000, Title: "A"})
	now := time.Now().UnixMilli()
	newer, changed := s.Merge([]Entry{{Key: "pc:a", Pos: 5, Dur: 1000, At: now - 1e6}, {Key: "b", Pos: 7, Dur: 9, At: now + 1e12}, {Key: ""}})
	if !changed || len(newer) != 1 || newer[0].Key != "pc:a" || newer[0].Pos != 100 {
		t.Fatal(newer, changed)
	}
	if s.Get("b").At > now+61_000 {
		t.Fatal("une horloge en avance gagnerait pour toujours")
	}
	s.Merge([]Entry{{Key: "pc:a", Pos: 200, Dur: 1000, At: now + 1000}})
	if e := s.Get("pc:a"); e.Pos != 200 || e.Title != "A" {
		t.Fatal(e)
	}
	s.Flush()
	if e := Open(dir).Get("pc:a"); e.Pos != 200 {
		t.Fatal("non gardé", e)
	}
}

// Chaque profil a son historique ; celui de départ garde le fichier d'avant les profils.
func TestProfils(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	s.Set(Entry{Key: "pc:a", Pos: 100, Dur: 1000})
	rev := s.Rev()
	s.Use("lea12345")
	if s.Rev() == rev || s.Get("pc:a").Pos != 0 || len(s.All()) != 0 {
		t.Fatal("historique du profil de départ montré à Léa")
	}
	s.Set(Entry{Key: "pc:b", Pos: 50, Dur: 1000})
	now := time.Now().UnixMilli()
	// Un téléphone sur le profil de départ ne voit pas ce que Léa a regardé, et inversement.
	newer, _ := s.Merge([]Entry{{Key: "pc:c", Pos: 10, Dur: 100, At: now}})
	if len(newer) != 1 || newer[0].Key != "pc:a" {
		t.Fatal(newer)
	}
	newer, _ = s.MergeFor("lea12345", nil)
	if len(newer) != 1 || newer[0].Key != "pc:b" {
		t.Fatal(newer)
	}
	// Un identifiant douteux ne devient jamais un nom de fichier : c'est le profil de départ.
	if newer, _ = s.MergeFor("../x", nil); len(newer) != 2 {
		t.Fatal(newer)
	}
	s.Flush()
	if _, err := os.Stat(filepath.Join(dir, "historique.json")); err != nil {
		t.Fatal(err)
	}
	if o := Open(dir); o.Get("pc:a").Pos != 100 || o.Get("pc:b").Pos != 0 {
		t.Fatal("fichiers mélangés")
	}
	s.Drop("lea12345")
	if _, err := os.Stat(filepath.Join(dir, "historique-lea12345.json")); !os.IsNotExist(err) {
		t.Fatal("historique d'un profil supprimé gardé")
	}
	s.Drop(Main)
	if s.Use(Main); s.Get("pc:a").Pos != 100 {
		t.Fatal("historique de départ effacé")
	}
}
