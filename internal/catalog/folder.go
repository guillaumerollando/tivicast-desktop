package catalog

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/safefs"
	"github.com/rollandostudio/tivicast-desktop/internal/watch"
)

const (
	quiet   = 700 * time.Millisecond // calme attendu avant de relire, pour regrouper une rafale de changements
	maxWait = 5 * time.Second        // mais pas plus longtemps que ça
	settle  = 2 * time.Second        // un fichier modifié à l'instant est peut-être encore en cours de copie
	maxDeep = 40
)

// folder est un dossier partagé ; une seule goroutine le lit, à la demande ou quand le système signale un changement.
type folder struct {
	c              *Catalog
	id, name, root string

	// Protégés par c.mu.
	fault    *apierr.Error
	scanning bool
	first    bool
	verified time.Time

	check chan struct{}
	quit  chan struct{}
	done  chan struct{}
	once  sync.Once

	// Réservés à la goroutine du dossier.
	w      watch.Watcher
	dirs   map[string]bool // sous-dossiers déjà lus et surveillés
	unseen int             // sous-dossiers que le système n'a pas pu surveiller (limite atteinte), dits une fois
}

func newFolder(c *Catalog, id, name, root string) *folder {
	return &folder{c: c, id: id, name: name, root: root, scanning: true, first: true, verified: time.Now(),
		check: make(chan struct{}, 1), quit: make(chan struct{}), done: make(chan struct{}), dirs: map[string]bool{}}
}

func (f *folder) wake() {
	select {
	case f.check <- struct{}{}:
	default:
	}
}

func (f *folder) stop() {
	f.once.Do(func() { close(f.quit) })
	<-f.done
}

func (f *folder) run() {
	defer close(f.done)
	defer func() {
		if f.w != nil {
			f.w.Close()
		}
	}()
	growing := f.full()
	dirty := map[string]bool{} // sous-dossiers à relire
	all := false
	var since time.Time
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	plan := func(d time.Duration) {
		if since.IsZero() {
			since = time.Now()
		}
		if left := maxWait - time.Since(since); d > left {
			d = max(left, 0)
		}
		timer.Reset(d)
	}
	if len(growing) > 0 {
		plan(settle)
	}
	for {
		var evs <-chan watch.Event
		if f.w != nil {
			evs = f.w.Events()
		}
		select {
		case <-f.quit:
			return
		case <-f.check:
			growing = f.full()
			clear(dirty)
			if len(growing) > 0 {
				plan(settle)
			}
		case e, ok := <-evs:
			if !ok { // surveillance arrêtée par le système : disque retiré ou dossier supprimé
				f.w.Close()
				f.w = nil
				all = true
				plan(quiet)
				continue
			}
			rel, inside := f.rel(e.Path)
			switch {
			case e.Lost || rel == "":
				all = true
			case !inside || safefs.HiddenName(path.Base(rel)):
				continue
			case e.Write && !isMedia(rel):
				continue
			case e.Write && growing[rel]:
				continue // copie en cours : le minuteur s'en occupe déjà
			default:
				dirty[dirOf(rel)] = true
			}
			plan(quiet)
		case <-timer.C:
			since = time.Time{}
			// Les fichiers en cours de copie : on regarde seulement s'ils ont fini de changer.
			for p := range growing {
				if !f.stillGrowing(p) {
					dirty[dirOf(p)] = true
					delete(growing, p)
				}
			}
			if all {
				growing = f.full()
			} else if len(dirty) > 0 {
				for p := range f.partial(dirty) {
					growing[p] = true
				}
			}
			all = false
			clear(dirty)
			if len(growing) > 0 {
				plan(settle)
			}
		}
	}
}

func (f *folder) rel(p string) (string, bool) {
	r, err := filepath.Rel(f.root, p)
	if err != nil || !filepath.IsLocal(r) {
		return "", err != nil
	}
	if r == "." {
		return "", true
	}
	return filepath.ToSlash(r), true
}

func (f *folder) abs(rel string) string { return filepath.Join(f.root, filepath.FromSlash(rel)) }

func (f *folder) stillGrowing(rel string) bool {
	i, err := os.Lstat(f.abs(rel))
	return err == nil && recent(i)
}

func recent(i fs.FileInfo) bool {
	age := time.Since(i.ModTime())
	return age >= -time.Second && age < settle
}

// result est ce qu'une lecture a trouvé, et la partie du dossier qu'elle couvre.
type result struct {
	found   map[string]*Item
	growing map[string]bool
	scopes  []string        // dossiers relus
	skip    map[string]bool // sous-dossiers non relus, dont on garde les vidéos
	failed  map[string]bool // sous-dossiers illisibles : idem
	fresh   []string        // sous-dossiers nouveaux, à surveiller
	moves   int64           // Catalog.Moves au début de la lecture
}

// covers : la lecture a-t-elle pu voir ce fichier s'il existait encore ?
func (r *result) covers(rel string) bool {
	for d := dirOf(rel); ; d = dirOf(d) {
		if r.failed[d] {
			return false
		}
		for _, s := range r.scopes {
			if s == d {
				return true
			}
		}
		if r.skip[d] || d == "" {
			return false
		}
	}
}

func (f *folder) newResult() *result {
	r := newResult()
	r.moves = f.c.Moves()
	return r
}

