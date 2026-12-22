// Package profiles : les profils de la famille, comme sur le téléphone (Profiles.kt). Chacun son « Reprendre » et ses
// « vu » (son historique, internal/history) ; un profil enfant ne montre que ce qui est de son âge (âge conseillé de
// TMDB ; inconnu : caché, sauf s'il le permet), sans chaînes ni abonnements ni films libres.
//
// Discret : sans profil ajouté, rien ne change (le profil de départ, « Principal », garde l'historique d'avant ; on peut
// lui donner un nom, une couleur, ou en faire un profil enfant, comme aux autres). La liste et le profil de départ sont en
// commun avec les téléphones reliés (POST /v1/profiles), qui les recopient sur leur télé ; le profil choisi reste propre à
// chaque appareil. Chaque téléphone relié échange l'historique du profil qu'il a choisi : un téléphone, c'est un profil.
// Le PC peut le changer (« ce téléphone, c'est Léa ») : le téléphone passe sur ce profil au prochain échange.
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

// Colors : les couleurs qu'on peut choisir pour un profil (celle de Tivicast, puis celles données aux nouveaux).
var Colors = append([]int64{defColor}, colors...)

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

// Phone : un téléphone relié et son profil. Chosen : celui qu'il a choisi (dit à chaque échange ; vide : le profil de
// départ). Asked : le PC lui a demandé de passer sur Want, il le fera au prochain échange de /v1/profiles. Offer : relié
// alors qu'un autre téléphone l'était déjà, la fenêtre propose de lui créer son profil (une seule fois).
type Phone struct {
	Chosen string `json:"chosen,omitempty"`
	Asked  bool   `json:"asked,omitempty"`
	Want   string `json:"want,omitempty"`
	Offer  bool   `json:"offer,omitempty"`
}

// Now : le profil de ce téléphone tel que le PC le montre (celui demandé, tant qu'il n'y est pas passé).
func (p Phone) Now() string {
	if p.Asked {
		return p.Want
	}
	return p.Chosen
}

// History : ce que les profils demandent à l'historique.
type History interface {
	Use(profile string)
	Drop(profile string)
}

type file struct {
	List    []Profile        `json:"list"`
	Main    Profile          `json:"main"` // le profil de départ : nom (vide : « Principal »), couleur (0 : celle de Tivicast), enfant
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
			f.Main = cleanMain(f.Main)
			s.f = f
		} else {
			log.Warn("profils illisibles, mis de côté")
			_ = os.Rename(s.path, s.path+".illisible")
		}
	}
	if s.f.Phones == nil {
		s.f.Phones = map[string]Phone{}
	}
	s.f.Main = cleanMain(s.f.Main)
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

