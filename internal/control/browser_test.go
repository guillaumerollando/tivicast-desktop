package control

import (
	"strings"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

// Une vidéo trouvée par le navigateur : lue sur ce PC avec les seuls en-têtes utiles, reprise à la page ; jamais
// une adresse de ce PC ni un fichier.
func TestNavigateur(t *testing.T) {
	s, c, _ := start(t)
	var got map[string]string
	var at system.Play
	s.Stream = func(_, address string, h map[string]string, _ system.Relay, p system.Play) (string, error) {
		got, at = h, p
		return "VLC", nil
	}
	body := `{"URL":"https://cdn.example.com/film.mp4#t=3","Page":"https://example.com/film","Title":"Film",
		"Headers":{"Referer":"https://example.com/film","Cookie":"a=1","Authorization":"secret","User-Agent":"x\r\nInjection: 1"}}`
	if code, b := send(t, c, "POST", "/api/browser/play", body); code != 200 || !strings.Contains(b, "VLC") {
		t.Fatal(code, b)
	}
	if len(got) != 2 || got["Referer"] == "" || got["Cookie"] != "a=1" {
		t.Fatal("en-têtes", got)
	}
	at.Progress(600, 6000)
	send(t, c, "POST", "/api/browser/play", body)
	if at.Start != 595 {
		t.Fatal("reprise", at.Start)
	}
	for _, u := range []string{"file:///etc/passwd", "http://127.0.0.1:8080/x.mp4", "http://localhost/x.mp4", "wails://localhost/api/quit", "http://[::1]/x.mp4"} {
		if code, _ := send(t, c, "POST", "/api/browser/play", `{"URL":"`+u+`"}`); code != 400 {
			t.Error(u, code)
		}
	}
	// Favoris : le dernier ajouté en premier, sans doublon.
	send(t, c, "POST", "/api/browser/favorites", `{"URL":"https://a.example/","Title":"A"}`)
	send(t, c, "POST", "/api/browser/favorites", `{"URL":"https://b.example/","Title":"B"}`)
	send(t, c, "POST", "/api/browser/favorites", `{"URL":"https://a.example/","Title":"A"}`)
	if l := s.favorites(); len(l) != 2 || l[0].Title != "A" {
		t.Fatal(l)
	}
	send(t, c, "POST", "/api/browser/favorites", `{"URL":"https://a.example/","Remove":true}`)
	if l := s.favorites(); len(l) != 1 || l[0].Title != "B" {
		t.Fatal(l)
	}
	if code, b := send(t, c, "GET", "/api/browser", ""); code != 200 || !strings.Contains(b, "browser.playTV") {
		t.Fatal(code, b)
	}
}

// Accueil du navigateur : sites proposés (ceux du téléphone), favoris avec logo et image, renommer, ne plus proposer ;
// un logo n'est demandé que pour un site connu, jamais pour une adresse de ce PC.
func TestAccueilNavigateur(t *testing.T) {
	s, c, _ := start(t)
	send(t, c, "POST", "/api/browser/favorites", `{"URL":"https://a.example/serie/episode-3","Title":"Série - Épisode 3","Icon":"https://a.example/i.png","Image":"http://127.0.0.1/x.png"}`)
	if l := s.favorites(); len(l) != 1 || l[0].Icon != "https://a.example/i.png" || l[0].Image != "" {
		t.Fatal(l)
	}
	send(t, c, "POST", "/api/browser/favorites", `{"URL":"https://a.example/serie/episode-3","Title":"Ma série","Rename":true}`)
	if l := s.favorites(); len(l) != 1 || l[0].Title != "Ma série" || l[0].Icon == "" {
		t.Fatal("renommer", l)
	}
	send(t, c, "POST", "/api/browser/dismiss", `{"Host":"arte.tv"}`)
	code, b := send(t, c, "GET", "/api/browser/home", "")
	if code != 200 || !strings.Contains(b, `"dismissed":["arte.tv"]`) || !strings.Contains(b, `"host":"archive.org"`) || !strings.Contains(b, "Ma série") {
		t.Fatal(code, b)
	}
	for _, h := range []string{"localhost", "127.0.0.1", "a..b", "inconnu.example"} {
		if code, _ := send(t, c, "GET", "/api/browser/icon/"+h, ""); code != 404 {
			t.Error("logo", h, code)
		}
	}
	if code, _ := send(t, c, "GET", "/api/browser/image?u=https://ailleurs.example/x.png", ""); code != 404 {
		t.Error("image d'un inconnu", code)
	}
	if got := s.iconSources("a.example"); len(got) != 3 || got[0] != "https://a.example/i.png" {
		t.Error(got)
	}
}
