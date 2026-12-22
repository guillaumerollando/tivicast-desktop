package ambiance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Preset : une ambiance gardée en favori : photos, musique (et la radio), heure, durée des photos, sous un nom.
type Preset struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Theme   string   `json:"theme"`
	Mood    string   `json:"mood"`
	Radio   *Station `json:"radio,omitempty"`
	Clock   bool     `json:"clock"`
	Seconds int      `json:"seconds"`
	Icon    string   `json:"icon,omitempty"`
	Color   uint32   `json:"color,omitempty"` // 0 : celle de l'Ambiance
	Viz     []string `json:"viz,omitempty"`   // les visualiseurs choisis (thème Visualiseur)
}

// Track : un morceau de « Ma musique ».
type Track struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// Settings : les réglages de l'Ambiance, gardés d'un lancement à l'autre (fichier ambiance.json du dossier de données).
type Settings struct {
	Theme   string    `json:"theme"`
	Mood    string    `json:"mood"`
	Clock   bool      `json:"clock"`
	Seconds int       `json:"seconds"`
	Viz     []string  `json:"viz"`
	Presets []Preset  `json:"presets"`
	Hidden  []string  `json:"hidden"`   // styles de musique masqués (« Gérer »)
	Radios  []Station `json:"radios"`   // « Mes radios », la dernière ajoutée d'abord
	Radio   string    `json:"radio"`    // adresse de celle choisie
	Music   []Track   `json:"music"`    // « Ma musique »
	FFmpeg  bool      `json:"ffmpegOk"` // l'utilisateur a accepté de télécharger FFmpeg
}

func defaults() Settings {
	return Settings{Theme: "LANDSCAPES", Mood: "LOUNGE", Clock: true, Seconds: 60, Viz: []string{"BARS"}}
}

// store garde les réglages en mémoire et sur le disque.
type store struct {
	mu   sync.Mutex
	path string
	s    Settings
}

func openStore(path string) *store {
	st := &store{path: path, s: defaults()}
	if b, err := os.ReadFile(path); err == nil {
		var s Settings
		if json.Unmarshal(b, &s) == nil {
			st.s = s
		}
	}
	st.s = clean(st.s)
	return st
}

// clean remet dans les clous des réglages venus du disque.
func clean(s Settings) Settings {
	d := defaults()
	if _, ok := themeByID(s.Theme); !ok {
		s.Theme = d.Theme
	}
	if m, ok := moodByID(s.Mood); !ok || m.ID == "" {
		s.Mood = d.Mood
	}
	if s.Seconds == 0 {
		s.Seconds = d.Seconds
	}
	s.Seconds = min(3600, max(10, s.Seconds))
	s.Viz = cleanViz(s.Viz)
	return s
}

// cleanViz : les visualiseurs connus, dans l'ordre de la liste ; il en reste toujours un.
func cleanViz(v []string) []string {
	out := []string{}
	for _, x := range VizStyles {
		if slices.Contains(v, x) {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		out = []string{"BARS"}
	}
	return out
}

func (st *store) get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	s := st.s
	s.Viz = slices.Clone(s.Viz)
	s.Presets = slices.Clone(s.Presets)
	s.Hidden = slices.Clone(s.Hidden)
	s.Radios = slices.Clone(s.Radios)
	s.Music = slices.Clone(s.Music)
	return s
}

// update change les réglages et les écrit aussitôt (fichier temporaire, puis renommé).
func (st *store) update(f func(*Settings)) Settings {
	st.mu.Lock()
	f(&st.s)
	st.s = clean(st.s)
	s := st.s
	b, _ := json.MarshalIndent(s, "", " ")
	st.mu.Unlock()
	if st.path != "" {
		tmp := st.path + ".tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			_ = os.Rename(tmp, st.path)
		}
	}
	return s
}

// myRadio : la radio choisie dans « Mes radios » (ou la première).
func (s Settings) myRadio() *Station {
	for i := range s.Radios {
		if s.Radios[i].URL == s.Radio {
			return &s.Radios[i]
		}
	}
	if len(s.Radios) > 0 {
		return &s.Radios[0]
	}
	return nil
}

// Matches : les réglages du moment sont-ils ceux de cette ambiance gardée ?
func (s Settings) Matches(p Preset) bool {
	if p.Theme != s.Theme || p.Mood != s.Mood || p.Clock != s.Clock || p.Seconds != s.Seconds {
		return false
	}
	if p.Mood == "MY_RADIO" {
		r := s.myRadio()
		if p.Radio == nil || r == nil || p.Radio.URL != r.URL {
			return false
		}
	}
	return p.Theme != "VISUALIZER" || p.Viz == nil || sameSet(p.Viz, s.Viz)
}

// newID : identifiant stable d'un favori (son ordre parmi les autres).
func newID() string { return strconv.FormatInt(time.Now().UnixNano(), 16) }

// cut : au plus n caractères.
func cut(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func dataFile(dir, name string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name)
}

// ---------------------------------------------------------------- pack soutien

// Pack : le pack soutien est ouvert (appris d'un téléphone relié).
func (s *Service) Pack() bool { return s.d.Pack() }

