package titles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Garder la collection complète sur le disque, pour qu'elle marche sans Internet, et rien de plus : les fiches et les
// images d'un film qui n'est plus là sont effacées.

const settle = time.Hour // une image plus jeune sert peut-être à une fiche qui vient de s'ouvrir

// Sync reçoit toutes les vidéos de la collection. Il attend que les titres soient trouvés, efface ce qui ne sert plus,
// puis demande ce qui manque. Rend la main tout de suite.
func (s *Store) Sync(lang string, all []Guess) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(lang)
	s.owned = map[string][]Guess{}
	for _, g := range all {
		s.owned[g.Key] = append(s.owned[g.Key], g)
	}
	if s.again = true; !s.syncing {
		s.syncing = true
		go s.sync()
	}
}

func (s *Store) sync() {
	for {
		s.mu.Lock()
		if !s.again || s.ctx.Err() != nil {
			s.syncing = false
			s.mu.Unlock()
			return
		}
		if s.busy > 0 && !s.offline {
			s.mu.Unlock()
			select {
			case <-time.After(time.Second):
			case <-s.ctx.Done():
			}
			continue
		}
		s.again = false
		lang, list := s.lang, s.forget()
		s.mu.Unlock()
		s.clean(lang, list, settle)
		if err := s.fill(lang, list); err != nil && s.ctx.Err() == nil && !errors.Is(err, ErrOff) {
			s.log.Info("collection hors ligne incomplète, reprise à la prochaine ouverture", "err", err)
		}
	}
}

// title est un film ou une série de la collection, avec ses épisodes présents.
type title struct {
	Meta
	seasons map[int]map[int]bool
}

func (t title) sheet() string { return fmt.Sprintf("%s-%d.json", kind(t.Series), t.ID) }

// forget oublie les titres partis (sauf une correction faite à la main : elle resservira si le film revient) et rend
// ceux qui restent. À appeler avec le verrou.
func (s *Store) forget() map[string]title {
	out, gone := map[string]title{}, false
	for k, t := range s.index {
		files := s.owned[k]
		if len(files) == 0 {
			if !t.Fixed && !s.extra[k] {
				delete(s.index, k)
				gone = true
			}
			continue
		}
		if t.ID == 0 {
			continue
		}
		v := title{Meta: t.Meta, seasons: map[int]map[int]bool{}}
		if old, ok := out[v.sheet()]; ok {
			v = old
		}
		for _, g := range files {
			if t.Series {
				if v.seasons[g.Season] == nil {
					v.seasons[g.Season] = map[int]bool{}
				}
				v.seasons[g.Season][g.Episode] = true
			}
		}
		out[v.sheet()] = v
	}
	if gone {
		s.write()
	}
	return out
}

var sheetName = regexp.MustCompile(`^((?:movie|tv)-\d+)(?:-(\d+))?\.json$`)

func (s *Store) clean(lang string, list map[string]title, age time.Duration) {
	keep := map[string]bool{}
	for _, t := range list {
		keep[t.Poster], keep[t.Backdrop] = true, true
	}
	s.mu.Lock()
	for k := range s.extra {
		if t := s.index[k]; t != nil {
			keep[t.Poster], keep[t.Backdrop] = true, true
		}
	}
	s.mu.Unlock()
	dir := filepath.Join(s.dir, lang)
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		m := sheetName.FindStringSubmatch(f.Name())
		if m == nil {
			continue
		}
		t, ok := list[m[1]+".json"]
		if n, _ := strconv.Atoi(m[2]); ok && m[2] != "" {
			ok = t.seasons[n] != nil
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if !ok && (err != nil || old(f, age)) {
			_ = os.Remove(filepath.Join(dir, f.Name()))
			continue
		}
		var d Detail
		var eps []Episode
		if m[2] == "" && json.Unmarshal(b, &d) == nil {
			for _, i := range sheetImages(d) {
				keep[i[1]] = true
			}
		} else if json.Unmarshal(b, &eps) == nil {
			for _, e := range eps {
				keep[e.Still] = true
			}
		}
	}
	dir = filepath.Join(s.dir, "images")
	files, _ = os.ReadDir(dir)
	for _, f := range files {
		if _, name, ok := strings.Cut(f.Name(), "-"); ok && !keep[name] && old(f, age) {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}

func old(f os.DirEntry, age time.Duration) bool {
	i, err := f.Info()
	return err == nil && time.Since(i.ModTime()) >= age
}

// sheetImages : les images d'une fiche, à la taille où la fenêtre les montre.
func sheetImages(d Detail) [][2]string {
	out := [][2]string{{"w342", d.Poster}, {"w1280", d.Backdrop}, {"w500", d.Logo}}
	for _, p := range d.Cast {
		out = append(out, [2]string{"w185", p.Photo})
	}
	return out
}

// fill demande ce qui manque pour que la collection soit complète sans Internet, un titre à la fois : c'est un travail de
// fond, qui ne doit gêner ni la connexion ni la fenêtre.
func (s *Store) fill(lang string, list map[string]title) error {
	total := int64(0)
	files, _ := os.ReadDir(filepath.Join(s.dir, "images"))
	for _, f := range files {
		if i, err := f.Info(); err == nil {
			total += i.Size()
		}
	}
	image := func(size, name string) error {
		if name == "" || total > maxImages*9/10 {
			return nil
		}
		if _, err := os.Stat(s.imageFile(size, name)); err == nil {
			return nil
		}
		f, err := s.Image(s.ctx, size, name)
		if i, e := os.Stat(f); err == nil && e == nil {
			total += i.Size()
		}
		return err
	}
	stop := func(err error) bool { return err != nil && !errors.Is(err, errNotFound) }
	for _, t := range list {
		s.mu.Lock()
		changed := s.again || s.lang != lang
		s.mu.Unlock()
		if changed { // la collection a changé : on repart de la nouvelle liste
			return nil
		}
		if !s.Enabled() {
			return ErrOff
		}
		ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
		d, err := s.Detail(ctx, lang, t.Series, t.ID)
		cancel()
		if stop(err) {
			return err
		}
		for _, i := range append(sheetImages(d), [2]string{"w342", t.Poster}, [2]string{"w1280", t.Backdrop}) {
			if err := image(i[0], i[1]); stop(err) {
				return err
			}
		}
		for n, have := range t.seasons {
			eps, err := s.Season(s.ctx, lang, t.ID, n)
			if stop(err) {
				return err
			}
			for _, e := range eps {
				if have[e.Number] {
					if err := image("w300", e.Still); stop(err) {
						return err
					}
				}
			}
		}
	}
	return nil
}
