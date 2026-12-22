package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.0.1", "1.0.0", true},
		{"1.1.0", "1.0.9", true},
		{"2.0.0", "1.99.99", true},
		{"1.10.0", "1.9.0", true},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "1.0.1", false},
		{"v1.2.0", "1.1.0", true},
		{"1.2", "1.1.0", false},
		{"x.y.z", "1.0.0", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestEnabled(t *testing.T) {
	for v, want := range map[string]bool{"1.0.0": true, "0.1.0-dev": false, "0.1.0-dev+abc": false, "": false, "dev": false} {
		if Enabled(v) != want {
			t.Errorf("Enabled(%q) != %v", v, want)
		}
	}
}

// github répond comme l'API de GitHub, et compte les demandes.
func github(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.Header.Get("User-Agent") == "" {
			t.Error("pas de User-Agent : GitHub refuserait")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func TestCheckAndDismiss(t *testing.T) {
	srv, _ := github(t, 200, `{"tag_name":"v1.2.0","draft":false,"prerelease":false}`)
	dir := t.TempDir()
	c := New(dir, "1.0.0")
	c.URL = srv.URL
	changes := 0
	c.OnChange = func() { changes++ }
	if c.Newer() != "" {
		t.Fatal("une version annoncée avant toute demande")
	}
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.Newer() != "1.2.0" || changes != 1 {
		t.Fatalf("Newer = %q, changements %d", c.Newer(), changes)
	}
	// Relue au lancement suivant.
	if v := New(dir, "1.0.0").Newer(); v != "1.2.0" {
		t.Fatalf("après relance : %q", v)
	}
	// Déjà installée : rien à dire.
	if v := New(dir, "1.2.0").Newer(); v != "" {
		t.Fatalf("version courante annoncée : %q", v)
	}
	// Message fermé : il ne revient pas pour cette version, même après relance.
	if err := c.Dismiss("1.2.0"); err != nil {
		t.Fatal(err)
	}
	if c.Newer() != "" || New(dir, "1.0.0").Newer() != "" {
		t.Fatal("le message fermé revient")
	}
	// Une version encore plus récente le refait paraître.
	srv2, _ := github(t, 200, `{"tag_name":"v1.3.0"}`)
	c.URL = srv2.URL
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.Newer() != "1.3.0" {
		t.Fatalf("nouvelle version après fermeture : %q", c.Newer())
	}
}

func TestCheckIgnores(t *testing.T) {
	for name, body := range map[string]string{
		"préversion": `{"tag_name":"v2.0.0-rc1","prerelease":true}`,
		"brouillon":  `{"tag_name":"v2.0.0","draft":true}`,
		"étiquette":  `{"tag_name":"nightly"}`,
	} {
		srv, _ := github(t, 200, body)
		c := New(t.TempDir(), "1.0.0")
		c.URL = srv.URL
		if err := c.Check(context.Background()); err != nil {
			t.Fatal(name, err)
		}
		if c.Newer() != "" {
			t.Errorf("%s annoncée : %q", name, c.Newer())
		}
	}
	// Aucune version publiée : pas une erreur, et on attend le lendemain.
	srv, _ := github(t, 404, `{"message":"Not Found"}`)
	c := New(t.TempDir(), "1.0.0")
	c.URL = srv.URL
	if err := c.Check(context.Background()); err != nil || c.Newer() != "" {
		t.Fatalf("404 : %v %q", err, c.Newer())
	}
	if c.wait() < Every-time.Minute {
		t.Fatalf("redemandé trop tôt après un 404 : %v", c.wait())
	}
	// Limite de GitHub atteinte : une erreur, rien de retenu.
	srv, _ = github(t, 403, `{}`)
	c = New(t.TempDir(), "1.0.0")
	c.URL = srv.URL
	if c.Check(context.Background()) == nil {
		t.Fatal("403 accepté")
	}
}

func TestOncePerDay(t *testing.T) {
	srv, n := github(t, 200, `{"tag_name":"v1.0.0"}`)
	dir := t.TempDir()
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	c := New(dir, "1.0.0")
	c.URL, c.Now = srv.URL, func() time.Time { return now }
	if c.wait() != 0 {
		t.Fatal("jamais demandé : il faut demander tout de suite")
	}
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	c2 := New(dir, "1.0.0")
	c2.Now = func() time.Time { return now.Add(3 * time.Hour) }
	if w := c2.wait(); w != 21*time.Hour {
		t.Fatalf("relancé 3 h après : attente %v, il faut 21 h", w)
	}
	c2.Now = func() time.Time { return now.Add(25 * time.Hour) }
	if c2.wait() != 0 {
		t.Fatal("plus d'un jour après : il faut redemander")
	}
	c2.Now = func() time.Time { return now.Add(-48 * time.Hour) } // horloge reculée
	if c2.wait() != 0 {
		t.Fatal("horloge reculée : il faut redemander plutôt qu'attendre des jours")
	}
	if n.Load() != 1 {
		t.Fatalf("%d demandes", n.Load())
	}
}

func TestDevNeverAsks(t *testing.T) {
	srv, n := github(t, 200, `{"tag_name":"v9.0.0"}`)
	c := New(t.TempDir(), "0.1.0-dev")
	c.URL = srv.URL
	c.Start()
	defer c.Close()
	time.Sleep(100 * time.Millisecond)
	if n.Load() != 0 || c.Newer() != "" {
		t.Fatalf("version de développement : %d demandes, %q", n.Load(), c.Newer())
	}
}

func TestStartAsksOnce(t *testing.T) {
	srv, n := github(t, 200, `{"tag_name":"v1.1.0"}`)
	c := New(t.TempDir(), "1.0.0")
	c.URL = srv.URL
	got := make(chan struct{}, 1)
	c.OnChange = func() { got <- struct{}{} }
	c.Start()
	defer c.Close()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("pas de demande au lancement")
	}
	time.Sleep(100 * time.Millisecond)
	if n.Load() != 1 || c.Newer() != "1.1.0" {
		t.Fatalf("%d demandes, %q", n.Load(), c.Newer())
	}
}