// Free : les réglages tels qu'ils partent sur la télé sans le pack soutien (Ambiance.kt et AmbianceSheet du
// téléphone) : l'idée toute faite qu'ils suivent (sinon la première), avec sa durée et ses visualiseurs, l'heure
// affichée. Les choix gardés (radios, musique, ambiances gardées) ne sont pas effacés : ils reviennent avec le pack.
func Free(set Settings) Settings {
	idea := Ideas[0]
	for _, i := range Ideas {
		if i.Matches(set.Theme, set.Mood, set.Viz) {
			idea = i
			break
		}
	}
	set.Theme, set.Mood, set.Seconds, set.Clock = idea.Theme, idea.Mood, idea.Seconds, true
	if idea.Viz != nil {
		set.Viz = slices.Clone(idea.Viz)
	}
	return set
}

// Effective : les réglages qui partent sur la télé (sans le pack : ceux de Free).
func (s *Service) Effective() Settings {
	set := s.st.get()
	if !s.Pack() {
		set = Free(set)
	}
	return set
}

// ---------------------------------------------------------------- ambiances gardées, radios, musique

// SavePreset garde l'ambiance réglée sous ce nom (un autre du même nom est remplacé ; 12 au plus). Gardée depuis une
// idée, elle en prend la couleur (sur l'accueil aussi). Faux sans le pack soutien.
func (s *Service) SavePreset(name string) bool {
	if !s.Pack() {
		return false
	}
	s.Update(func(st *Settings) {
		p := Preset{ID: newID(), Name: cut(name, 40), Theme: st.Theme, Mood: st.Mood, Clock: st.Clock, Seconds: st.Seconds}
		if p.Name == "" {
			p.Name = st.Theme + " · " + st.Mood
		}
		if st.Mood == "MY_RADIO" {
			if r := st.myRadio(); r != nil {
				c := *r
				p.Radio = &c
			}
		}
		if st.Theme == "VISUALIZER" {
			p.Viz = slices.Clone(st.Viz)
		}
		for _, i := range Ideas {
			if i.Matches(st.Theme, st.Mood, st.Viz) {
				p.Color = i.Color
				break
			}
		}
		st.Presets = slices.DeleteFunc(st.Presets, func(x Preset) bool { return x.Name == p.Name })
		st.Presets = append(st.Presets, p)
		if len(st.Presets) > 12 {
			st.Presets = st.Presets[len(st.Presets)-12:]
		}
	})
	return true
}

// CustomizePreset : nom, icône et couleur d'une ambiance gardée (comme les autres favoris).
func (s *Service) CustomizePreset(id, name, icon string, color uint32) bool {
	if !s.Pack() {
		return false
	}
	found := false
	s.Update(func(st *Settings) {
		for i := range st.Presets {
			if p := &st.Presets[i]; p.ID == id {
				if n := cut(name, 40); n != "" {
					p.Name = n
				}
				p.Icon, p.Color, found = cut(icon, 20), color, true
			}
		}
	})
	return found
}

// DeletePreset retire une ambiance gardée.
func (s *Service) DeletePreset(id string) {
	s.Update(func(st *Settings) {
		st.Presets = slices.DeleteFunc(st.Presets, func(p Preset) bool { return p.ID == id })
	})
}

// ApplyPreset remet les réglages d'une ambiance gardée (rien ne part sur la télé avant « Lancer »).
func (s *Service) ApplyPreset(id string) bool {
	if !s.Pack() {
		return false
	}
	found := false
	s.Update(func(st *Settings) {
		for _, p := range st.Presets {
			if p.ID != id {
				continue
			}
			found = true
			st.Theme, st.Clock, st.Seconds = p.Theme, p.Clock, p.Seconds
			if p.Viz != nil {
				st.Viz = slices.Clone(p.Viz)
			}
			st.Mood = p.Mood
			if p.Mood == "MY_RADIO" && p.Radio != nil {
				if !slices.ContainsFunc(st.Radios, func(r Station) bool { return r.URL == p.Radio.URL }) {
					st.Radios = append([]Station{*p.Radio}, st.Radios...)
				}
				st.Radio = p.Radio.URL
			}
		}
	})
	return found
}

// PickRadio ajoute une radio à « Mes radios » (en tête, 20 au plus) et la choisit.
func (s *Service) PickRadio(r Station) bool {
	if !s.Pack() {
		return false
	}
	r.Name, r.Meta = cut(r.Name, 80), 0
	s.Update(func(st *Settings) {
		st.Radios = slices.DeleteFunc(st.Radios, func(x Station) bool { return x.URL == r.URL })
		st.Radios = append([]Station{r}, st.Radios...)
		if len(st.Radios) > 20 {
			st.Radios = st.Radios[:20]
		}
		st.Radio, st.Mood = r.URL, "MY_RADIO"
	})
	return true
}

// ForgetRadio retire une radio de « Mes radios ».
func (s *Service) ForgetRadio(url string) {
	s.Update(func(st *Settings) {
		st.Radios = slices.DeleteFunc(st.Radios, func(x Station) bool { return x.URL == url })
		if st.Radio == url {
			st.Radio = ""
			if len(st.Radios) > 0 {
				st.Radio = st.Radios[0].URL
			}
		}
	})
}

// AddMusic ajoute des morceaux à « Ma musique » (300 au plus) et la choisit.
func (s *Service) AddMusic(tracks []Track) bool {
	if !s.Pack() {
		return false
	}
	if len(tracks) == 0 {
		return true
	}
	s.Update(func(st *Settings) {
		for _, t := range tracks {
			if !slices.ContainsFunc(st.Music, func(x Track) bool { return x.Path == t.Path }) {
				st.Music = append(st.Music, t)
			}
		}
		if len(st.Music) > 300 {
			st.Music = st.Music[len(st.Music)-300:]
		}
		st.Mood = "MY_MUSIC"
	})
	return true
}
