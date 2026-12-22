package profiles

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// AgeOf rend l'âge conseillé d'une classification, quel que soit le pays (comme Profiles.ageOf du téléphone) : « 12 »,
// « -12 », « FSK 16 », « PG-13 », « TV-14 », « TP », « U », « G » (tous publics : 0), « PG » (7), « R », « TV-MA »
// (17)… -1 : inconnu.
func AgeOf(cert string) int {
	c := strings.ToUpper(strings.TrimSpace(cert))
	switch c {
	case "", "NR", "NOT RATED", "UNRATED", "E", "EXEMPT":
		return -1
	case "TP", "U", "G", "TV-G", "TV-Y", "AL", "T", "L", "ATP", "TOUS PUBLICS", "A", "ALL", "BTL", "S", "K-3":
		return 0
	case "PG", "TV-PG", "TV-Y7", "TV-Y7-FV", "UC", "M":
		return 7
	case "R", "TV-MA", "NC-17", "MA15+":
		return 17
	case "X", "XXX", "R18+", "R21":
		return 18
	}
	if m := digits.FindString(c); m != "" {
		if n, _ := strconv.Atoi(m); n <= 21 {
			return n
		}
	}
	return -1
}

var digits = regexp.MustCompile(`\d{1,2}`)

// Strictest : le plus strict de la classification du pays et de celle des États-Unis (la française met presque tout en
// « tous publics ») ; aucune des deux : -1.
func Strictest(here, us string) int { return max(AgeOf(here), AgeOf(us)) }

// Title est un film ou une série reconnu par TMDB.
type Title struct {
	ID     int
	Series bool
}

// Key : « m123 » pour un film, « s456 » pour une série (comme la fenêtre).
func (t Title) Key() string {
	if t.Series {
		return "s" + strconv.Itoa(t.ID)
	}
	return "m" + strconv.Itoa(t.ID)
}

// Fetch demande la classification d'un titre (pays de la langue, États-Unis ; rien : pas de classification). Une erreur :
// on réessaiera.
type Fetch func(ctx context.Context, t Title) (here, us string, err error)

type age struct {
	Age int   `json:"age"` // -1 : pas de classification
	At  int64 `json:"at"`
}

// keepAge : TMDB demande de ne pas garder ses données plus de six mois.
const keepAge = 90 * 24 * time.Hour

// AgeBook garde l'âge conseillé de chaque titre reconnu, demandé une fois à TMDB (seulement s'il y a un profil enfant).
type AgeBook struct {
	path    string
	mu      sync.Mutex
	ages    map[string]age
	rev     int64
	running bool
	// OnChange est appelé quand des âges sont arrivés.
	OnChange func()
}

// OpenAges relit les âges gardés.
func OpenAges(path string) *AgeBook {
	b := &AgeBook{path: path, ages: map[string]age{}, rev: time.Now().UnixMilli(), OnChange: func() {}}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &b.ages)
	}
	if b.ages == nil {
		b.ages = map[string]age{}
	}
	return b
}

// All rend l'âge de chaque titre connu (« m123 » → 12 ; -1 : pas de classification).
func (b *AgeBook) All() map[string]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]int, len(b.ages))
	old := time.Now().Add(-keepAge).UnixMilli()
	for k, a := range b.ages {
		if a.At > old {
			out[k] = a.Age
		}
	}
	return out
}

// Rev change quand des âges arrivent.
func (b *AgeBook) Rev() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strconv.FormatInt(b.rev, 36)
}

// Fill demande en arrière-plan l'âge des titres qui n'en ont pas encore (un seul passage à la fois).
func (b *AgeBook) Fill(ctx context.Context, list []Title, fetch Fetch) {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		return
	}
	old := time.Now().Add(-keepAge).UnixMilli()
	todo := []Title{}
	for _, t := range list {
		if a, ok := b.ages[t.Key()]; !ok || a.At <= old {
			todo = append(todo, t)
		}
	}
	if len(todo) == 0 {
		b.mu.Unlock()
		return
	}
	b.running = true
	b.mu.Unlock()
	go b.fill(ctx, todo, fetch)
}

func (b *AgeBook) fill(ctx context.Context, todo []Title, fetch Fetch) {
	defer func() {
		b.mu.Lock()
		b.running = false
		b.mu.Unlock()
	}()
	got := 0
	tell := func() {
		if got == 0 {
			return
		}
		b.mu.Lock()
		b.rev++
		raw, err := json.Marshal(b.ages)
		b.mu.Unlock()
		if err == nil {
			_ = config.WriteFile(b.path, raw)
		}
		got = 0
		b.OnChange()
	}
	for i, t := range todo {
		if ctx.Err() != nil {
			break
		}
		here, us, err := fetch(ctx, t)
		if err != nil {
			break // réseau coupé, affiches coupées : on réessaiera au prochain passage
		}
		b.mu.Lock()
		b.ages[t.Key()] = age{Strictest(here, us), time.Now().UnixMilli()}
		b.mu.Unlock()
		got++
		if (i+1)%40 == 0 {
			tell()
		}
	}
	tell()
}