// cleanMain : le profil de départ, sans identifiant, jamais supprimé ; sans nom, il s'appelle « Principal ».
func cleanMain(p Profile) Profile {
	p.ID, p.Gone = Main, false
	p.Name = cut(strings.TrimSpace(p.Name))
	if p.Age < 0 || p.Age > 21 {
		p.Age = -1
	}
	if p.Age == 0 && p.At == 0 && p.Name == "" { // jamais modifié (fichier d'avant) : adulte
		p.Age = -1
	}
	p.Unknown = p.Unknown && p.Kid()
	return p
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
	if id == Main {
		return s.f.Main, true
	}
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

// Chosen rend le profil choisi sur ce PC ; ok faux pour le profil de départ (rendu quand même : il peut être enfant).
func (s *Store) Chosen() (Profile, bool) {
	if s == nil {
		return cleanMain(Profile{}), false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, _ := s.find(s.f.Current)
	return p, s.f.Current != Main
}

// MainProfile rend le profil de départ (nom vide : « Principal » dans la langue de chacun).
func (s *Store) MainProfile() Profile {
	if s == nil {
		return cleanMain(Profile{})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.Main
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

// AnyKid : au moins un profil enfant, celui de départ compris (les âges conseillés ne sont demandés qu'alors).
func (s *Store) AnyKid() bool {
	return s.MainProfile().Kid() || slices.ContainsFunc(s.List(), Profile.Kid)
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

func validColor(c int64) bool { return c == 0 || slices.Contains(Colors, c) }

// Add ajoute un profil. age : -1 pour un adulte. color : 0 pour la suivante de la liste.
func (s *Store) Add(name string, age int, unknown bool, color int64) (Profile, error) {
	if !validColor(color) {
		return Profile{}, ErrInvalid
	}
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
	if color == 0 {
		color = colors[n%len(colors)]
	}
	p := Profile{ID: config.RandomID(6), Name: cut(strings.TrimSpace(name)), Age: age, Color: color, Unknown: unknown && age >= 0, At: now()}
	for s.exists(p.ID) || slices.ContainsFunc(s.f.List, func(x Profile) bool { return x.ID == p.ID }) {
		p.ID = config.RandomID(6)
	}
	s.f.List = append(s.f.List, p)
	err := s.saveLocked()
	s.mu.Unlock()
	s.changed(true)
	return p, err
}

// Edit change le nom, l'âge ou la couleur d'un profil (color 0 : la même). Le profil de départ (Main) aussi : son nom
// peut rester vide (« Principal »), et sa couleur revenir à celle de Tivicast (0).
func (s *Store) Edit(id, name string, age int, unknown bool, color int64) error {
	if !validColor(color) || (id != Main && !valid(name, age)) || (id == Main && !valid("x", age)) {
		return ErrInvalid
	}
	s.mu.Lock()
	var p *Profile
	if id == Main {
		p = &s.f.Main
		p.Color = color
	} else {
		i := slices.IndexFunc(s.f.List, func(p Profile) bool { return p.ID == id && !p.Gone })
		if i < 0 {
			s.mu.Unlock()
			return ErrUnknown
		}
		p = &s.f.List[i]
		if color != 0 {
			p.Color = color
		}
	}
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

// gone oublie les demandes vers un profil supprimé, et remet ce PC sur le profil de départ s'il y était (rend vrai
// alors). Avec le verrou.
func (s *Store) gone() bool {
	for id, ph := range s.f.Phones {
		if ph.Asked && !s.exists(ph.Want) {
			ph.Asked, ph.Want = false, ""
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

// Merge reçoit la liste d'un téléphone et son profil de départ (nil : téléphone qui ne le donne pas) : tous les profils des
// deux, un supprimé l'est partout, sinon le changement le plus récent gagne (à égalité, celui de ce PC). Rend la liste
// réunie (supprimés compris), le profil de départ, et dit si ceux du PC ont changé.
func (s *Store) Merge(theirs []Profile, main *Profile) ([]Profile, Profile, bool) {
	theirs = clean(theirs)
	s.mu.Lock()
	out := Combine(s.f.List, theirs)
	changed := !slices.Equal(out, s.f.List)
	if main != nil {
		if m := cleanMain(*main); m.At > s.f.Main.At {
			s.f.Main = m
			changed = true
		}
	}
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
	res, m := slices.Clone(s.f.List), s.f.Main
	s.mu.Unlock()
	if changed {
		s.after(back, dropped)
		s.changed(true)
	}
	return res, m, changed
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

// ForPhone retient le profil choisi par un téléphone relié (says ; vide : celui de départ) et dit où vont ses relevés :
// dans ce profil. ok faux : il est sur un profil supprimé, ses relevés ne vont nulle part (il revient au profil de départ à
// la prochaine recopie de la liste). Un profil que ce PC ne connaît pas encore (la liste arrive en même temps) est pris tel
// quel. Passé sur le profil que le PC lui demandait : la demande est faite.
func (s *Store) ForPhone(device, says string) (string, bool) {
	if s == nil {
		return Main, true
	}
	if says != Main && !validID(says) {
		says = Main
	}
	s.mu.Lock()
	ph := s.f.Phones[device]
	if ph.Chosen != says || (ph.Asked && ph.Want == says) {
		ph.Chosen = says
		if ph.Want == says {
			ph.Asked, ph.Want = false, ""
		}
		s.f.Phones[device] = ph
		if err := s.saveLocked(); err != nil {
			s.log.Warn("profils non gardés", "err", err)
		}
		defer s.OnChange()
	}
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.f.List, func(p Profile) bool { return p.ID == says && p.Gone }) {
		return "", false
	}
	return says, true
}

// Asked rend le profil sur lequel ce PC a demandé à un téléphone de passer ; ok faux : pas de demande.
func (s *Store) Asked(device string) (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ph := s.f.Phones[device]
	return ph.Want, ph.Asked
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

// Ask demande à un téléphone relié de passer sur un profil (« ce téléphone, c'est Léa ») : il le fait au prochain échange
// de /v1/profiles, que l'événement profiles_changed lui fait faire tout de suite s'il est ouvert. Déjà sur ce profil : la
// demande en attente est oubliée.
func (s *Store) Ask(device, profile string) error {
	s.mu.Lock()
	if !s.exists(profile) {
		s.mu.Unlock()
		return ErrUnknown
	}
	ph := s.f.Phones[device]
	ph.Asked, ph.Want = profile != ph.Chosen, profile
	if !ph.Asked {
		ph.Want = ""
	}
	s.f.Phones[device] = ph
	err := s.saveLocked()
	s.mu.Unlock()
	s.changed(true)
	return err
}

// Paired : un téléphone vient d'être relié. others : combien d'autres téléphones l'étaient déjà. Le premier garde le
// profil de départ ; à partir du deuxième, la fenêtre propose de lui créer son profil (« un téléphone, un profil »).
func (s *Store) Paired(device string, others int) {
	if s == nil || others < 1 {
		return
	}
	s.mu.Lock()
	ph := s.f.Phones[device]
	ph.Offer = true
	s.f.Phones[device] = ph
	if err := s.saveLocked(); err != nil {
		s.log.Warn("profils non gardés", "err", err)
	}
	s.mu.Unlock()
	s.OnChange()
}

// Decline : la proposition de profil pour ce téléphone est refusée (il garde son profil) ; elle ne revient plus.
func (s *Store) Decline(device string) error {
	s.mu.Lock()
	ph, ok := s.f.Phones[device]
	if ok && ph.Offer {
		ph.Offer = false
		s.f.Phones[device] = ph
		if err := s.saveLocked(); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Unlock()
	s.OnChange()
	return nil
}

// AddFor crée le profil d'un téléphone relié (la proposition faite à sa liaison) et le lui donne aussitôt (Ask).
func (s *Store) AddFor(device, name string, age int, unknown bool, color int64) (Profile, error) {
	p, err := s.Add(name, age, unknown, color)
	if err != nil {
		return p, err
	}
	s.mu.Lock()
	ph := s.f.Phones[device]
	ph.Offer = false
	s.f.Phones[device] = ph
	s.mu.Unlock()
	return p, s.Ask(device, p.ID)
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
