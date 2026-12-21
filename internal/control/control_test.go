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

	"github.com/rollandostudio/tivicast-desktop/internal/engine"
)

func start(t *testing.T) (*Server, *http.Client, string) {
	t.Helper()
	// Chemin court : le nom d'un socket est limité à une centaine de caractères.
	dir, err := os.MkdirTemp("", "tvc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	e, err := engine.Start(engine.Options{Dir: dir, Log: slog.New(slog.DiscardHandler), NoAnnounce: true, AnyPort: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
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
	if !strings.HasPrefix(m, "mailto:support@rollandostudio.com?") || strings.Contains(m, "+") || strings.Contains(m, "priv") {
		t.Error(m)
	}
}