func newResult() *result {
	return &result{found: map[string]*Item{}, growing: map[string]bool{}, skip: map[string]bool{}, failed: map[string]bool{}}
}

// full relit tout le dossier.
func (f *folder) full() map[string]bool {
	if i, err := os.Stat(f.root); err != nil || !i.IsDir() {
		if err == nil {
			err = fs.ErrNotExist
		}
		// Disque débranché ou dossier disparu : on garde la liste, elle resservira quand il reviendra.
		if f.w != nil {
			f.w.Close()
			f.w = nil
		}
		f.c.setState(f, safefs.RootError(f.root, err), false)
		return map[string]bool{}
	}
	f.c.setState(f, nil, true)
	if f.w == nil {
		w, err := watch.New(f.root)
		if err != nil {
			f.c.log.Warn("dossier non surveillé, il sera vérifié à l'ouverture de l'appli", "dossier", f.id, "err", err)
		} else {
			f.w = w
		}
	}
	f.dirs = map[string]bool{}
	r := f.newResult()
	r.scopes = []string{""}
	f.walk("", 0, r)
	f.c.apply(f, r)
	f.c.setState(f, nil, false)
	return r.growing
}

// partial ne relit que les sous-dossiers qui ont changé.
func (f *folder) partial(dirty map[string]bool) map[string]bool {
	if _, err := os.Stat(f.root); err != nil {
		return f.full()
	}
	r := f.newResult()
	for d := range dirty {
		// Un dossier disparu entre-temps : son parent dira ce qu'il en reste.
		for d != "" {
			if i, err := os.Lstat(f.abs(d)); err == nil && i.IsDir() {
				break
			}
			d = dirOf(d)
		}
		r.scopes = append(r.scopes, d)
		delete(f.dirs, d)
	}
	for _, d := range r.scopes {
		if !f.dirs[d] {
			f.walk(d, strings.Count(d, "/")+1, r)
		}
	}
	// Dossiers disparus ou déplacés : on arrête de surveiller l'ancien chemin, puis on confirme les nouveaux (un dossier
	// déplacé garde le même abonnement côté système).
	for d := range f.dirs {
		if _, err := os.Lstat(f.abs(d)); d != "" && errors.Is(err, fs.ErrNotExist) {
			delete(f.dirs, d)
			if f.w != nil {
				f.w.Remove(f.abs(d))
			}
		}
	}
	if f.w != nil {
		for _, d := range r.fresh {
			_ = f.w.Add(f.abs(d))
		}
	}
	f.c.apply(f, r)
	return r.growing
}

// walk lit un sous-dossier, et descend dans ceux qu'il ne connaît pas encore.
func (f *folder) walk(rel string, depth int, r *result) {
	if f.dirs[rel] || depth > maxDeep {
		return
	}
	select {
	case <-f.quit:
		r.failed[rel] = true
		return
	default:
	}
	// Surveiller avant de lire : rien ne peut se glisser entre les deux.
	if f.w != nil {
		// Une seule ligne dans le journal : la limite du système (fs.inotify.max_user_watches) atteinte, ce serait
		// sinon une ligne par sous-dossier. Ils sont relus à l'ouverture de l'appli.
		if err := f.w.Add(f.abs(rel)); err != nil {
			if f.unseen++; f.unseen == 1 {
				f.c.log.Warn("sous-dossier non surveillé", "dossier", f.id, "err", err)
			}
		}
	}
	list, err := os.ReadDir(f.abs(rel))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			r.failed[rel] = true // illisible n'est pas vide : on garde ce qu'on savait
			f.c.log.Warn("sous-dossier illisible", "dossier", f.id, "err", err)
		}
		return
	}
	f.dirs[rel] = true
	r.fresh = append(r.fresh, rel)
	var videos []*Item
	var subs []string
	for _, e := range list {
		name := e.Name()
		if safefs.HiddenName(name) || !utf8.ValidString(name) {
			continue
		}
		p := path.Join(rel, name)
		switch {
		case e.IsDir():
			if i, err := e.Info(); err != nil || safefs.HiddenInfo(i) {
				continue
			}
			if f.dirs[p] {
				r.skip[p] = true
			} else {
				f.walk(p, depth+1, r)
			}
		case !e.Type().IsRegular(): // les liens ne sont jamais suivis
		case subtitleTypes[ext(name)] != "":
			subs = append(subs, name)
		case videoTypes[ext(name)] != "":
			i, err := e.Info()
			if err != nil || safefs.HiddenInfo(i) {
				continue
			}
			if recent(i) || i.Size() == 0 {
				if recent(i) {
					r.growing[p] = true
				}
				if i.Size() == 0 {
					continue
				}
				if !f.known(p) {
					continue // pas encore montré : la copie n'est peut-être pas finie
				}
			}
			videos = append(videos, &Item{Folder: f.id, Path: p, Kind: "video", Mime: videoTypes[ext(name)], Size: i.Size(), Modified: i.ModTime().UnixMilli()})
		}
	}
	for _, v := range videos {
		for _, s := range subs {
			if lang, ok := subtitleFor(path.Base(v.Path), s); ok {
				v.Subtitles = append(v.Subtitles, Subtitle{Path: path.Join(rel, s), Lang: lang})
			}
		}
		r.found[v.Path] = v
	}
}

func (f *folder) known(rel string) bool {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	return f.c.byPath[f.id][rel] != nil
}
