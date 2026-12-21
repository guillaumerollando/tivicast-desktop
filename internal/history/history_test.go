package history

import (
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
