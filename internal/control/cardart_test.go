package control

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/history"
)

// Retour du 22/12 : la carte « Reprendre » d'un film libre (« L'Homme de la rue ») avait sur le PC l'image de fond de sa
// fiche TMDB, et sur le téléphone l'affiche du film libre, recadrée en 16:9. Le PC rend au téléphone l'image de sa carte
// (« art » de /v1/history) ; rien pour une vidéo de site, dont la carte prend l'image du relevé des deux côtés.
func TestImageDeLaCarteReprendrePourLeTelephone(t *testing.T) {
	s, c, dir := start(t)
	send(t, c, "POST", "/api/settings", `{"free":true}`)
	list, _, _ := s.Engine.Online.All()
	var id, poster string
	var guess string
	for _, x := range list {
		if x.Free && x.Type == "movie" && x.Guess != nil {
			id, guess = x.ID, x.Guess.Key
			break
		}
	}
	if id == "" {
		t.Fatal("aucun film libre")
	}
	src, ok := s.Engine.Online.Source(context.Background(), id)
	if !ok || src.Key == "" {
		t.Fatal("film libre sans adresse")
	}
	poster = src.Poster
	// Sa fiche TMDB, déjà trouvée par la fenêtre (comme dans affiches/<langue>/titres.json).
	backdrop, tall := "fy2hkQgAWj1st3FWBzqc27JlytC.jpg", "kM0crjhz4kT4FuSAyuMWCMDjws1.jpg"
	file := filepath.Join(dir, "affiches", s.lang(), "titres.json")
	b, _ := json.Marshal(map[string]any{guess: map[string]any{"id": 32574, "title": "L'Homme de la rue", "year": 1941, "poster": tall, "backdrop": backdrop, "at": time.Now().UnixMilli()}})
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s.titles.Since(s.lang(), 0) // la fenêtre lit les titres de sa langue
	if m, ok := s.titles.Known(guess); !ok || m.Backdrop != backdrop {
		t.Fatalf("fiche non lue : %+v", m)
	}

	phone := pairPhone(t, s)
	now := time.Now().UnixMilli()
	page := "https://site.example/video/42"
	sent := []history.Entry{
		{Key: src.Key, Pos: 1677, Dur: 7371, At: now, Title: "Meet John Doe", Poster: poster},
		{Key: page, Web: true, Pos: 200, Dur: 900, At: now - 1, Title: "Vidéo", Poster: "https://site.example/image.jpg"},
	}
	var back struct {
		Entries []history.Entry
		Art     map[string]string
	}
	if err := phone.Do("POST", "/v1/history", map[string]any{"entries": sent}, &back); err != nil {
		t.Fatal(err)
	}
	want := "https://image.tmdb.org/t/p/w780/" + backdrop
	if back.Art[src.Key] != want {
		t.Fatalf("image du film libre : %q, attendue %q", back.Art[src.Key], want)
	}
	if _, ok := back.Art[page]; ok || len(back.Art) != 1 {
		t.Fatalf("%+v", back.Art)
	}
	// Le téléphone a pris l'image du PC : plus rien à lui redonner.
	sent[0].Poster, sent[0].At = want, now+1
	back.Art = nil
	if err := phone.Do("POST", "/v1/history", map[string]any{"entries": sent}, &back); err != nil || len(back.Art) != 0 {
		t.Fatal(back.Art, err)
	}
	// Un fichier de ce PC inconnu : pas d'image tirée du fichier.
	var got struct{ Image string }
	if err := phone.Do("POST", "/v1/poster", map[string]any{"key": "pc:inconnu"}, &got); err == nil {
		t.Fatal("image d'un fichier inconnu")
	}
}
