package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// Réglages du navigateur intégré (menu « ⋮ » de sa barre), gardés dans le dossier de données
// (navigateur/reglages.json), les mêmes sous Linux, Windows et macOS. Contrat avec la page de l'appli :
//   - GET  /window/web/prefs  → {"popups": true, "clear": true}
//     popups : les fenêtres ouvertes par un script (pubs) sont bloquées et signalées (« Ouvrir quand même ») ; faux :
//     elles s'ouvrent dans la vue, comme un lien. clear : ce système sait effacer les cookies des sites.
//   - POST /window/web/prefs  {"popups": false} → les réglages à jour
//   - POST /window/web/clear  → efface les cookies des sites (les connexions), 204 ; 501 si ce système ne sait pas.
// Une vue de site lit webPrefsNow().Popups à chaque fenêtre surgissante.

type webPrefs struct {
	Popups bool `json:"popups"`
}

var prefs struct {
	mu   sync.Mutex
	path string
	now  webPrefs
	read bool
}

// webPrefsNow : les réglages en cours (bloquer les fenêtres de pub par défaut).
func webPrefsNow() webPrefs {
	prefs.mu.Lock()
	defer prefs.mu.Unlock()
	if !prefs.read {
		prefs.read = true
		prefs.now = webPrefs{Popups: true}
		if b, err := os.ReadFile(prefs.path); err == nil && prefs.path != "" {
			_ = json.Unmarshal(b, &prefs.now)
		}
	}
	return prefs.now
}

func setWebPrefs(p webPrefs) error {
	prefs.mu.Lock()
	defer prefs.mu.Unlock()
	prefs.now, prefs.read = p, true
	if prefs.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(prefs.path), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(p)
	tmp := prefs.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, prefs.path)
}

// webPrefsRoutes : dir, le dossier de données de la fenêtre.
func webPrefsRoutes(mux *http.ServeMux, dir string) {
	prefs.mu.Lock()
	prefs.path, prefs.read = filepath.Join(dir, "navigateur", "reglages.json"), false
	prefs.mu.Unlock()
	answer := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		p := webPrefsNow()
		_ = json.NewEncoder(w).Encode(map[string]any{"popups": p.Popups, "clear": webCanClear})
	}
	mux.HandleFunc("GET /window/web/prefs", func(w http.ResponseWriter, _ *http.Request) { answer(w) })
	mux.HandleFunc("POST /window/web/prefs", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Popups *bool }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&q) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		p := webPrefsNow()
		if q.Popups != nil {
			p.Popups = *q.Popups
		}
		if setWebPrefs(p) != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		answer(w)
	})
	mux.HandleFunc("POST /window/web/clear", func(w http.ResponseWriter, _ *http.Request) {
		if !webCanClear {
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		if !webClearCookies() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
