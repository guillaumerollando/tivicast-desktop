package control

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

// longPath : le chemin tel que le programme le rend. Sous Windows, le dossier temporaire de GitHub s'écrit en forme courte
// (C:\Users\RUNNER~1\…) et le programme donne la forme longue du même dossier.
func longPath(t *testing.T, p string) string {
	t.Helper()
	l, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func start(t *testing.T) (*Server, *http.Client, string) {
	t.Helper()
	// Chemin court : le nom d'un socket est limité à une centaine de caractères.
	dir, err := os.MkdirTemp("", "tvc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	dir = longPath(t, dir)
	e, err := engine.Start(engine.Options{Dir: dir, Log: slog.New(slog.DiscardHandler), NoAnnounce: true, AnyPort: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	// Les essais ne demandent rien à TMDB.
	if err := e.Config.Update(func(c *config.Data) error { c.NoTitles = true; return nil }); err != nil {
		t.Fatal(err)
	}
	s := &Server{Engine: e, Show: func() {}, Quit: func() {}}
	if err := s.Serve(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, Client(dir), dir
}

func get(t *testing.T, c *http.Client, q string) State {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, "GET", "http://tivicast/api/state"+q, nil)
	res, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var s State
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func send(t *testing.T, c *http.Client, method, path, body string) (int, string) {
	t.Helper()
	r, _ := http.NewRequest(method, "http://tivicast"+path, strings.NewReader(body))
	res, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestFenetre(t *testing.T) {
	s, c, _ := start(t)
	st := get(t, c, "")
	if st.Status != StatusSetup || s.Engine.APIPort != 0 {
		t.Fatalf("rien ne doit être ouvert avant le premier dossier : %+v", st)
	}
	// Pas de lancement automatique réglé par un test sur la machine qui l'exécute.
	if err := s.Engine.AddFolder(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if code, body := send(t, c, "POST", "/api/folders", `{"path":"/n'existe/pas"}`); code != 404 && code != 400 || !strings.Contains(body, `"code"`) {
		t.Error(code, body)
	}
	// La fenêtre attend un changement sans interroger en boucle.
	st = get(t, c, "")
	go func() { time.Sleep(200 * time.Millisecond); s.Engine.Pairing.Start(); s.Engine.Touch() }()
	for st.Pairing == nil {
		st = get(t, c, "?after="+strconv.FormatInt(st.Version, 10))
	}
	if len(st.Pairing.Code) != 9 || st.Pairing.Size < 21 || !strings.HasPrefix(st.Pairing.Path, "M0 0h7v1h-7z") {
		t.Errorf("%+v", st.Pairing)
	}
	if code, _ := send(t, c, "DELETE", "/api/pairing", ""); code != 204 || get(t, c, "").Pairing != nil {
		t.Error("code encore affiché")
	}
	send(t, c, "POST", "/api/pause", "")
	if st = get(t, c, ""); st.Status != StatusPaused {
		t.Error(st.Status)
	}
	if code, _ := send(t, c, "POST", "/api/open/autre-chose", ""); code != 404 {
		t.Error("ouverture d'une destination inconnue :", code)
	}
	if code, _ := send(t, c, "POST", "/api/settings", `{"name":"Salon","lang":"en"}`); code != 204 {
		t.Error(code)
	}
	if st = get(t, c, ""); st.Name != "Salon" || st.Lang != "en" {
		t.Error(st.Name, st.Lang)
	}
}

func TestCollection(t *testing.T) {
	s, c, _ := start(t)
	var opened string
	s.Open = func(_, f, _ string, _ system.Play) (string, error) { opened = f; return "VLC", nil }
	films := longPath(t, t.TempDir())
	film := filepath.Join(films, "Un film.mkv")
	if err := os.WriteFile(film, []byte("pas une vraie vidéo"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(film, old, old)
	if err := s.Engine.AddFolder(films); err != nil {
		t.Fatal(err)
	}
	st := get(t, c, "")
	for len(st.Folders) == 0 || st.Folders[0].Items == 0 {
		st = get(t, c, "?after="+strconv.FormatInt(st.Version, 10))
	}
	code, body := send(t, c, "GET", "/api/catalog", "")
	var p catalog.Page
	if err := json.Unmarshal([]byte(body), &p); err != nil || code != 200 || !p.Full || len(p.Items) != 1 || p.Seq < 1 {
		t.Fatal(code, body)
	}
	if _, body = send(t, c, "GET", "/api/catalog?epoch="+p.Epoch+"&since="+strconv.FormatInt(p.Seq, 10), ""); !strings.Contains(body, `"items":[]`) {
		t.Error("rien n'a changé :", body)
	}
	if code, _ := send(t, c, "POST", "/api/watch/"+p.Items[0].ID, ""); code != 200 || opened != film {
		t.Error(code, opened)
	}
	if code, _ := send(t, c, "POST", "/api/settings", `{"player":"/bin/sh"}`); code != 400 {
		t.Error("programme quelconque accepté :", code)
	}
	var shown string
	s.Reveal = func(p string, dir bool) error { shown = p + map[bool]string{true: " dossier"}[dir]; return nil }
	id := st.Folders[0].ID
	for body, want := range map[string]string{`{"id":"` + p.Items[0].ID + `"}`: film, `{"folder":"` + id + `"}`: films + " dossier",
		`{"folder":"` + id + `","dir":".."}`: "", `{"folder":"` + id + `","dir":"absent"}`: "", `{"folder":"x"}`: ""} {
		shown = ""
		if code, _ := send(t, c, "POST", "/api/reveal", body); shown != want || (code == 204) != (want != "") {
			t.Error(body, code, shown)
		}
	}
	if code, _ := send(t, c, "POST", "/api/settings", `{"lang":""}`); code != 204 || get(t, c, "").Chosen != "" {
		t.Error("langue automatique refusée")
	}
	for _, id := range []string{"inconnu", "..%2F..%2Fetc%2Fpasswd"} {
		if code, _ := send(t, c, "POST", "/api/watch/"+id, ""); code != 404 {
			t.Error(id, code)
		}
		if code, _ := send(t, c, "GET", "/api/thumbs/"+id, ""); code != 404 {
			t.Error(id, code)
		}
	}
}

func TestMailSansDonneePersonnelle(t *testing.T) {
	s, _, _ := start(t)
	films := filepath.Join(t.TempDir(), "Mes films privés")
	if err := os.Mkdir(films, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Engine.AddFolder(films); err != nil {
		t.Fatal(err)
	}
	m := s.bugMail()
	if !strings.HasPrefix(m, "mailto:support@rollandostudio.com?") || strings.Contains(m, "+") || strings.Contains(m, "films%20priv") || strings.Contains(m, "Mes%20films") {
		t.Error(m)
	}
}

// La couleur et le noir intégral sont réservés au pack soutien, comme sur le téléphone ; sans lui, rien ne change.
func TestPersonnalisationDuPack(t *testing.T) {
	s, c, _ := start(t)
	if code, _ := send(t, c, "POST", "/api/settings", `{"accent":"mint"}`); code != http.StatusForbidden {
		t.Fatal("accepté sans le pack", code)
	}
	s.Engine.Pack.Linked = func(string) bool { return true }
	s.Engine.Pack.FromPhone("telephone", true)
	if code, b := send(t, c, "POST", "/api/settings", `{"accent":"mint","oled":true}`); code >= 300 {
		t.Fatal(code, b)
	}
	if code, _ := send(t, c, "POST", "/api/settings", `{"accent":"vert-pomme"}`); code != http.StatusBadRequest {
		t.Fatal("couleur inconnue acceptée", code)
	}
	if l := get(t, c, "").Look; !l.Pack || l.Accent != "mint" || !l.Oled {
		t.Fatalf("%+v", l)
	}
}
