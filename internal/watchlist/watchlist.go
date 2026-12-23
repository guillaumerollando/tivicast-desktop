// Package watchlist : « À voir », les films et séries mis de côté pour plus tard, comme sur le téléphone (Watchlist.kt).
// Le même pour toutes les sources : un titre est retenu par son identifiant TMDB quand on le connaît (« movie:27205 »,
// « show:1399 »), sinon par la clé de sa tuile (« k:… »). Ce qu'il faut pour le montrer (titre, année, affiche) est gardé
// avec lui : un titre qu'aucune source ne donne plus reste dans la liste, marqué « plus disponible ».
//
// Une liste par profil (clé "" : le profil de départ), en commun avec les téléphones reliés (POST /v1/watchlist), qui la
// recopient sur leur télé. Chaque changement est daté (At) et un retrait est gardé (Gone) : en réunissant deux listes, le
// changement le plus récent gagne, et un titre retiré d'un côté ne revient pas de l'autre.
package watchlist

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// File : les listes, dans le dossier de données.
const File = "a-voir.json"

const (
	forget    = 365 * 24 * time.Hour // un retrait plus vieux qu'un an est oublié
	maxList   = 2000                 // titres par profil, retraits compris
	maxText   = 300
	maxLists  = 60
	maxPoster = 1000
)

// Entry : un titre mis de côté, au format du téléphone. Added : date de l'ajout (l'ordre de la rangée) ; At : dernier
// changement (ajout ou retrait), en millisecondes ; Gone : retiré.
type Entry struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Year   int    `json:"year,omitempty"`
	Poster string `json:"poster,omitempty"`
	Series bool   `json:"series"`
	Type   string `json:"type,omitempty"` // « movie » ou « show » (le contrat de Contrechamp)
	TMDB   int    `json:"tmdb,omitempty"`
	Key    string `json:"key,omitempty"`
	Added  int64  `json:"added"`
	At     int64  `json:"at"`
	Gone   bool   `json:"gone,omitempty"`
}

// IDOf : « movie:27205 » quand on connaît le titre TMDB, sinon « k: » et la clé de la tuile.
func IDOf(typ string, tmdb int, key string) string {
	if (typ == "movie" || typ == "show") && tmdb > 0 {
		return typ + ":" + strconv.Itoa(tmdb)
	}
	return "k:" + key
}

var (
	validID      = regexp.MustCompile(`^(movie|show):[1-9][0-9]{0,9}$|^k:.{1,600}$`).MatchString
	validProfile = regexp.MustCompile(`^[A-Za-z0-9_-]{0,40}$`).MatchString
)

func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// clean garde ce qui est lisible (identifiant sûr, textes bornés), sans doublon.
func clean(l []Entry) []Entry {
	out := make([]Entry, 0, len(l))
	seen := map[string]bool{}
	for _, e := range l {
		if !validID(e.ID) || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		e.Title, e.Key = cut(e.Title, maxText), cut(e.Key, 600)
		if e.Type != "movie" && e.Type != "show" {
			e.Type, e.TMDB = "", 0
		}
		if e.TMDB < 0 {
			e.TMDB = 0
		}
		// L'affiche est gardée telle quelle (même une adresse propre au téléphone, content://) : la retoucher ferait perdre
		// la sienne au téléphone à la fusion (même date : la version du PC gagne). La fenêtre ne l'affiche jamais.
		if len(e.Poster) > maxPoster {
			e.Poster = ""
		}
		out = append(out, e)
	}
	return out
}

