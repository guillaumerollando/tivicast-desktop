package control

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

// Retour du 22/12 : un film libre lu dans le VLC de snap n'entrait jamais dans « Reprendre » : le PC n'y mettait une vidéo
// qu'une fois sa position reçue du lecteur. Comme le téléphone (Library.addRecent), toute vidéo lancée y entre tout de
// suite (« started »), avec son titre ; la position venue ensuite ne l'en sort pas ; « à revoir » l'en sort.
func TestLanceeDansReprendre(t *testing.T) {
	s, c, _ := start(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Nosferatu.1922.mp4"), []byte("vidéo"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = s.Engine.Config.Update(func(d *config.Data) error { d.AutostartSet = true; return nil })
	if err := s.Engine.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	id := ""
	for range 100 {
		if p := s.Engine.Catalog.Since("", 0); len(p.Items) == 1 {
			id = p.Items[0].ID
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	var got system.Play
	s.Open = func(_, _, _ string, p system.Play) (string, error) { got = p; return "VLC", nil }
	shown := func() shownEntry {
		t.Helper()
		var list []shownEntry
		_, b := send(t, c, "GET", "/api/history", "")
		if json.Unmarshal([]byte(b), &list) != nil {
			t.Fatal(b)
		}
		for _, x := range list {
			if x.ID == id {
				return x
			}
		}
		return shownEntry{}
	}
	if x := shown(); x.Started {
		t.Fatalf("avant : %+v", x)
	}
	if code, b := send(t, c, "POST", "/api/watch/"+id, ""); code != 200 {
		t.Fatal(code, b)
	}
	if x := shown(); !x.Started || x.Title != "Nosferatu" || x.Done {
		t.Fatalf("lancée : %+v", x)
	}
	got.Progress(12, 5000) // le lecteur dit où il en est (moins de 30 s : pas de reprise)
	if x := shown(); !x.Started || x.Pos != 12 {
		t.Fatalf("position : %+v", x)
	}
	send(t, c, "POST", "/api/seen", `{"ids":["`+id+`"],"done":false}`)
	if x := shown(); x.Started {
		t.Fatalf("à revoir : %+v", x)
	}
	send(t, c, "POST", "/api/watch/"+id, "")
	send(t, c, "POST", "/api/seen", `{"ids":["`+id+`"],"forget":true}`)
	if x := shown(); x.Started || !x.Removed {
		t.Fatalf("retirée : %+v", x)
	}
	send(t, c, "POST", "/api/watch/"+id, "")
	if x := shown(); !x.Started || x.Removed {
		t.Fatalf("relancée : %+v", x)
	}
}
