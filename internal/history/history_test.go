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

// Vidéo d'un site : un relevé de position (télé, téléphone) garde la série et l'épisode ; un épisode vu sur le téléphone
// est à reprendre ici, mais « Retirer » fait sur ce PC n'est pas défait par le téléphone. Listes d'épisodes : complétées.
func TestPageWeb(t *testing.T) {
	s := Open(t.TempDir())
	p := "https://anime.example/frieren/episode-3"
	s.Set(Entry{Key: p, Web: true, Started: true, Series: "Frieren", Episode: 3, Title: "Frieren – Épisode 3"})
	s.Set(Entry{Key: p, Pos: 600, Dur: 1440})
	if e := s.Get(p); !e.Web || !e.Started || e.Series != "Frieren" || e.Episode != 3 || e.Pos != 600 || e.Title == "" {
		t.Fatalf("%+v", e)
	}
	e := s.Get(p)
	e.Started = false
	s.Set(e)
	s.Merge([]Entry{{Key: p, Web: true, Pos: 700, Dur: 1440, At: time.Now().UnixMilli() + 1000}, {Key: "https://b.example/e1", Web: true, At: 1}})
	if e := s.Get(p); e.Started || e.Pos != 700 || e.Series != "Frieren" {
		t.Fatalf("%+v", e)
	}
	if e := s.Get("https://b.example/e1"); !e.Started {
		t.Fatalf("%+v", e)
	}
	id := SeriesID(p, " Frieren ")
	s.SetEpisodes(id, []WebEp{{URL: p, Episode: 3}, {URL: "https://anime.example/frieren/episode-4", Episode: 4}})
	s.SetEpisodes(id, []WebEp{{URL: "https://anime.example/frieren/episode-1", Episode: 1}})
	if l := Open(s.dir).Episodes(id); id != "anime.example|frieren" || len(l) != 3 || l[0].Episode != 1 {
		t.Fatal(id, l)
	}
}

// « Retirer de Reprendre » passe d'un appareil à l'autre comme un relevé daté : le plus récent gagne.
func TestRetrait(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Now().UnixMilli()
	s.Merge([]Entry{{Key: "https://site/ep1", Pos: 600, Dur: 1500, At: now - 5000}})
	s.SetAt([]Entry{{Key: "https://site/ep1", Web: true, Started: true, Pos: 600, Dur: 1500, At: now - 4000}})
	// Retirée sur le téléphone : plus dans « Reprendre » ici, même lancée depuis le navigateur du PC.
	newer, changed := s.Merge([]Entry{{Key: "https://site/ep1", Dur: 1500, At: now - 1000, Removed: true}})
	if e := s.Get("https://site/ep1"); !changed || len(newer) != 0 || !e.Removed || e.Started || e.Resume() != 0 || !e.Web {
		t.Fatal(e, newer, changed)
	}
	// Un retrait plus ancien que la dernière lecture ne l'efface pas.
	s.Set(Entry{Key: "pc:a", Pos: 900, Dur: 3000})
	if _, changed := s.Merge([]Entry{{Key: "pc:a", At: now - 60_000, Removed: true}}); changed || s.Get("pc:a").Removed {
		t.Fatal("retrait ancien appliqué")
	}
	// Retirée ici : le téléphone la reçoit, datée, avec le retrait.
	e := s.Get("pc:a")
	e.Pos, e.Removed = 0, true
	s.Set(e)
	newer, _ = s.Merge([]Entry{{Key: "pc:a", Pos: 900, Dur: 3000, At: now}})
	if len(newer) != 1 || !newer[0].Removed || newer[0].Pos != 0 {
		t.Fatal(newer)
	}
	// Relancée ensuite : le nouveau relevé la remet dans « Reprendre ».
	s.Set(Entry{Key: "pc:a", Pos: 100, Dur: 3000})
	if e := s.Get("pc:a"); e.Removed {
		t.Fatal("toujours retirée après une relance", e)
	}
}
