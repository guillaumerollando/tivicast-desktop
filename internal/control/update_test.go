package control

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/update"
)

// Une version plus récente publiée paraît dans l'état ; fermée, elle n'y est plus.
func TestUpdateNotice(t *testing.T) {
	s, c, dir := start(t)
	if st := get(t, c, ""); st.Update != "" {
		t.Fatal("version de développement : rien à annoncer, et rien demandé", st.Update)
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v1.4.0"}`))
	}))
	defer gh.Close()
	u := update.New(dir, "1.0.0")
	u.URL = gh.URL
	s.update = u
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := get(t, c, ""); st.Update != "1.4.0" {
		t.Fatalf("annonce : %q", st.Update)
	}
	if code, body := send(t, c, "POST", "/api/update/dismiss", `{"version":"1.4.0"}`); code != http.StatusNoContent {
		t.Fatal(code, body)
	}
	if st := get(t, c, ""); st.Update != "" {
		t.Fatalf("revenue après fermeture : %q", st.Update)
	}
	if code, _ := send(t, c, "POST", "/api/update/dismiss", `pas du json`); code != http.StatusBadRequest {
		t.Fatal("demande illisible acceptée", code)
	}
}