// Merge réunit deux listes : pour chaque titre, le changement le plus récent gagne (à égalité, celui de b) ; les retraits
// de plus d'un an (now, en millisecondes) sont oubliés. Les derniers ajoutés d'abord.
func Merge(a, b []Entry, now int64) []Entry {
	by := map[string]Entry{}
	order := []string{}
	for _, e := range append(slices.Clone(a), b...) {
		o, ok := by[e.ID]
		if !ok {
			order = append(order, e.ID)
		}
		if !ok || e.At >= o.At {
			by[e.ID] = e
		}
	}
	out := make([]Entry, 0, len(order))
	for _, id := range order {
		if e := by[id]; !e.Gone || now-e.At < forget.Milliseconds() {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(x, y Entry) int {
		switch {
		case x.Added > y.Added:
			return -1
		case x.Added < y.Added:
			return 1
		}
		return 0
	})
	if len(out) > maxList {
		out = out[:maxList]
	}
	return out
}

// Visible : la liste sans les retraits.
func Visible(l []Entry) []Entry {
	out := []Entry{}
	for _, e := range l {
		if !e.Gone {
			out = append(out, e)
		}
	}
	return out
}

// Store garde les listes de ce PC.
type Store struct {
	mu    sync.Mutex
	path  string
	log   *slog.Logger
	lists map[string][]Entry
	rev   int64
	// OnChange : quelque chose a changé (la fenêtre se redessine). OnPhones : les téléphones reliés doivent relire.
	OnChange func()
	OnPhones func()
}

// Open relit les listes gardées dans dir.
func Open(dir string, log *slog.Logger) *Store {
	if log == nil {
		log = slog.Default()
	}
	s := &Store{path: filepath.Join(dir, File), log: log, lists: map[string][]Entry{}, rev: time.Now().UnixMilli(), OnChange: func() {}, OnPhones: func() {}}
	if b, err := os.ReadFile(s.path); err == nil {
		var f map[string][]Entry
		if json.Unmarshal(b, &f) == nil {
			for p, l := range f {
				if validProfile(p) {
					s.lists[p] = clean(l)
				}
			}
		} else {
			log.Warn("« À voir » illisible, mis de côté")
			_ = os.Rename(s.path, s.path+".illisible")
		}
	}
	return s
}

// Rev change à chaque changement (la fenêtre relit la liste).
func (s *Store) Rev() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rev
}

func (s *Store) saveLocked() error {
	s.rev++
	b, err := json.Marshal(s.lists)
	if err != nil {
		return err
	}
	return config.WriteFile(s.path, b)
}

// All : toutes les listes, retraits compris (pour les téléphones).
func (s *Store) All() map[string][]Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string][]Entry, len(s.lists))
	for p, l := range s.lists {
		out[p] = slices.Clone(l)
	}
	return out
}

// List : la liste du profil, sans les retraits.
func (s *Store) List(profile string) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Visible(s.lists[profile])
}

// FromPhone réunit les listes d'un téléphone avec celles d'ici et rend toutes les listes réunies. Rend vrai si une liste
// d'ici a changé (les autres téléphones reliés la relisent).
func (s *Store) FromPhone(theirs map[string][]Entry) (map[string][]Entry, bool, error) {
	now := time.Now().UnixMilli()
	s.mu.Lock()
	changed := false
	for p, l := range theirs {
		if !validProfile(p) || (len(s.lists) >= maxLists && s.lists[p] == nil) {
			continue
		}
		m := Merge(s.lists[p], clean(l), now)
		if !slices.Equal(m, s.lists[p]) {
			s.lists[p], changed = m, true
		}
	}
	var err error
	if changed {
		err = s.saveLocked()
	}
	s.mu.Unlock()
	if changed {
		s.OnChange()
		s.OnPhones()
	}
	return s.All(), changed, err
}

// Set met un titre de côté (on) ou l'en retire, pour le profil choisi dans la fenêtre. Le titre est retrouvé par son
// identifiant (e.ID, calculé par la fenêtre comme IDOf).
func (s *Store) Set(profile string, e Entry, on bool) error {
	if !validProfile(profile) {
		return ErrInvalid
	}
	l := clean([]Entry{e})
	if len(l) == 0 {
		return ErrInvalid
	}
	e = l[0]
	now := time.Now().UnixMilli()
	s.mu.Lock()
	cur := s.lists[profile]
	old := slices.IndexFunc(cur, func(x Entry) bool { return x.ID == e.ID })
	at := now
	if old >= 0 {
		at = max(now, cur[old].At+1)
	}
	if on {
		e.Added, e.At, e.Gone = now, at, false
	} else {
		if old < 0 {
			s.mu.Unlock()
			return nil
		}
		e = cur[old]
		e.At, e.Gone = at, true
	}
	s.lists[profile] = Merge(cur, []Entry{e}, now)
	err := s.saveLocked()
	s.mu.Unlock()
	s.OnChange()
	s.OnPhones()
	return err
}

// ErrInvalid : titre ou profil illisible.
var ErrInvalid = apierr.BadRequest
