package control

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/history"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

// Retour du 22/12 : un film en tête de « Reprendre » sur le téléphone (vidéo d'un site, ou lien direct venu d'une autre
// appli) n'arrivait pas sur le PC. La page d'un site part en relevé « web », le lien direct en relevé « link » : les deux
// entrent dans « Reprendre » ici, et le lien se lit. Une adresse du téléphone lui-même (127.0.0.1) non.
func TestReprendreDuTelephone(t *testing.T) {
	s, c, _ := start(t)
	s.Stream = func(_, _ string, _ map[string]string, _ system.Relay, _ system.Play) (string, error) {
		return "VLC", nil
	}
	phone := pairPhone(t, s)
	now := time.Now().UnixMilli()
	sent := []history.Entry{
		{Key: "https://site.example/film/shaolin-soccer", Pos: 1800, Dur: 6600, At: now, Title: "Shaolin Soccer", Web: true},
		{Key: "https://videos.example/film.mp4", Pos: 10, Dur: 5000, At: now - 1, Title: "Lien", Link: true},
		{Key: "http://127.0.0.1:11470/film.mkv", Pos: 600, Dur: 5000, At: now - 2, Title: "Autre appli", Link: true},
		{Key: "https://videos.example/brut.mp4", Pos: 600, Dur: 5000, At: now - 3, Title: "Sans champ"}, // téléphone d'avant
	}
	var back struct{ Entries []history.Entry }
	if err := phone.Do("POST", "/v1/history", map[string]any{"entries": sent}, &back); err != nil {
		t.Fatal(err)
	}
	var list []shownEntry
	if _, b := send(t, c, "GET", "/api/history", ""); json.Unmarshal([]byte(b), &list) != nil || len(list) != 2 {
		t.Fatal(b)
	}
	web, link := list[0], list[1]
	if !web.Web || !web.Started || web.Page != sent[0].Key || web.Title != "Shaolin Soccer" || web.Resume != 1795 {
		t.Fatalf("%+v", web)
	}
	// Lancé sur le téléphone mais pas encore 30 s : dans « Reprendre » quand même (« started »), comme là-bas.
	if !link.Orphan || !link.Started || link.Title != "Lien" {
		t.Fatalf("%+v", link)
	}
	if code, b := send(t, c, "POST", "/api/watch/"+link.ID+"?here", ""); code != 200 {
		t.Fatal(code, b)
	}
	// Une position notée ici (lecteur, télé) garde le lien.
	if h := s.Engine.History.Get(sent[1].Key); !h.Link {
		t.Fatalf("%+v", h)
	}
	// « Retirer de Reprendre » : retiré, et le téléphone le saura.
	send(t, c, "POST", "/api/seen", `{"ids":["`+link.ID+`"],"forget":true}`)
	if h := s.Engine.History.Get(sent[1].Key); !h.Removed {
		t.Fatalf("%+v", h)
	}
}

// Retirée sur le PC puis relancée sur le téléphone, même sans position connue : elle revient dans « Reprendre ».
func TestRelanceeSurLeTelephone(t *testing.T) {
	s, _, _ := start(t)
	page := "https://site.example/film/shaolin-soccer"
	now := time.Now().UnixMilli()
	h := s.Engine.History
	h.Merge([]history.Entry{{Key: page, Web: true, Title: "Shaolin Soccer", At: now - 3000}})
	h.Merge([]history.Entry{{Key: page, Web: true, Removed: true, At: now - 2000}})
	if e := h.Get(page); e.Started || !e.Removed {
		t.Fatalf("%+v", e)
	}
	h.Merge([]history.Entry{{Key: page, Web: true, Title: "Shaolin Soccer", At: now - 1000}})
	if e := h.Get(page); !e.Started || e.Removed {
		t.Fatalf("%+v", e)
	}
}
