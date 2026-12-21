// Package history : où l'on en est de chaque vidéo, en commun avec les téléphones reliés. Par vidéo, le relevé le plus
// récent gagne ; mêmes règles de reprise que l'appli (Resume.kt).
package history

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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
}

const (
	limit   = 2000
	maxKey  = 4096
	begun   = 30.0 // moins, on n'avait fait que regarder le début
	rewind  = 5.0
	delay   = 5 * time.Second
	maxText = 300
)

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

// Store garde l'historique.
type Store struct {
	file string
	mu   sync.Mutex
	all  map[string]Entry
	rev  int64
	save *time.Timer
}

// Open lit l'historique gardé dans dir.
func Open(dir string) *Store {
	s := &Store{file: filepath.Join(dir, "historique.json"), all: map[string]Entry{}, rev: time.Now().UnixMilli()}
	b, err := os.ReadFile(s.file)
	var l []Entry
	if err == nil && json.Unmarshal(b, &l) == nil {
		for _, e := range l {
			s.all[e.Key] = e
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		_ = os.Rename(s.file, s.file+".illisible")
	}
	return s
}

// Get rend le relevé d'une vidéo.
func (s *Store) Get(key string) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all[key]
}

// All rend tout, du plus récent au plus ancien.
func (s *Store) All() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sorted()
}

func (s *Store) sorted() []Entry {
	out := make([]Entry, 0, len(s.all))
	for _, e := range s.all {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At > out[j].At || out[i].At == out[j].At && out[i].Key < out[j].Key })
	return out
}

// Rev change avec l'historique.
func (s *Store) Rev() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strconv.FormatInt(s.rev, 36)
}

// Set note où l'on en est, maintenant.
func (s *Store) Set(e Entry) {
	if e.Key == "" {
		return
	}
	e.At = time.Now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.put(e)
}

func (s *Store) put(e Entry) {
	old := s.all[e.Key]
	if e.Title == "" {
		e.Title, e.Poster = old.Title, old.Poster
	}
	s.all[e.Key] = e
	s.rev++
	if s.save == nil {
		s.save = time.AfterFunc(delay, s.Flush)
	} else {
		s.save.Reset(delay)
	}
}

// Merge reçoit les relevés d'un téléphone. Rend ceux qu'il ne connaît pas, ou plus anciens chez lui, et dit si quelque
// chose a changé ici.
func (s *Store) Merge(list []Entry) (newer []Entry, changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	theirs := map[string]int64{}
	soon := time.Now().Add(time.Minute).UnixMilli()
	for _, e := range list {
		if e.Key == "" || len(e.Key) > maxKey || e.Pos < 0 || e.Dur < 0 {
			continue
		}
		e.At = min(e.At, soon) // l'horloge d'un téléphone en avance ne doit pas gagner pour toujours
		if len(e.Title) > maxText {
			e.Title = ""
		}
		theirs[e.Key] = e.At
		if old, ok := s.all[e.Key]; !ok || e.At > old.At {
			s.put(e)
			changed = true
		}
	}
	newer = []Entry{}
	for _, e := range s.sorted() {
		if at, ok := theirs[e.Key]; !ok || e.At > at {
			newer = append(newer, e)
		}
	}
	return newer, changed
}

// Flush écrit ce qui attend.
func (s *Store) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.save == nil {
		return
	}
	s.save.Stop()
	s.save = nil
	l := s.sorted()
	if len(l) > limit {
		for _, e := range l[limit:] {
			delete(s.all, e.Key)
		}
		l = l[:limit]
	}
	if b, err := json.Marshal(l); err == nil {
		_ = config.WriteFile(s.file, b)
	}
}
