package history

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// Les épisodes d'une série vue dans le navigateur, tels que ses pages les montrent (liens « Épisode 2 », liste de la
// saison) : de quoi revenir à un épisode d'avant ou passer au suivant depuis « Reprendre ». Ce n'est pas de l'historique
// (rien de personnel : ce que le site publie), donc un seul fichier pour tous les profils, jamais envoyé aux téléphones.

// WebEp : un épisode, et la page où il se regarde.
type WebEp struct {
	URL     string `json:"url"`
	Title   string `json:"title,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"ep"`
}

type showList struct {
	At  int64   `json:"at"`
	Eps []WebEp `json:"eps"`
}

const (
	maxShows = 100
	maxEps   = 400
)

// SeriesID : la série d'une page, son site et son nom (« arte.tv|blood ») ; vide sans nom de série.
func SeriesID(page, series string) string {
	u, err := url.Parse(page)
	name := strings.ToLower(strings.Join(strings.Fields(series), " "))
	if err != nil || u.Host == "" || name == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") + "|" + name
}

func (s *Store) showsFile() string { return filepath.Join(s.dir, "episodes-web.json") }

// loadShows lit les listes au premier besoin. À appeler avec le verrou.
func (s *Store) loadShows() map[string]showList {
	if s.shows != nil {
		return s.shows
	}
	s.shows = map[string]showList{}
	if raw, err := os.ReadFile(s.showsFile()); err == nil {
		_ = json.Unmarshal(raw, &s.shows)
	}
	return s.shows
}

// SetEpisodes complète la liste d'une série avec ce qu'une page en montre (une page n'en montre souvent qu'une partie).
func (s *Store) SetEpisodes(id string, list []WebEp) {
	if id == "" || len(list) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.loadShows()
	by := map[string]WebEp{}
	for _, e := range all[id].Eps {
		by[e.URL] = e
	}
	for _, e := range list {
		if e.URL != "" && e.Episode > 0 {
			by[e.URL] = e
		}
	}
	// Un même épisode sous deux adresses (« ?autoplay », autre langue) : la dernière vue l'emporte.
	seen := map[[2]int]bool{}
	eps := make([]WebEp, 0, len(by))
	for _, e := range list {
		seen[[2]int{e.Season, e.Episode}] = true
	}
	for _, e := range by {
		if seen[[2]int{e.Season, e.Episode}] && !contains(list, e.URL) {
			continue
		}
		eps = append(eps, e)
	}
	sort.Slice(eps, func(i, j int) bool {
		a, b := eps[i], eps[j]
		return a.Season < b.Season || a.Season == b.Season && (a.Episode < b.Episode || a.Episode == b.Episode && a.URL < b.URL)
	})
	if len(eps) > maxEps {
		eps = eps[:maxEps]
	}
	all[id] = showList{At: time.Now().UnixMilli(), Eps: eps}
	if len(all) > maxShows {
		old, at := "", int64(-1)
		for k, v := range all {
			if at < 0 || v.At < at {
				old, at = k, v.At
			}
		}
		delete(all, old)
	}
	if raw, err := json.Marshal(all); err == nil {
		_ = config.WriteFile(s.showsFile(), raw)
	}
}

func contains(list []WebEp, u string) bool {
	for _, e := range list {
		if e.URL == u {
			return true
		}
	}
	return false
}

// Episodes rend la liste connue d'une série, dans l'ordre (saison, épisode).
func (s *Store) Episodes(id string) []WebEp {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]WebEp(nil), s.loadShows()[id].Eps...)
}

// AllEpisodes rend toutes les listes connues, par série.
func (s *Store) AllEpisodes() map[string][]WebEp {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]WebEp{}
	for k, v := range s.loadShows() {
		out[k] = append([]WebEp(nil), v.Eps...)
	}
	return out
}
