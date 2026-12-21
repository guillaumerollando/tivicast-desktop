package media

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const film = "Film été #1.mkv"

func setup(t *testing.T, size int) (*Server, *httptest.Server, string) {
	t.Helper()
	root := t.TempDir()
	b := make([]byte, size)
	for i := range b {
		b[i] = byte(i % 251)
	}
	if err := os.WriteFile(filepath.Join(root, film), b, 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(slog.New(slog.DiscardHandler))
	h := httptest.NewServer(s)
	t.Cleanup(h.Close)
	return s, h, root
}

func get(t *testing.T, method, url, rng string) (*http.Response, []byte) {
	t.Helper()
	r, _ := http.NewRequest(method, url, nil)
	if rng != "" {
		r.Header.Set("Range", rng)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, b
}

func grant(s *Server, root string) *Grant {
	return s.Grant(&Grant{Root: root, Path: film, Mime: "video/x-matroska", Device: "tel", Video: true, Subtitle: "http://pc/m/x/f.srt"})
}

func TestMorceaux(t *testing.T) {
	s, h, root := setup(t, 100_000)
	u := h.URL + grant(s, root).URLPath()
	for _, c := range []struct {
		rng, content string
		code, n      int
	}{
		{"", "", 200, 100_000},
		{"bytes=0-", "bytes 0-99999/100000", 206, 100_000},
		{"bytes=50000-50009", "bytes 50000-50009/100000", 206, 10},
		{"bytes=-5", "bytes 99995-99999/100000", 206, 5},
		{"bytes=100000-", "bytes */100000", 416, -1},
	} {
		res, b := get(t, "GET", u, c.rng)
		if res.StatusCode != c.code || res.Header.Get("Content-Range") != c.content || (c.n >= 0 && len(b) != c.n) {
			t.Errorf("%q : %d %q %d octets", c.rng, res.StatusCode, res.Header.Get("Content-Range"), len(b))
		}
	}
	if _, b := get(t, "GET", u, "bytes=50000-50001"); b[0] != byte(50000%251) || b[1] != byte(50001%251) {
		t.Error("mauvais octets")
	}
	res, b := get(t, "HEAD", u, "")
	if res.ContentLength != 100_000 || len(b) != 0 || res.Header.Get("Accept-Ranges") != "bytes" || res.Header.Get("Content-Type") != "video/x-matroska" {
		t.Error("HEAD :", res.Header)
	}
	if !strings.HasPrefix(res.Header.Get("contentFeatures.dlna.org"), "DLNA.ORG_OP=01;") || res.Header.Get("transferMode.dlna.org") != "Streaming" ||
		res.Header.Get("CaptionInfo.sec") != "http://pc/m/x/f.srt" {
		t.Error("en-têtes pour la télé absents :", res.Header)
	}
	if res, _ := get(t, "POST", u, ""); res.StatusCode != 405 {
		t.Error("POST :", res.StatusCode)
	}
}

func TestJetonExpire(t *testing.T) {
	s, h, root := setup(t, 10)
	now := time.Now()
	s.now = func() time.Time { return now }
	g := grant(s, root)
	now = now.Add(Lifetime - time.Second)
	if res, _ := get(t, "GET", h.URL+g.URLPath(), ""); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	now = now.Add(time.Second)
	if res, _ := get(t, "GET", h.URL+g.URLPath(), ""); res.StatusCode != 404 {
		t.Fatal("lien expiré encore lu :", res.StatusCode)
	}
	grant(s, root)
	if len(s.grants) != 1 {
		t.Error("lien expiré gardé")
	}
}

func TestJetonNeDonneQueSonFichier(t *testing.T) {
	s, h, root := setup(t, 10)
	if err := os.WriteFile(filepath.Join(root, "autre.mkv"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := grant(s, root)
	for _, p := range []string{"/", "/m/", "/m/" + g.Token, "/m/faux/f.mkv", "/m//f.mkv", "/autre.mkv"} {
		if res, _ := get(t, "GET", h.URL+p, ""); res.StatusCode != 404 {
			t.Errorf("%s : %d", p, res.StatusCode)
		}
	}
	// Le nom ne sert à rien : c'est toujours le fichier du jeton qui est lu.
	if _, b := get(t, "GET", h.URL+"/m/"+g.Token+"/autre.mkv", ""); string(b) == "secret" {
		t.Error("autre fichier lu")
	}
}

func TestCoupureImmediate(t *testing.T) {
	s, h, root := setup(t, 32<<20)
	started := make(chan bool, 4)
	s.OnPlaying = func(b bool) { started <- b }
	g := grant(s, root)
	res, err := http.Get(h.URL + g.URLPath())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.ReadFull(res.Body, make([]byte, 1000)); err != nil {
		t.Fatal(err)
	}
	if !<-started || len(s.Playing()) != 1 {
		t.Fatal("lecture non vue")
	}
	s.Revoke(func(o *Grant) bool { return o.Device == "tel" })
	done := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, res.Body); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("le film est allé jusqu'au bout")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("lecture pas coupée")
	}
	if res, _ := get(t, "GET", h.URL+g.URLPath(), ""); res.StatusCode != 404 {
		t.Fatal(res.StatusCode)
	}
}

func TestVeilleRendueApresUnePause(t *testing.T) {
	s, h, root := setup(t, 10)
	now := time.Now()
	s.now = func() time.Time { return now }
	var on []bool
	s.OnPlaying = func(b bool) { on = append(on, b) }
	get(t, "GET", h.URL+grant(s, root).URLPath(), "")
	now = now.Add(idleAfter / 2)
	s.checkIdle()
	if slices.Contains(on, false) {
		t.Fatal("veille rendue trop tôt")
	}
	if len(s.Playing()) != 0 {
		t.Fatal("lecture finie encore montrée")
	}
	now = now.Add(idleAfter)
	s.checkIdle()
	if on[len(on)-1] {
		t.Fatal("veille jamais rendue", on)
	}
}

// Une Philips attend « video/x-mkv » : le fichier lui est servi sous ce nom, comme dans la commande envoyée.
func TestNomDuFormatPourLaTele(t *testing.T) {
	s, h, root := setup(t, 10)
	g := grant(s, root)
	g.Retype("video/x-mkv")
	if res, _ := get(t, "GET", h.URL+g.URLPath(), ""); res.Header.Get("Content-Type") != "video/x-mkv" {
		t.Fatal(res.Header.Get("Content-Type"))
	}
}

// Pour une télé : nom court et réponse simple, comme le relais du téléphone que les télés lisent.
func TestLienPourLaTele(t *testing.T) {
	s, h, root := setup(t, 10)
	g := s.Grant(&Grant{Root: root, Path: film, Mime: "video/x-matroska", Device: "tel", Video: true, TV: true})
	if !strings.HasSuffix(g.URLPath(), "/media.mkv") {
		t.Fatal(g.URLPath())
	}
	res, b := get(t, "GET", h.URL+g.URLPath(), "")
	if res.StatusCode != 200 || len(b) != 10 || !res.Close || res.Header.Get("Last-Modified") != "" || res.Header.Get("ETag") != "" {
		t.Fatal(res.StatusCode, len(b), res.Close, res.Header)
	}
}
