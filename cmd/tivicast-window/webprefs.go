package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Réglages du navigateur intégré (menu « ⋮ » de sa barre), gardés dans le dossier de données
// (navigateur/reglages.json), les mêmes sous Linux, Windows et macOS. Contrat avec la page de l'appli :
//   - GET  /window/web/prefs  → {"popups": true, "clear": true}
//     popups : les fenêtres ouvertes par un script (pubs) sont bloquées et signalées (« Ouvrir quand même ») ; faux :
//     elles s'ouvrent dans la vue, comme un lien. clear : ce système sait effacer les cookies des sites.
//   - POST /window/web/prefs  {"popups": false} → les réglages à jour
//   - GET  /window/web/prefs?site=<adresse> → en plus {"site": "arte.tv", "siteBlock": false} : ce que vaut le blocage
//     sur ce site ; POST {"site": "<adresse>", "block": true} le choisit pour ce site (« Bloquer les pubs sur ce site »).
//     Sur les services gratuits payés ou soutenus par leurs pubs (Arte, Plex, ARD, ZDF), il est coupé par défaut :
//     leurs pubs sont laissées, par respect, et pour que leur lecteur marche.
//   - POST /window/web/clear  → efface les cookies des sites (les connexions), 204 ; 501 si ce système ne sait pas.
// Une vue de site lit webPrefsNow().Popups à chaque fenêtre surgissante.

type webPrefs struct {
	Popups bool            `json:"popups"`
	Sites  map[string]bool `json:"sites,omitempty"` // choix fait pour un site (vrai : bloquer)
}

// adSites : les services gratuits des sources ouvertes (internal/open), dont on laisse les pubs par défaut.
var adSites = []string{"arte.tv", "plex.tv", "ardmediathek.de", "ard.de", "zdf.de"}

// siteOf : « https://www.arte.tv/fr/… » → « arte.tv ».
func siteOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// within dit si host est site ou l'un de ses sous-domaines.
func within(host, site string) bool { return host == site || strings.HasSuffix(host, "."+site) }

// blocks dit si les fenêtres de pub sont bloquées sur la page page : le choix fait pour ce site, sinon pas sur les
// services gratuits, sinon le réglage général.
func (p webPrefs) blocks(page string) bool {
	host := siteOf(page)
	if host == "" {
		return p.Popups
	}
	best, found, block := 0, false, false
	for site, b := range p.Sites {
		if within(host, site) && len(site) > best {
			best, found, block = len(site), true, b
		}
	}
	if found {
		return block
	}
	for _, site := range adSites {
		if within(host, site) {
			return false
		}
	}
	return p.Popups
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
	answer := func(w http.ResponseWriter, page string) {
		w.Header().Set("Content-Type", "application/json")
		p := webPrefsNow()
		out := map[string]any{"popups": p.Popups, "clear": webCanClear}
		if site := siteOf(page); site != "" {
			out["site"], out["siteBlock"] = site, p.blocks(page)
		}
		_ = json.NewEncoder(w).Encode(out)
	}
	mux.HandleFunc("GET /window/web/prefs", func(w http.ResponseWriter, r *http.Request) { answer(w, r.URL.Query().Get("site")) })
	mux.HandleFunc("POST /window/web/prefs", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Popups *bool
			Site   string
			Block  *bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&q) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		p := webPrefsNow()
		if q.Popups != nil {
			p.Popups = *q.Popups
		}
		if site := siteOf(q.Site); site != "" && q.Block != nil {
			sites := map[string]bool{}
			for k, v := range p.Sites {
				if !within(site, k) && !within(k, site) { // le choix le plus récent remplace ceux du même site
					sites[k] = v
				}
			}
			if len(sites) < 500 {
				sites[site] = *q.Block
			}
			p.Sites = sites
		}
		if setWebPrefs(p) != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		answer(w, q.Site)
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
