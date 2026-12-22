// Package pack retient si le pack soutien a été acheté sur un téléphone relié.
//
// Le PC ne vend rien : il n'apprend le pack que par la liaison chiffrée (champ « pack » de PUT /v1/library, envoyé par
// un téléphone déjà relié et authentifié). Chaque téléphone dit le sien ; le pack est ouvert tant qu'au moins un
// téléphone encore relié l'a dit. Un téléphone oublié emporte son « oui » : plus aucun téléphone relié qui l'a dit,
// le pack se referme (les réglages, eux, restent).
package pack

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// File : l'état du pack de chaque téléphone relié, dans le dossier de données.
const File = "pack-soutien.json"

// Store : le pack de chaque téléphone relié.
type Store struct {
	mu  sync.Mutex
	dir string
	log *slog.Logger
	on  map[string]bool // identifiant du téléphone → pack acheté
	// OnChange est appelé quand le pack s'ouvre ou se referme.
	OnChange func()
	// Linked : ce téléphone est-il encore relié ? (un nouvel appairage remplace l'ancien sans passer par Devices)
	Linked func(id string) bool
}

type file struct {
	Phones map[string]bool `json:"phones"`
}

// Open relit l'état gardé, sans les téléphones qui ne sont plus reliés.
func Open(dir string, log *slog.Logger, devices []config.Device) *Store {
	if log == nil {
		log = slog.Default()
	}
	s := &Store{dir: dir, log: log, on: map[string]bool{}, OnChange: func() {}}
	if dir != "" {
		if b, err := os.ReadFile(filepath.Join(dir, File)); err == nil {
			var f file
			if json.Unmarshal(b, &f) == nil && f.Phones != nil {
				s.on = f.Phones
			}
		}
	}
	s.Devices(devices)
	return s
}

// Unlocked : au moins un téléphone relié a le pack.
func (s *Store) Unlocked() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unlocked()
}

func (s *Store) unlocked() bool {
	for id, on := range s.on {
		if on && (s.Linked == nil || s.Linked(id)) {
			return true
		}
	}
	return false
}

// FromPhone : ce que dit le téléphone device (déjà authentifié par la liaison).
func (s *Store) FromPhone(device string, on bool) {
	if s == nil || device == "" {
		return
	}
	s.mu.Lock()
	before := s.unlocked()
	old, known := s.on[device]
	s.on[device] = on
	after := s.unlocked()
	if !known || old != on {
		s.save()
	}
	s.mu.Unlock()
	if before != after {
		s.log.Info("pack soutien", "ouvert", after, "appareil", device)
		s.OnChange()
	}
}

// Devices oublie les téléphones qui ne sont plus reliés.
func (s *Store) Devices(devices []config.Device) {
	if s == nil {
		return
	}
	s.mu.Lock()
	before, n := s.unlocked(), len(s.on)
	for id := range s.on {
		if !slices.ContainsFunc(devices, func(d config.Device) bool { return d.ID == id }) {
			delete(s.on, id)
		}
	}
	after := s.unlocked()
	if len(s.on) != n {
		s.save()
	}
	s.mu.Unlock()
	if before != after {
		s.log.Info("pack soutien", "ouvert", after)
		s.OnChange()
	}
}

func (s *Store) save() {
	if s.dir == "" {
		return
	}
	b, _ := json.Marshal(file{Phones: s.on})
	if err := config.WriteFile(filepath.Join(s.dir, File), b); err != nil {
		s.log.Warn("pack soutien non gardé", "err", err)
	}
}

// UnlockedIn lit, sans rien écrire, si le pack est ouvert d'après les fichiers du dossier dir (pour la fenêtre, avant
// qu'elle ne joigne le programme) : au moins un téléphone encore relié l'a dit.
func UnlockedIn(dir string, devices []config.Device) bool {
	b, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return false
	}
	var f file
	if json.Unmarshal(b, &f) != nil {
		return false
	}
	for id, on := range f.Phones {
		if on && slices.ContainsFunc(devices, func(d config.Device) bool { return d.ID == id }) {
			return true
		}
	}
	return false
}
