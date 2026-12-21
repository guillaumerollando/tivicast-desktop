package control

import (
	"encoding/json"
	"fmt"
	"image"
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

	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

func TestPhotos(t *testing.T) {
	var mu sync.Mutex
	uri, meta := "", ""
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		if r.Method == "GET" {
			fmt.Fprint(w, `<root><device><friendlyName>Salon</friendlyName><UDN>uuid:1</UDN><serviceList><service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/av</controlURL></service></serviceList></device></root>`)
			return
		}
		if strings.Contains(r.Header.Get("SOAPACTION"), "#SetAV") {
			uri = regexp.MustCompile(`<CurrentURI>(.*?)</CurrentURI>`).FindStringSubmatch(string(b))[1]
			meta = string(b)
		}
		fmt.Fprint(w, `<x><CurrentTransportState>STOPPED</CurrentTransportState></x>`)
	}))
	defer fake.Close()

	s, c, _ := start(t)
	dir := t.TempDir()
	_ = os.Mkdir(filepath.Join(dir, "Mer"), 0o700)
	f, err := os.Create(filepath.Join(dir, "Mer", "vague.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	_ = jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 3000, 2000)), nil)
	f.Close()
	_ = os.WriteFile(filepath.Join(dir, "autre.jpg"), []byte("x"), 0o600)

	var list []struct{ ID, Name string }
	if _, b := send(t, c, "GET", "/api/photos/selection", ""); strings.TrimSpace(b) != "[]" {
		t.Fatal("choix au départ :", b)
	}
	if code, _ := send(t, c, "POST", "/api/photos/selection", `{}`); code != 400 {
		t.Fatal("choix sans rien :", code)
	}
	body, _ := json.Marshal(map[string]any{"paths": []string{filepath.Join(dir, "Mer", "vague.jpg")}})
	code, b := send(t, c, "POST", "/api/photos/selection", string(body))
	if json.Unmarshal([]byte(b), &list) != nil || code != 200 || len(list) != 1 || list[0].Name != "vague.jpg" {
		t.Fatal("choix :", code, b)
	}
	p := list[0].ID
	code, b = send(t, c, "GET", "/api/photos/"+p+"/full", "")
	if img, err := jpeg.DecodeConfig(strings.NewReader(b)); code != 200 || err != nil || img.Width != 1920 {
		t.Fatal("en grand :", code, err, img)
	}
	if code, _ := send(t, c, "GET", "/api/photos/inconnue/thumb", ""); code != 404 {
		t.Fatal("photo inconnue :", code)
	}
	body, _ = json.Marshal(map[string]any{"folder": dir})
	if _, b := send(t, c, "POST", "/api/photos/selection", string(body)); json.Unmarshal([]byte(b), &list) != nil || len(list) != 2 {
		t.Fatal("dossier :", b)
	}
	// Sans télé : rien n'est envoyé. Avec : la télé reçoit une photo servie par le serveur vidéo.
	show := `{"photo":"` + p + `"}`
	if code, _ := send(t, c, "POST", "/api/photos/show", show); code != 204 || uri != "" {
		t.Fatal("sans télé :", code, uri)
	}
	s.tv.Known(tv.Device{ID: "tv", Name: "Salon", Location: fake.URL})
	send(t, c, "POST", "/api/tv", `{"id":"tv"}`)
	if code, b := send(t, c, "POST", "/api/photos/show", show); code != 204 {
		t.Fatal(code, b)
	}
	mu.Lock()
	got, info := uri, meta
	mu.Unlock()
	if !strings.Contains(info, "imageItem.photo") {
		t.Fatal(info)
	}
	res, err := http.Get(got)
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatal("photo servie à la télé :", err, res)
	}
	res.Body.Close()
	if code, _ := send(t, c, "DELETE", "/api/photos/selection", ""); code != 204 {
		t.Fatal("vider :", code)
	}
	if _, b := send(t, c, "GET", "/api/photos/selection", ""); strings.TrimSpace(b) != "[]" {
		t.Fatal("après vider :", b)
	}
}
