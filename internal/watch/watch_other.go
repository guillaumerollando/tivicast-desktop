//go:build !windows

package watch

import (
	"errors"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// Linux : inotify, un abonnement par dossier. macOS : kqueue pour l'instant, correct pour des dossiers de taille
// courante mais gourmand pour des milliers de fichiers (à remplacer par FSEvents).
type notify struct {
	w    *fsnotify.Watcher
	out  chan Event
	done chan struct{}
	once sync.Once
}

// New surveille root.
func New(root string) (Watcher, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if err := w.Add(root); err != nil {
		w.Close()
		return nil, err
	}
	n := &notify{w: w, out: make(chan Event, 64), done: make(chan struct{})}
	go n.run()
	return n, nil
}

func (n *notify) run() {
	defer close(n.out)
	for {
		var ev Event
		select {
		case e, ok := <-n.w.Events:
			if !ok {
				return
			}
			if e.Op == fsnotify.Chmod {
				continue
			}
			ev = Event{Path: e.Name, Write: e.Op&^fsnotify.Chmod == fsnotify.Write}
		case err, ok := <-n.w.Errors:
			if !ok {
				return
			}
			if !errors.Is(err, fsnotify.ErrEventOverflow) {
				continue
			}
			ev = Event{Lost: true}
		}
		select {
		case n.out <- ev:
		case <-n.done:
			return
		}
	}
}

func (n *notify) Add(dir string) error { return n.w.Add(dir) }
func (n *notify) Remove(dir string)    { _ = n.w.Remove(dir) }
func (n *notify) Events() <-chan Event { return n.out }
func (n *notify) Close() {
	n.once.Do(func() { close(n.done); _ = n.w.Close() })
}
