package control

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/history"
)

// Retour du 22/12 : une vidéo d'un site lue sur le téléphone avait son image sur le PC et une carte grise sur le
// téléphone. Le téléphone envoie la vidéo sans image et a le relevé le plus récent : le PC lui donne quand même la
// sienne (posters), et lui charge l'image que le site refuse au téléphone (/v1/poster).
func TestImageDuPCPourLeTelephone(t *testing.T) {
	var pic bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	img.Set(1, 1, color.RGBA{200, 10, 10, 255})
	_ = png.Encode(&pic, img)
	// Un site qui refuse les navigateurs (comme une protection anti-robots) mais pas le PC.
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.UserAgent(), "Mozilla") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write(pic.Bytes())
	}))
	defer site.Close()
	poster := site.URL + "/affiche.png"
	page := "https://site.example/video/42"

	s, _, _ := start(t)
	phone := pairPhone(t, s)
	now := time.Now().UnixMilli()
	// Le PC a l'image (venue d'un premier échange), puis le téléphone relit la vidéo sans image, plus récemment.
	s.Engine.History.SetAt([]history.Entry{{Key: page, Web: true, Started: true, Title: "Vidéo", Poster: poster, At: now - 60_000}})
	var back struct {
		Entries []history.Entry
		Posters map[string]string
	}
	sent := []history.Entry{{Key: page, Web: true, Title: "Vidéo", Pos: 200, Dur: 900, At: now}}
	if err := phone.Do("POST", "/v1/history", map[string]any{"entries": sent}, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Entries) != 0 || back.Posters[page] != poster {
		t.Fatalf("%+v", back)
	}
	if h := s.Engine.History.Get(page); h.Poster != poster || h.Pos != 200 {
		t.Fatalf("%+v", h)
	}
	var got struct{ Image string }
	if err := phone.Do("POST", "/v1/poster", map[string]any{"url": poster}, &got); err != nil {
		t.Fatal(err)
	}
	b, err := base64.StdEncoding.DecodeString(got.Image)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := jpeg.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width != 40 {
		t.Fatal(c, err)
	}
	// Une adresse que l'historique ne connaît pas : refusée.
	if err := phone.Do("POST", "/v1/poster", map[string]any{"url": site.URL + "/autre.png"}, &got); err == nil {
		t.Fatal("adresse inconnue chargée")
	}
}
