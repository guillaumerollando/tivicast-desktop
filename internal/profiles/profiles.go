// Package profiles : les profils de la famille, comme sur le téléphone (Profiles.kt). Chacun son « Reprendre » et ses
// « vu » (son historique, internal/history) ; un profil enfant ne montre que ce qui est de son âge (âge conseillé de
// TMDB ; inconnu : caché, sauf s'il le permet), sans chaînes ni abonnements ni films libres.
//
// Discret : sans profil ajouté, rien ne change (le profil de départ, sans nom, garde l'historique d'avant). La liste est
// en commun avec les téléphones reliés (POST /v1/profiles), qui la recopient sur leur télé ; le profil choisi reste propre
// à chaque appareil. Chaque téléphone relié échange l'historique d'un profil : celui qu'il a choisi, ou celui qu'on lui a
// fixé dans les réglages du PC (« ce téléphone, c'est le profil de Léa »).
package profiles

import (
	"encoding/json"
	"errors"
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

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/history"
)

// File : la liste et les réglages, dans le dossier de données.
const File = "profils.json"

// Main est le profil de départ : ses données gardent les fichiers d'avant les profils.
const Main = history.Main

// Ages proposés pour un profil enfant, comme le téléphone.
var Ages = []int{6, 10, 12, 16}

const (
	maxProfiles = 60 // supprimés compris
	maxName     = 30
	defColor    = 0xFFFFB74D
)

// Mêmes couleurs que le téléphone, dans le même ordre.
var colors = []int64{0xFF4FC3F7, 0xFF81C784, 0xFFF06292, 0xFFBA68C8, 0xFFFFD54F, 0xFF4DB6AC}

// Profile est un profil ajouté, au format du téléphone. Age : âge conseillé maximal d'un profil enfant (-1 : adulte).
// Unknown : profil enfant, montrer aussi ce dont l'âge est inconnu. Gone : supprimé (gardé pour que la suppression
// passe partout). At : dernier changement, en millisecondes ; le plus récent gagne.
type Profile struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Age     int    `json:"age"`
	Color   int64  `json:"color"`
	Gone    bool   `json:"gone,omitempty"`
	Unknown bool   `json:"unknown,omitempty"`
	At      int64  `json:"at,omitempty"`
}

// Kid : profil enfant.
func (p Profile) Kid() bool { return p.Age >= 0 }

// Phone : le réglage d'un téléphone relié. Pinned : ce téléphone va toujours dans Profile ; sinon dans celui qu'il a
// choisi lui-même (Chosen, dit à chaque échange ; vide : le profil de départ).
type Phone struct {
	Pinned  bool   `json:"pinned,omitempty"`
	Profile string `json:"profile,omitempty"`
	Chosen  string `json:"chosen,omitempty"`
}

// History : ce que les profils demandent à l'historique.
type History interface {
	Use(profile string)
	Drop(profile string)
}

type file struct {
	List    []Profile        `json:"list"`
	Current string           `json:"current"`
	Phones  map[string]Phone `json:"phones,omitempty"`
}

// Store garde les profils.
type Store struct {
	mu   sync.Mutex
	path string
	log  *slog.Logger
	hist History
	f    file
	rev  int64
	// OnChange est appelé quand quelque chose a changé (la fenêtre se redessine).
	OnChange func()
	// OnList est appelé quand la liste a changé : les téléphones reliés la relisent.
	OnList func()
}

