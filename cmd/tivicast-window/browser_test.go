package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Sans la clé, rien de ce qui agit ne répond : un site affiché dans la fenêtre n'atteint ni l'API, ni les boutons de
// la fenêtre, ni le « runtime » de Wails ; seuls les fichiers de la page restent visibles.
func TestGarde(t *testing.T) {
	b := newBrowser(t.TempDir())
	var got string
	h := b.guard(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.Path }))
	k := "/k/" + b.key
	for _, c := range []struct {
		method, path, want string // want : chemin servi, vide si refusé
	}{
		{"GET", k + "/", "/"},
		{"GET", k + "/api/state", "/api/state"},
		{"POST", k + "/api/settings", "/api/settings"},
		{"POST", k + "/window/minimise", "/window/minimise"},
		{"POST", k + "/wails/runtime", "/wails/runtime"},
		{"GET", k + "/style.css", "/style.css"},
		{"GET", "/", "/"},
		{"GET", "/style.css", "/style.css"},
		{"GET", "/wails/runtime.js", "/wails/runtime.js"},
		{"GET", "/api/state", ""},
		{"POST", "/api/settings", ""},
		{"GET", "//api/state", ""},
		{"GET", "/x/../api/state", ""},
		{"GET", "/api", "/api"}, // pas une adresse de l'API : la page n'existe pas
		{"POST", "/window/minimise", ""},
		{"GET", "/window/frame", ""},
		{"POST", "/wails/runtime", ""},
		{"GET", "/wails/eventpayload/1", ""},
		{"GET", "/wails/stream/1", ""},
		{"POST", "/style.css", ""},
		{"GET", "/k/00000000000000000000000000000000/api/state", ""},
		{"GET", k + "x/api/state", ""},
		{"GET", k + "/../api/state", ""},
	} {
		got = ""
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, "http://localhost"+c.path, nil))
		if got != c.want || (c.want == "" && w.Code != http.StatusForbidden) {
			t.Errorf("%s %s : servi %q (%d), attendu %q", c.method, c.path, got, w.Code, c.want)
		}
		if w.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s : la page peut être mise dans un cadre", c.path)
		}
	}
	if newBrowser("").key == b.key || len(b.key) != 32 {
		t.Error("clé", b.key)
	}
}
