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
