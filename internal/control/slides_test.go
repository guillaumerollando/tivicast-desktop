package control

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/online"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// AMB_E2E=1 : le diaporama fluide de l'album (vrai FFmpeg) vers une fausse télé DLNA qui lit le flux : un seul envoi
// pour toutes les photos ; une vidéo de l'album part seule et arrête le flux.
func TestDiaporamaFluide(t *testing.T) {
	if os.Getenv("AMB_E2E") == "" {
		t.Skip("AMB_E2E=1 pour lancer FFmpeg")
	}
	var mu sync.Mutex
	var uris, metas []string
	read := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method == "GET" {
			fmt.Fprint(w, `<root><device><friendlyName>Salon</friendlyName><UDN>uuid:1</UDN><serviceList><service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/av</controlURL></service></serviceList></device></root>`)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		a := r.Header.Get("SOAPACTION")
		if strings.Contains(a, "#SetAV") {
			uris = append(uris, regexp.MustCompile(`<CurrentURI>(.*?)</CurrentURI>`).FindStringSubmatch(string(b))[1])
			metas = append(metas, string(b))
		}
		if strings.Contains(a, "#Play") && strings.HasSuffix(uris[len(uris)-1], ".ts") {
			go func(u string) { // la télé lit le flux, quelques secondes
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				q, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
				if res, err := http.DefaultClient.Do(q); err == nil {
					n, _ := io.Copy(io.Discard, res.Body)
					res.Body.Close()
					mu.Lock()
					read += int(n)
					mu.Unlock()
				}
			}(uris[len(uris)-1])
		}
		fmt.Fprint(w, `<x><CurrentTransportState>PLAYING</CurrentTransportState></x>`)
	}))
	defer fake.Close()

	s, c, _ := start(t)
	dir := t.TempDir()
	var paths []string
	for i, col := range []color.RGBA{{30, 60, 200, 255}, {220, 140, 30, 255}} {
		img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
		for k := 0; k < len(img.Pix); k += 4 {
			img.Pix[k], img.Pix[k+1], img.Pix[k+2], img.Pix[k+3] = col.R, col.G, col.B, 255
		}
		p := filepath.Join(dir, fmt.Sprintf("photo%d.jpg", i))
		f, _ := os.Create(p)
		_ = jpeg.Encode(f, img, nil)
		f.Close()
		paths = append(paths, p)
	}
	_ = os.WriteFile(filepath.Join(dir, "plage.mp4"), []byte("pas vraiment une vidéo"), 0o600)
	paths = append(paths, filepath.Join(dir, "plage.mp4"))
	var list []struct{ ID string }
	body, _ := json.Marshal(map[string]any{"paths": paths})
	if _, b := send(t, c, "POST", "/api/photos/selection", string(body)); json.Unmarshal([]byte(b), &list) != nil || len(list) != 3 {
		t.Fatal(b)
	}
	s.tv.Known(tv.Device{ID: "tv", Name: "Salon", Location: fake.URL})
	send(t, c, "POST", "/api/tv", `{"id":"tv"}`)
	if code, b := send(t, c, "POST", "/api/settings", `{"smooth":true}`); code >= 300 {
		t.Fatal(code, b)
	}
	if _, b := send(t, c, "GET", "/api/state", ""); !strings.Contains(b, `"smooth":true`) {
		t.Fatal("réglage :", b)
	}
	key := online.Hash(slidesKey)
	if code, b := send(t, c, "POST", "/api/photos/show", `{"photo":"`+list[0].ID+`","fresh":true}`); code != 200 || !strings.Contains(b, key) {
		t.Fatal("première photo :", code, b)
	}
	time.Sleep(2 * time.Second)
	if code, b := send(t, c, "POST", "/api/photos/show", `{"photo":"`+list[1].ID+`"}`); code != 200 || !strings.Contains(b, key) {
		t.Fatal("seconde photo :", code, b)
	}
	time.Sleep(2 * time.Second)
	mu.Lock()
	n, info, got := len(uris), strings.Join(metas, ""), read
	mu.Unlock()
	if n != 1 || !strings.Contains(info, "video/mp2t") || !strings.Contains(info, "DLNA.ORG_OP=00") || !strings.Contains(info, "Album") {
		t.Fatal("envois à la télé :", n, info)
	}
	if _, b := send(t, c, "GET", "/api/state", ""); !strings.Contains(b, key) {
		t.Fatal("le flux n'est pas ce qui passe :", b)
	}
	// La vidéo de l'album part seule : le flux s'arrête.
	if _, b := send(t, c, "POST", "/api/photos/show", `{"photo":"`+list[2].ID+`"}`); !strings.Contains(b, online.Hash("album:"+list[2].ID)) {
		t.Fatal("vidéo :", b)
	}
	time.Sleep(2500 * time.Millisecond)
	mu.Lock()
	last := uris[len(uris)-1]
	got = read
	mu.Unlock()
	if !strings.HasSuffix(last, ".mp4") || got < 20_000 { // photos unies : le flux est très léger
		t.Fatal("vidéo envoyée :", last, "flux lu :", got)
	}
}