var (
	validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`).MatchString
	// ErrUnknown : ce profil n'existe pas.
	ErrUnknown = errors.New("profil inconnu")
	// ErrInvalid : nom vide, âge hors liste, trop de profils.
	ErrInvalid = errors.New("profil invalide")
)

// Open relit les profils gardés dans dir, et règle l'historique sur le profil choisi.
func Open(dir string, log *slog.Logger, h History) *Store {
	if log == nil {
		log = slog.Default()
	}
	s := &Store{path: filepath.Join(dir, File), log: log, hist: h, rev: time.Now().UnixMilli(), OnChange: func() {}, OnList: func() {}}
	if b, err := os.ReadFile(s.path); err == nil {
		var f file
		if json.Unmarshal(b, &f) == nil {
			f.List = clean(f.List)
			s.f = f
		} else {
			log.Warn("profils illisibles, mis de côté")
			_ = os.Rename(s.path, s.path+".illisible")
		}
	}
	if s.f.Phones == nil {
		s.f.Phones = map[string]Phone{}
	}
	if !s.exists(s.f.Current) {
		s.f.Current = Main
	}
	if h != nil {
		h.Use(s.f.Current)
	}
	return s
}

// clean garde ce qui est lisible : un identifiant sûr, un nom, un âge permis.
func clean(l []Profile) []Profile {
	out := make([]Profile, 0, len(l))
	seen := map[string]bool{}
	for _, p := range l {
		if !validID(p.ID) || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		p.Name = cut(strings.TrimSpace(p.Name))
		if p.Age < 0 || p.Age > 21 {
			p.Age = -1
		}
		if p.Color == 0 {
			p.Color = defColor
		}
		p.Unknown = p.Unknown && p.Kid()
		if p.Name == "" && !p.Gone {
			continue
		}
		out = append(out, p)
	}
	if len(out) > maxProfiles {
		out = out[len(out)-maxProfiles:]
	}
	return out
}

func cut(s string) string {
	if utf8.RuneCountInString(s) <= maxName {
		return s
	}
	return string([]rune(s)[:maxName])
}

// exists : le profil de départ, ou un profil ajouté et pas supprimé. À appeler avec le verrou.
func (s *Store) exists(id string) bool {
	if id == Main {
		return true
	}
	return slices.ContainsFunc(s.f.List, func(p Profile) bool { return p.ID == id && !p.Gone })
}

func (s *Store) find(id string) (Profile, bool) {
	for _, p := range s.f.List {
		if p.ID == id && !p.Gone {
			return p, true
		}
	}
	return Profile{}, false
}

// List rend les profils ajoutés (ni celui de départ, ni les supprimés) ; vide : pas de profils.
func (s *Store) List() []Profile {
	if s == nil {
		return []Profile{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Profile{}
	for _, p := range s.f.List {
		if !p.Gone {
			out = append(out, p)
		}
	}
	return out
}

// All rend la liste enregistrée, supprimés compris, pour un téléphone.
func (s *Store) All() []Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.f.List)
}

// Current rend le profil choisi sur ce PC.
func (s *Store) Current() string {
	if s == nil {
		return Main
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.Current
}

// Chosen rend le profil choisi sur ce PC ; ok faux pour le profil de départ.
func (s *Store) Chosen() (Profile, bool) {
	if s == nil {
		return Profile{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.find(s.f.Current)
}

// Rev change avec les profils et les réglages des téléphones.
func (s *Store) Rev() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return strconv.FormatInt(s.rev, 36)
}

// AnyKid : au moins un profil enfant (les âges conseillés ne sont demandés qu'alors).
func (s *Store) AnyKid() bool {
	return slices.ContainsFunc(s.List(), Profile.Kid)
}

// Allows dit si un profil peut voir un titre d'âge conseillé age (-1 : inconnu) : tout pour un adulte ; pour un enfant,
// l'âge connu et pas au-dessus, et l'inconnu seulement s'il l'a permis.
func (p Profile) Allows(age int) bool {
	if !p.Kid() {
		return true
	}
	if age < 0 {
		return p.Unknown
	}
	return age <= p.Age
}

// Switch change le profil choisi sur ce PC.
func (s *Store) Switch(id string) error {
	s.mu.Lock()
	if !s.exists(id) {
		s.mu.Unlock()
		return ErrUnknown
	}
	same := s.f.Current == id
	s.f.Current = id
	err := s.saveLocked()
	s.mu.Unlock()
	if !same && s.hist != nil {
		s.hist.Use(id)
	}
	s.OnChange()
	return err
}

func valid(name string, age int) bool {
	return strings.TrimSpace(name) != "" && (age == -1 || slices.Contains(Ages, age))
}

// Add ajoute un profil. age : -1 pour un adulte.
func (s *Store) Add(name string, age int, unknown bool) (Profile, error) {
	if !valid(name, age) {
		return Profile{}, ErrInvalid
	}
	s.mu.Lock()
	if len(s.f.List) >= maxProfiles {
		s.mu.Unlock()
		return Profile{}, ErrInvalid
	}
	n := 0
	for _, p := range s.f.List {
		if !p.Gone {
			n++
		}
	}
	p := Profile{ID: config.RandomID(6), Name: cut(strings.TrimSpace(name)), Age: age, Color: colors[n%len(colors)], Unknown: unknown && age >= 0, At: now()}
	for s.exists(p.ID) || slices.ContainsFunc(s.f.List, func(x Profile) bool { return x.ID == p.ID }) {
		p.ID = config.RandomID(6)
	}
	s.f.List = append(s.f.List, p)
	err := s.saveLocked()
	s.mu.Unlock()
	s.changed(true)
	return p, err
}

// Edit change le nom ou l'âge d'un profil.
func (s *Store) Edit(id, name string, age int, unknown bool) error {
	if !valid(name, age) {
		return ErrInvalid
	}
	s.mu.Lock()
	i := slices.IndexFunc(s.f.List, func(p Profile) bool { return p.ID == id && !p.Gone })
	if i < 0 {
		s.mu.Unlock()
		return ErrUnknown
	}
	p := &s.f.List[i]
	p.Name, p.Age, p.Unknown, p.At = cut(strings.TrimSpace(name)), age, unknown && age >= 0, now()
	err := s.saveLocked()
	s.mu.Unlock()
	s.changed(true)
	return err
}

// Remove supprime un profil : son « Reprendre » et ses « vu » partent avec lui.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	i := slices.IndexFunc(s.f.List, func(p Profile) bool { return p.ID == id && !p.Gone })
	if i < 0 {
		s.mu.Unlock()
		return ErrUnknown
	}
	s.f.List[i].Gone, s.f.List[i].At = true, now()
	back := s.gone()
	err := s.saveLocked()
	s.mu.Unlock()
	s.after(back, []string{id})
	s.changed(true)
	return err
}

// gone remet sur le profil de départ ce qui allait dans un profil supprimé. Rend vrai si ce PC y était. Avec le verrou.
func (s *Store) gone() bool {
	for id, ph := range s.f.Phones {
		if ph.Pinned && !s.exists(ph.Profile) {
			ph.Pinned, ph.Profile = false, ""
			s.f.Phones[id] = ph
		}
	}
	if s.exists(s.f.Current) {
		return false
	}
	s.f.Current = Main
	return true
}

// after prévient l'historique : retour au profil de départ, historiques des profils supprimés effacés.
func (s *Store) after(back bool, dropped []string) {
	if s.hist == nil {
		return
	}
	if back {
		s.hist.Use(Main)
	}
	for _, id := range dropped {
		s.hist.Drop(id)
	}
}

func (s *Store) changed(list bool) {
	s.OnChange()
	if list {
		s.OnList()
	}
}

// Merge reçoit la liste d'un téléphone : tous les profils des deux, un supprimé l'est partout, sinon le changement le plus
// récent gagne (à égalité, celui de ce PC). Rend la liste réunie (supprimés compris) et dit si celle du PC a changé.
func (s *Store) Merge(theirs []Profile) ([]Profile, bool) {
	theirs = clean(theirs)
	s.mu.Lock()
	out := Combine(s.f.List, theirs)
	changed := !slices.Equal(out, s.f.List)
	var dropped []string
	back := false
	if changed {
		for _, p := range out {
			if p.Gone && slices.ContainsFunc(s.f.List, func(x Profile) bool { return x.ID == p.ID && !x.Gone }) {
				dropped = append(dropped, p.ID)
			}
		}
		s.f.List = out
		back = s.gone()
		if err := s.saveLocked(); err != nil {
			s.log.Warn("profils non gardés", "err", err)
		}
	}
	res := slices.Clone(s.f.List)
	s.mu.Unlock()
	if changed {
		s.after(back, dropped)
		s.changed(true)
	}
	return res, changed
}

// Combine réunit deux listes (mêmes règles des deux côtés, comme Profiles.mergeJson du téléphone) : l'ordre de mine,
// puis les nouveaux de theirs.
func Combine(mine, theirs []Profile) []Profile {
	out := slices.Clone(mine)
	for _, t := range theirs {
		i := slices.IndexFunc(out, func(p Profile) bool { return p.ID == t.ID })
		switch {
		case i < 0:
			out = append(out, t)
		case out[i].Gone || t.Gone:
			if !out[i].Gone {
				out[i].Gone, out[i].At = true, max(out[i].At, t.At)
			}
		case t.At > out[i].At:
			out[i] = t
		}
	}
	if len(out) > maxProfiles {
		out = out[len(out)-maxProfiles:]
	}
	return out
}

// ForPhone dit dans quel profil vont les relevés d'un téléphone relié, qui dit avoir choisi says (vide : celui de départ).
// ok faux : il est sur un profil supprimé, ses relevés ne vont nulle part (il revient au profil de départ à la prochaine
// recopie de la liste). Un profil que ce PC ne connaît pas encore (la liste arrive en même temps) est pris tel quel.
func (s *Store) ForPhone(device, says string) (string, bool) {
	if s == nil {
		return Main, true
	}
	if says != Main && !validID(says) {
		says = Main
	}
	s.mu.Lock()
	ph := s.f.Phones[device]
	if ph.Chosen != says {
		ph.Chosen = says
		s.f.Phones[device] = ph
		if err := s.saveLocked(); err != nil {
			s.log.Warn("profils non gardés", "err", err)
		}
		defer s.OnChange()
	}
	defer s.mu.Unlock()
	if ph.Pinned && s.exists(ph.Profile) {
		return ph.Profile, true
	}
	if slices.ContainsFunc(s.f.List, func(p Profile) bool { return p.ID == says && p.Gone }) {
		return "", false
	}
	return says, true
}

// Phones rend le réglage de chaque téléphone.
func (s *Store) Phones() map[string]Phone {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]Phone, len(s.f.Phones))
	for k, v := range s.f.Phones {
		out[k] = v
	}
	return out
}

// Pin fixe le profil d'un téléphone relié ; pinned faux : il suit celui qu'il a choisi.
func (s *Store) Pin(device string, pinned bool, profile string) error {
	s.mu.Lock()
	if pinned && !s.exists(profile) {
		s.mu.Unlock()
		return ErrUnknown
	}
	ph := s.f.Phones[device]
	ph.Pinned, ph.Profile = pinned, profile
	if !pinned {
		ph.Profile = ""
	}
	s.f.Phones[device] = ph
	err := s.saveLocked()
	s.mu.Unlock()
	s.OnChange()
	return err
}

// Forget oublie le réglage d'un téléphone retiré.
func (s *Store) Forget(device string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.f.Phones[device]; ok {
		delete(s.f.Phones, device)
		_ = s.saveLocked()
	}
}

func (s *Store) saveLocked() error {
	s.rev++
	b, err := json.Marshal(s.f)
	if err != nil {
		return err
	}
	return config.WriteFile(s.path, b)
}

func now() int64 { return time.Now().UnixMilli() }
