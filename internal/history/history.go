// Package history : où l'on en est de chaque vidéo, en commun avec les téléphones reliés. Par vidéo, le relevé le plus
// récent gagne ; mêmes règles de reprise que l'appli (Resume.kt).
//
// Chaque profil de la famille (internal/profiles) a son historique, donc son « Reprendre » et ses « vu », comme sur le
// téléphone. Celui du profil de départ garde le fichier d'avant les profils ; la fenêtre montre celui du profil choisi sur
// ce PC (Use), et chaque téléphone échange celui du profil qui lui correspond (MergeFor).
package history

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// Entry est le relevé d'une vidéo. Sa clé : « pc:<identifiant> » pour une vidéo de ce PC, « smb:<ordinateur>/<chemin> » pour
// un disque réseau, sinon son adresse.
type Entry struct {
	Key  string  `json:"key"`
	Pos  float64 `json:"pos"`
	Dur  float64 `json:"dur"`
	Done bool    `json:"done,omitempty"`
	At   int64   `json:"at"`
	// Title et Poster : de quoi la montrer sans connaître la source.
	Title  string `json:"title,omitempty"`
	Poster string `json:"poster,omitempty"`
	// Vidéo d'un site, lancée depuis le navigateur : Key est l'adresse de sa page, celle qu'on rouvre pour reprendre.
	// Series, Season, Episode : la série et l'épisode, quand la page les dit (Season 0 : saison inconnue). Started : lancée,
	// donc dans « Reprendre » même sans position connue (lecteur du PC qui ne la dit pas) ; « Retirer » l'efface.
	Web     bool   `json:"web,omitempty"`
	Series  string `json:"series,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"ep,omitempty"`
	Started bool   `json:"started,omitempty"`
	// Removed : retirée de « Reprendre » (« Retirer », « Série terminée »), sur ce PC ou sur un téléphone, à la date At.
	// Daté comme un relevé, il passe d'un appareil à l'autre comme les autres : le plus récent gagne. Un relevé de lecture
	// plus récent (relancée) la remet. Un appareil d'avant ce champ voit une vidéo revenue au début (Pos 0), donc hors de
	// « Reprendre » elle aussi.
	Removed bool `json:"removed,omitempty"`
	// Link : un lien direct lu sur un téléphone (vidéo envoyée par une autre appli, lien collé), que ce PC peut lire
	// lui-même ; dans « Reprendre » comme sur le téléphone, même sans source connue ici.
	Link bool `json:"link,omitempty"`
}

const (
	limit   = 2000
	maxKey  = 4096
	begun   = 30.0 // moins, on n'avait fait que regarder le début
	rewind  = 5.0
	delay   = 5 * time.Second
	maxText = 300
)

// Main est le profil de départ.
const Main = ""

