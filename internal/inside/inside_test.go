package inside

import (
	"os"
	"testing"
)

func probe(t *testing.T, name string) Found {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	return Probe(f, st.Size(), name, "")
}

// Fichiers fabriqués par ffmpeg : deux voix (français « Français VFF », anglais), deux sous-titres, trois chapitres.
func TestMKV(t *testing.T) {
	f := probe(t, "voix.mkv")
	if len(f.Voices) != 2 || f.Voices[0].Lang != "fre" || f.Voices[0].Label != "Français VFF" || f.Voices[1].Lang != "eng" || f.Voices[1].Default {
		t.Fatalf("voix : %+v", f.Voices)
	}
	if len(f.Subs) != 2 || f.Subs[0] != "fre" || f.Subs[1] != "eng" {
		t.Fatalf("sous-titres : %v", f.Subs)
	}
	if len(f.Chapters) != 3 || f.Chapters[0].Name != "Opening" || f.Chapters[2].Name != "Ending" || f.Chapters[1].Start != 1 || f.Chapters[1].End != 2.5 {
		t.Fatalf("chapitres : %+v", f.Chapters)
	}
}

func TestMP4(t *testing.T) {
	f := probe(t, "mp4voix.mp4")
	if len(f.Voices) != 2 || f.Voices[0].Lang != "fra" || f.Voices[1].Lang != "eng" || !f.Voices[0].Default {
		t.Fatalf("voix : %+v", f.Voices)
	}
}

func TestTS(t *testing.T) {
	f := probe(t, "tsvoix.ts")
	if len(f.Voices) != 2 || f.Voices[0].Lang != "fra" || f.Voices[1].Lang != "eng" {
		t.Fatalf("voix : %+v", f.Voices)
	}
}

func TestBroken(t *testing.T) {
	if f := Probe(emptyReader{}, 1000, "x.mkv", ""); len(f.Voices)+len(f.Subs)+len(f.Chapters) != 0 {
		t.Fatal(f)
	}
}

type emptyReader struct{}

func (emptyReader) ReadAt(p []byte, _ int64) (int, error) { return len(p), nil }
