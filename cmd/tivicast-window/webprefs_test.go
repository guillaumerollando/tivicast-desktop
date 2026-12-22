package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Réglages du navigateur : bloquer les fenêtres de pub par défaut, réglage gardé d'un lancement à l'autre.
func TestWebPrefs(t *testing.T) {
	dir := t.TempDir()
	get := func(mux *http.ServeMux) map[string]any {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/window/web/prefs", nil))
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	mux := http.NewServeMux()
	webPrefsRoutes(mux, dir)
	if m := get(mux); m["popups"] != true {
		t.Fatalf("par défaut : %v", m)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/window/web/prefs", strings.NewReader(`{"Popups":false}`)))
	if w.Code != 200 || webPrefsNow().Popups {
		t.Fatalf("réglage refusé : %d %s", w.Code, w.Body)
	}
	again := http.NewServeMux() // relancement : relu du fichier
	webPrefsRoutes(again, dir)
	if m := get(again); m["popups"] != false {
		t.Fatalf("réglage perdu : %v", m)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/window/web/prefs", strings.NewReader(`pas du json`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("mauvaise demande : %d", w.Code)
	}
}
