package sources

import (
	"slices"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/open"
)

// Sources ouvertes : ajoutée sur le PC, un ordre « open » ; le téléphone donne les siennes, reprises telles quelles,
// sauf celles dont l'ordre du PC n'est pas encore appliqué chez lui.
func TestSourcesOuvertes(t *testing.T) {
	s, _, _, _ := store(t)
	if err := s.SetOpen(open.Arte, true); err != nil || !slices.Equal(s.Open(), []string{open.Arte}) {
		t.Fatal(err, s.Open())
	}
	if s.SetOpen("NETFLIX", true) == nil {
		t.Error("source inconnue acceptée")
	}
	o := s.Orders()
	if len(o) != 1 || o[0].ID != "open:ARTE" || o[0].Kind != "open" || o[0].Source != open.Arte || o[0].On == nil || !*o[0].On {
		t.Fatalf("%+v", o)
	}
	at := o[0].At
	// Le téléphone n'a pas encore vu l'ordre : Arte reste, Plex arrive.
	free, change := s.OpenFromPhone("tel", []string{open.Plex}, new(bool), at-1, false)
	if !slices.Equal(s.Open(), []string{open.Arte, open.Plex}) || change || free {
		t.Error("ordre pas encore vu :", s.Open(), free, change)
	}
	// Vu : la liste du téléphone fait foi (il a retiré Arte depuis).
	yes := true
	free, change = s.OpenFromPhone("tel", []string{open.Plex, open.PeerTube}, &yes, at, false)
	if !slices.Equal(s.Open(), []string{open.PeerTube, open.Plex}) || !free || !change {
		t.Error("après l'ordre :", s.Open(), free, change)
	}
	// Films libres décochés sur le PC : le téléphone ne les recoche pas tant qu'il n'a pas vu l'ordre.
	_ = s.SetOpen(open.Free, false)
	if _, change := s.OpenFromPhone("tel", []string{open.Plex, open.PeerTube}, &yes, at, false); change {
		t.Error("films libres repris avant l'ordre")
	}
	if !slices.Equal(s.Open(), []string{open.PeerTube, open.Plex}) {
		t.Error("une source changée par l'ordre des films libres :", s.Open())
	}
	// Relu du disque.
	s2 := Open(s.dir, s.log)
	if !slices.Equal(s2.Open(), []string{open.PeerTube, open.Plex}) {
		t.Error("pas gardé :", s2.Open())
	}
}
