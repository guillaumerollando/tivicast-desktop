//go:build !windows

package watch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// Linux : inotify, un abonnement par dossier. macOS : kqueue pour l'instant, correct pour des dossiers de taille
// courante mais gourmand pour des milliers de fichiers (à remplacer par FSEvents).
//
// Une seule instance inotify pour tous les dossiers partagés : le système n'en accorde que 128 par compte
// (fs.inotify.max_user_instances), partagées avec tous les programmes ouverts (éditeurs, navigateurs, bureau…). Avec
// une instance par dossier, le partage d'un dossier de plus échouait (« too many open files ») sur un bureau chargé.
// Les événements sont rendus au dossier dont ils dépendent.

// maxQueue : au-delà, les changements en attente d'un dossier sont remplacés par « tout relire ».
const maxQueue = 4096

type hub struct {
	mu   sync.Mutex
	w    *fsnotify.Watcher
	subs map[*notify]struct{}
	dirs map[string]int // abonnements du système, et combien de dossiers les demandent
}

var shared = &hub{}

type notify struct {
	root string
	dirs map[string]bool // gardé par shared.mu
	out  chan Event
	done chan struct{}
	once sync.Once

	qmu  sync.Mutex
	q    []Event
	wake chan struct{}
}

// New surveille root.
func New(root string) (Watcher, error) {
	return shared.watch(root)
}

func (h *hub) watch(root string) (*notify, error) {
	root = filepath.Clean(root)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.w == nil {
		w, err := fsnotify.NewWatcher()
		if err != nil {
			return nil, err
		}
		h.w, h.subs, h.dirs = w, map[*notify]struct{}{}, map[string]int{}
		go h.run(w)
	}
	n := &notify{root: root, dirs: map[string]bool{}, out: make(chan Event, 64), done: make(chan struct{}), wake: make(chan struct{}, 1)}
	h.subs[n] = struct{}{}
	if err := h.add(n, root); err != nil {
		h.drop(n)
		return nil, err
	}
	go n.pump()
	return n, nil
}

// add abonne dir pour n ; h.mu tenu.
func (h *hub) add(n *notify, dir string) error {
	dir = filepath.Clean(dir)
	// Toujours redemandé au système, même déjà abonné : un dossier renommé garde l'abonnement de son ancien nom, que
	// le retrait de cet ancien nom vient de couper (catalog : walk, puis partial).
	if err := h.w.Add(dir); err != nil {
		return err
	}
	if n.dirs[dir] {
		return nil
	}
	h.dirs[dir]++
	n.dirs[dir] = true
	return nil
}

// remove désabonne dir pour n ; h.mu tenu.
func (h *hub) remove(n *notify, dir string) {
	dir = filepath.Clean(dir)
	if !n.dirs[dir] {
		return
	}
	delete(n.dirs, dir)
	if h.dirs[dir]--; h.dirs[dir] <= 0 {
		delete(h.dirs, dir)
		_ = h.w.Remove(dir) // déjà parti si le dossier a été supprimé
	}
}

// drop retire n ; la dernière surveillance arrêtée ferme l'instance. h.mu tenu.
func (h *hub) drop(n *notify) {
	if _, ok := h.subs[n]; !ok {
		return
	}
	for d := range n.dirs {
		h.remove(n, d)
	}
	delete(h.subs, n)
	if len(h.subs) == 0 && h.w != nil {
		_ = h.w.Close()
		h.w, h.subs, h.dirs = nil, nil, nil
	}
}

// owner : le dossier surveillé qui contient p (le plus profond, si deux se contiennent) ; h.mu tenu.
func (h *hub) owner(p string) *notify {
	var best *notify
	for n := range h.subs {
		if (p == n.root || strings.HasPrefix(p, n.root+string(os.PathSeparator)) || n.root == string(os.PathSeparator)) &&
			(best == nil || len(n.root) > len(best.root)) {
			best = n
		}
	}
	return best
}

func (h *hub) run(w *fsnotify.Watcher) {
	for {
		select {
		case e, ok := <-w.Events:
			if !ok {
				return
			}
			if e.Op == fsnotify.Chmod {
				continue
			}
			h.mu.Lock()
			if h.w == w {
				if n := h.owner(e.Name); n != nil {
					n.push(Event{Path: e.Name, Write: e.Op&^fsnotify.Chmod == fsnotify.Write})
				}
			}
			h.mu.Unlock()
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			if !errors.Is(err, fsnotify.ErrEventOverflow) {
				continue
			}
			h.mu.Lock()
			if h.w == w {
				for n := range h.subs {
					n.push(Event{Lost: true})
				}
			}
			h.mu.Unlock()
		}
	}
}

// push range un événement sans jamais attendre : un dossier occupé à tout relire ne retient pas les autres.
func (n *notify) push(e Event) {
	n.qmu.Lock()
	if len(n.q) >= maxQueue {
		n.q = append(n.q[:0], Event{Lost: true})
	} else {
		n.q = append(n.q, e)
	}
	n.qmu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *notify) pump() {
	defer close(n.out)
	for {
		select {
		case <-n.wake:
		case <-n.done:
			return
		}
		n.qmu.Lock()
		q := n.q
		n.q = nil
		n.qmu.Unlock()
		for _, e := range q {
			select {
			case n.out <- e:
			case <-n.done:
				return
			}
		}
	}
}

func (n *notify) Add(dir string) error {
	shared.mu.Lock()
	defer shared.mu.Unlock()
	if _, ok := shared.subs[n]; !ok {
		return errors.New("surveillance arrêtée")
	}
	return shared.add(n, dir)
}

func (n *notify) Remove(dir string) {
	shared.mu.Lock()
	defer shared.mu.Unlock()
	if _, ok := shared.subs[n]; ok {
		shared.remove(n, dir)
	}
}

func (n *notify) Events() <-chan Event { return n.out }

func (n *notify) Close() {
	n.once.Do(func() {
		close(n.done)
		shared.mu.Lock()
		shared.drop(n)
		shared.mu.Unlock()
	})
}