// ValidProfile : un identifiant de profil sûr pour un nom de fichier (ceux du téléphone : 8 caractères d'un UUID).
var ValidProfile = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`).MatchString

// Finished : vue, ou arrêtée pendant le générique.
func (e Entry) Finished() bool {
	return e.Done || e.Dur > 60 && e.Pos >= e.Dur-min(300, e.Dur*.08)
}

// Resume rend où reprendre, en secondes ; 0 : au début.
func (e Entry) Resume() float64 {
	if e.Finished() || e.Pos < begun {
		return 0
	}
	return e.Pos - rewind
}

// book est l'historique d'un profil.
type book struct {
	file string
	all  map[string]Entry
	save *time.Timer
	gone bool // profil supprimé : plus rien n'est écrit
}

// Store garde l'historique de chaque profil.
type Store struct {
	dir   string
	mu    sync.Mutex
	books map[string]*book
	here  string // profil choisi sur ce PC
	rev   int64
	shows map[string]showList // épisodes des séries des sites (episodes.go), lus au premier besoin
}

// Open lit l'historique gardé dans dir. Le profil choisi est celui de départ jusqu'à Use.
func Open(dir string) *Store {
	s := &Store{dir: dir, books: map[string]*book{}, rev: time.Now().UnixMilli()}
	s.book(Main)
	return s
}

func fileOf(profile string) string {
	if profile == Main {
		return "historique.json"
	}
	return "historique-" + profile + ".json"
}

// book rend l'historique d'un profil, lu au premier besoin. À appeler avec le verrou.
func (s *Store) book(profile string) *book {
	if profile != Main && !ValidProfile(profile) {
		profile = Main
	}
	if b := s.books[profile]; b != nil {
		return b
	}
	b := &book{file: filepath.Join(s.dir, fileOf(profile)), all: map[string]Entry{}}
	raw, err := os.ReadFile(b.file)
	var l []Entry
	if err == nil && json.Unmarshal(raw, &l) == nil {
		for _, e := range l {
			b.all[e.Key] = e
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		_ = os.Rename(b.file, b.file+".illisible")
	}
	s.books[profile] = b
	return b
}

// Use choisit le profil montré par la fenêtre de ce PC.
func (s *Store) Use(profile string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if profile != Main && !ValidProfile(profile) {
		profile = Main
	}
	if s.here != profile {
		s.here = profile
		s.rev++
	}
}

// Here rend le profil choisi sur ce PC.
func (s *Store) Here() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.here
}

// Drop efface l'historique d'un profil supprimé (jamais celui de départ).
func (s *Store) Drop(profile string) {
	if profile == Main || !ValidProfile(profile) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.books[profile]; b != nil {
		b.gone = true
		if b.save != nil {
			b.save.Stop()
		}
	}
	delete(s.books, profile)
	_ = os.Remove(filepath.Join(s.dir, fileOf(profile)))
	s.rev++
}

// Get rend le relevé d'une vidéo, pour le profil choisi sur ce PC.
func (s *Store) Get(key string) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.book(s.here).all[key]
}

// All rend tout l'historique du profil choisi sur ce PC, du plus récent au plus ancien.
func (s *Store) All() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.book(s.here).sorted()
}

func (b *book) sorted() []Entry {
	out := make([]Entry, 0, len(b.all))
	for _, e := range b.all {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At > out[j].At || out[i].At == out[j].At && out[i].Key < out[j].Key })
	return out
}

// Rev change avec l'historique montré par la fenêtre (et avec le profil choisi).
func (s *Store) Rev() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.here + ":" + strconv.FormatInt(s.rev, 36)
}

// Set note où l'on en est, maintenant, pour le profil choisi sur ce PC.
func (s *Store) Set(e Entry) {
	if e.Key == "" {
		return
	}
	e.At = time.Now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.put(s.book(s.here), e)
}

func (s *Store) put(b *book, e Entry) {
	old := b.all[e.Key]
	if e.Title == "" {
		e.Title, e.Poster = old.Title, old.Poster
	}
	// Un relevé sans image (ou l'image vide « …null » de TMDB) n'efface jamais celle qu'on connaît : un téléphone qui
	// n'a pas pu la charger envoie la vidéo sans poster.
	if !GoodPoster(e.Poster) {
		e.Poster = old.Poster
	}
	if old.Web { // relevé de position (télé, lecteur, téléphone) : la page reste ce qu'elle était
		if e.Series == "" && e.Episode == 0 {
			e.Series, e.Season, e.Episode = old.Series, old.Season, old.Episode
		}
		if !e.Web {
			e.Web, e.Started = true, e.Started || old.Started
		}
	}
	e.Link = e.Link || old.Link && !e.Web // relevé de position (télé, lecteur) : le lien reste un lien
	if e.Removed {
		e.Started = false
	}
	b.all[e.Key] = e
	s.rev++
	if b.save == nil {
		b.save = time.AfterFunc(delay, func() { s.flush(b) })
	} else {
		b.save.Reset(delay)
	}
}

// SetAt note des relevés datés par l'appelant (épisodes d'avant marqués vus, un peu plus anciens que celui qu'on lance).
func (s *Store) SetAt(list []Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.book(s.here)
	for _, e := range list {
		if e.Key != "" {
			s.put(b, e)
		}
	}
}

// GoodPoster : une adresse d'image utilisable (pas vide, pas l'image vide « …/w1280null » que TMDB donnait parfois).
func GoodPoster(p string) bool {
	return len(p) > 7 && len(p) <= maxKey && (strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://")) &&
		!strings.HasSuffix(p, "null")
}

// Merge échange avec un téléphone sans profils : l'historique du profil de départ.
func (s *Store) Merge(list []Entry) (newer []Entry, changed bool) { return s.MergeFor(Main, list) }

// MergeFor reçoit les relevés d'un téléphone pour un profil. Rend ceux qu'il ne connaît pas, ou plus anciens chez lui, et
// dit si quelque chose a changé ici.
func (s *Store) MergeFor(profile string, list []Entry) (newer []Entry, changed bool) {
	newer, _, changed = s.Exchange(profile, list)
	return newer, changed
}

// Exchange fait comme MergeFor, et rend aussi l'image connue ici de chaque vidéo que le téléphone a sans image (par
// clé) : une vidéo lue en dernier sur le téléphone n'est pas dans newer, sa carte y resterait sans image. Dans l'autre
// sens, l'image du téléphone va à une vidéo qui n'en a pas ici, même si son relevé est plus ancien ; la date ne change
// pas.
func (s *Store) Exchange(profile string, list []Entry) (newer []Entry, posters map[string]string, changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.book(profile)
	theirs := map[string]int64{}
	lacking := map[string]bool{}
	soon := time.Now().Add(time.Minute).UnixMilli()
	for _, e := range list {
		if e.Key == "" || len(e.Key) > maxKey || e.Pos < 0 || e.Dur < 0 {
			continue
		}
		e.At = min(e.At, soon) // l'horloge d'un téléphone en avance ne doit pas gagner pour toujours
		if len(e.Title) > maxText {
			e.Title = ""
		}
		if len(e.Series) > maxText || e.Season < 0 || e.Season > 9999 || e.Episode < 0 || e.Episode > 9999 {
			e.Series, e.Season, e.Episode = "", 0, 0
		}
		theirs[e.Key] = e.At
		if !GoodPoster(e.Poster) {
			lacking[e.Key] = true
		}
		old, ok := b.all[e.Key]
		if e.Removed {
			e.Started = false // retirée de « Reprendre » sur le téléphone
		} else if (e.Web || e.Link) && (!ok || old.Removed && e.At > old.At) {
			e.Started = true // regardée (ou relancée après un retrait) sur le téléphone : à reprendre ici aussi
		} else {
			e.Started = old.Started // vue sur le téléphone : lancée ici ou non, comme avant
		}
		if !ok || e.At > old.At {
			s.put(b, e)
			changed = true
		} else if !GoodPoster(old.Poster) && GoodPoster(e.Poster) {
			old.Poster = e.Poster
			s.put(b, old)
			changed = true
		}
	}
	newer = []Entry{}
	posters = map[string]string{}
	for _, e := range b.sorted() {
		if at, ok := theirs[e.Key]; !ok || e.At > at {
			newer = append(newer, e)
		} else if lacking[e.Key] && GoodPoster(e.Poster) {
			posters[e.Key] = e.Poster
		}
	}
	return newer, posters, changed
}

// HasPoster dit si cette image est celle d'une vidéo de l'historique du profil : le PC ne va chercher pour un téléphone
// que les images qu'il montre lui-même.
func (s *Store) HasPoster(profile, poster string) bool {
	if !GoodPoster(poster) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.book(profile).all {
		if e.Poster == poster {
			return true
		}
	}
	return false
}

// Flush écrit ce qui attend.
func (s *Store) Flush() {
	s.mu.Lock()
	l := make([]*book, 0, len(s.books))
	for _, b := range s.books {
		l = append(l, b)
	}
	s.mu.Unlock()
	for _, b := range l {
		s.flush(b)
	}
}

func (s *Store) flush(b *book) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.save == nil || b.gone {
		return
	}
	b.save.Stop()
	b.save = nil
	l := b.sorted()
	if len(l) > limit {
		for _, e := range l[limit:] {
			delete(b.all, e.Key)
		}
		l = l[:limit]
	}
	if raw, err := json.Marshal(l); err == nil {
		_ = config.WriteFile(b.file, raw)
	}
}
