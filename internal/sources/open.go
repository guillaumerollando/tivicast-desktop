package sources

import (
	"slices"

	"github.com/rollandostudio/tivicast-desktop/internal/open"
)

// Sources ouvertes (Arte, Plex, ARD, ZDF, PeerTube, Internet Archive) et films libres : les mêmes sur le PC et les
// téléphones. Ajoutée ou retirée ici, une source devient un ordre « open » (identifiant « open:ARTE ») ; le téléphone
// donne les siennes à chaque PUT /v1/library (champ « open ») et le PC les reprend telles quelles, sauf celles dont un
// ordre d'ici n'est pas encore appliqué par lui (plus récent que « seen »).

func openID(code string) string { return "open:" + code }

// Open rend les sources ouvertes ajoutées.
func (s *Store) Open() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.d.Open...)
}

// SetOpen ajoute ou retire une source ouverte (ou les films libres, open.Free, gardés dans le réglage de config : seul
// l'ordre est noté ici).
func (s *Store) SetOpen(code string, on bool) error {
	if !open.Known(code) {
		return ErrUnknown
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if code != open.Free {
		s.d.Open = slices.DeleteFunc(s.d.Open, func(c string) bool { return c == code })
		if on {
			s.d.Open = append(s.d.Open, code)
		}
	}
	s.order(Order{ID: openID(code), Kind: "open", Source: code, On: &on})
	return s.done(false)
}

// OpenFromPhone reprend les sources ouvertes d'un téléphone (on) et son réglage des films libres (free, nil : non
// donné). Rend la valeur des films libres à garder, et si elle est à changer.
func (s *Store) OpenFromPhone(device string, on []string, free *bool, seen int64, freeNow bool) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen = max(seen, s.d.Phones[device].Seen)
	waiting := func(code string) bool { o, ok := s.d.Orders[openID(code)]; return ok && o.At > seen }
	next := []string{}
	for _, code := range open.Sources {
		has := slices.Contains(s.d.Open, code)
		if !waiting(code) {
			has = slices.Contains(on, code)
		}
		if has {
			next = append(next, code)
		}
	}
	changed := !slices.Equal(next, s.d.Open) && !(len(next) == 0 && len(s.d.Open) == 0)
	s.d.Open = next
	if changed {
		s.log.Info("sources ouvertes reprises du téléphone", "appareil", device, "sources", next)
		if s.save() == nil {
			s.changed(false)
		}
	}
	if free == nil || waiting(open.Free) || *free == freeNow {
		return freeNow, false
	}
	return *free, true
}
