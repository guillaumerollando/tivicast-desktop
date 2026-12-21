package control

import (
	"encoding/json"
	"fmt"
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

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

func TestTeleEtReprise(t *testing.T) {
	var mu sync.Mutex
	uri, state := "", "STOPPED"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		if r.Method == "GET" {
			fmt.Fprint(w, `<root><device><friendlyName>Salon</friendlyName><UDN>uuid:1</UDN><serviceList><service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/av</controlURL></service></serviceList></device></root>`)
			return
		}
		switch a := r.Header.Get("SOAPACTION"); {
		case strings.Contains(a, "#SetAV"):
			uri = regexp.MustCompile(`<CurrentURI>(.*?)</CurrentURI>`).FindStringSubmatch(string(b))[1]
		case strings.Contains(a, "#Play"):
			state = "PLAYING"
		}
		fmt.Fprintf(w, `<x><CurrentTransportState>%s</CurrentTransportState><TrackDuration>1:40:00</TrackDuration><RelTime>0:12:00</RelTime></x>`, state)
	}))
	defer fake.Close()

	s, c, _ := start(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dune.2021.mkv"), []byte("vidéo"), 0o600); err != nil {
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
	// Dans un lecteur de ce PC : il dit où l'on en est, et la fois suivante reprend là.
	var got system.Play
	s.Open = func(_, _, _ string, p system.Play) (string, error) { got = p; return "VLC", nil }
	if code, b := send(t, c, "POST", "/api/watch/"+id, ""); code != 200 || !strings.Contains(b, "VLC") || got.Start != 0 {
		t.Fatal(code, b, got.Start)
	}
	got.Progress(600, 6000)
	send(t, c, "POST", "/api/watch/"+id, "")
	if got.Start != 595 {
		t.Fatal("reprise", got.Start)
	}
	send(t, c, "POST", "/api/watch/"+id+"?restart", "")
	if got.Start != 0 {
		t.Fatal("depuis le début", got.Start)
	}
	// Sur la télé choisie.
	if code, _ := send(t, c, "POST", "/api/tv", `{"id":"inconnue"}`); code != 404 {
		t.Fatal(code)
	}
	s.tv.Known(tv.Device{ID: "tv", Name: "Salon", Location: fake.URL})
	send(t, c, "POST", "/api/tv", `{"id":"tv"}`)
	if code, b := send(t, c, "POST", "/api/watch/"+id+"?restart", ""); code != 200 || !strings.Contains(b, "Salon") {
		t.Fatal(code, b)
	}
	mu.Lock()
	at := uri
	mu.Unlock()
	// Une pause du partage ne coupe pas ce que ce PC envoie lui-même.
	if err := s.Engine.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(at)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(res.Body); string(b) != "vidéo" {
		t.Fatal(at, string(b))
	}
	for range 60 {
		if st := get(t, c, ""); st.Cast != nil && st.Cast.Dur == 6000 && st.Cast.Pos >= 720 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	send(t, c, "POST", "/api/cast/stop", "{}")
	time.Sleep(100 * time.Millisecond)
	_, b := send(t, c, "GET", "/api/history", "")
	var h []shownEntry
	if json.Unmarshal([]byte(b), &h) != nil || len(h) != 1 || h[0].ID != id || h[0].Resume != 715 {
		t.Fatal(b)
	}
	send(t, c, "POST", "/api/seen", `{"ids":["`+id+`"],"done":true}`)
	if _, b = send(t, c, "GET", "/api/history", ""); !strings.Contains(b, `"done":true`) {
		t.Fatal(b)
	}
	// Films libres : absents tant qu'on ne les a pas demandés ; ensuite là sans téléphone ni dossier, et leur adresse ne sort pas.
	if _, b = send(t, c, "GET", "/api/online", ""); strings.Contains(b, "Big Buck Bunny") {
		t.Fatal("films libres sans les avoir demandés")
	}
	send(t, c, "POST", "/api/settings", `{"free":true}`)
	if _, b = send(t, c, "GET", "/api/online", ""); !strings.Contains(b, "Big Buck Bunny") || strings.Contains(b, "archive.org") {
		t.Fatal("films libres")
	}
}
