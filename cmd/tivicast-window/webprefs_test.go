package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// Pubs par site : laissées par défaut sur les services gratuits (Arte, Plex, ARD, ZDF), sinon le réglage général ;
// « Bloquer les pubs sur ce site » l'emporte pour ce site et ses sous-domaines.
func TestPubsParSite(t *testing.T) {
	p := webPrefs{Popups: true}
	if p.blocks("https://www.arte.tv/fr/videos/1/") || p.blocks("https://watch.plex.tv/movie/x") || !p.blocks("https://streaming.test/") {
		t.Fatal("par défaut")
	}
	mux := http.NewServeMux()
	webPrefsRoutes(mux, t.TempDir())
	_ = setWebPrefs(webPrefs{Popups: true})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/window/web/prefs", strings.NewReader(`{"Site":"https://www.arte.tv/fr/","Block":true}`)))
	if w.Code != 200 || !webPrefsNow().blocks("https://www.arte.tv/de/") || !webPrefsNow().blocks("https://api.arte.tv/") {
		t.Fatalf("choix pour Arte : %d %s", w.Code, w.Body)
	}
	if webPrefsNow().blocks("https://watch.plex.tv/") {
		t.Error("le choix d'Arte vaut pour Plex")
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/window/web/prefs?site="+url.QueryEscape("https://www.arte.tv/fr/"), nil))
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	if m["site"] != "arte.tv" || m["siteBlock"] != true {
		t.Error(m)
	}
	_ = setWebPrefs(webPrefs{Popups: true})
}
