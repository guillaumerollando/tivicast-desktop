//go:build !windows

package watch

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// inotifyCount : instances inotify ouvertes par ce programme (Linux).
func inotifyCount(t *testing.T) int {
	t.Helper()
	list, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("pas de /proc")
	}
	n := 0
	for _, e := range list {
		if l, err := os.Readlink(filepath.Join("/proc/self/fd", e.Name())); err == nil && l == "anon_inode:inotify" {
			n++
		}
	}
	return n
}

func wait(t *testing.T, w Watcher, want string) {
	t.Helper()
	limit := time.After(5 * time.Second)
	for {
		select {
		case e, ok := <-w.Events():
			if !ok {
				t.Fatal("surveillance fermée")
			}
			if e.Path == want {
				return
			}
		case <-limit:
			t.Fatalf("pas d'événement pour %s", want)
		}
	}
}

// Vécu le 2026-12-22 : « couldn't initialize inotify: too many open files » au deuxième dossier partagé, sur un bureau
// où les autres programmes tenaient déjà presque toutes les instances permises (128). Tous les dossiers en partagent
// désormais une seule, et chacun ne reçoit que ses changements.
func TestUneSeuleInstance(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("inotify")
	}
	before := inotifyCount(t)
	var all []Watcher
	var roots []string
	for range 20 {
		d := t.TempDir()
		w, err := New(d)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, w)
		roots = append(roots, d)
	}
	if got := inotifyCount(t) - before; got != 1 {
		t.Fatalf("%d instances inotify pour 20 dossiers, attendu 1", got)
	}
	sub := filepath.Join(roots[3], "Séries")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	wait(t, all[3], sub)
	if err := all[3].Add(sub); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(sub, "Film.mkv")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	wait(t, all[3], f)
	// Les autres dossiers n'ont rien reçu.
	for i, w := range all {
		if i == 3 {
			continue
		}
		select {
		case e := <-w.Events():
			t.Fatalf("dossier %d : événement d'un autre dossier %+v", i, e)
		default:
		}
	}
	// Un dossier arrêté ne coupe pas les autres.
	all[0].Close()
	if _, ok := <-all[0].Events(); ok {
		t.Fatal("événements après Close")
	}
	g := filepath.Join(roots[5], "Autre.mp4")
	if err := os.WriteFile(g, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	wait(t, all[5], g)
	for _, w := range all[1:] {
		w.Close()
	}
	if got := inotifyCount(t) - before; got != 0 {
		t.Fatalf("%d instances inotify restées ouvertes", got)
	}
	// Et une nouvelle surveillance rouvre une instance.
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if got := inotifyCount(t) - before; got != 1 {
		t.Fatalf("%d instances après réouverture", got)
	}
}

// Un dossier qui ne lit pas ses événements ne bloque personne : au-delà de maxQueue, il devra tout relire.
func TestFileTropLongue(t *testing.T) {
	n := &notify{out: make(chan Event), done: make(chan struct{}), wake: make(chan struct{}, 1)}
	for range maxQueue + 10 {
		n.push(Event{Path: "/x"})
	}
	if len(n.q) != 10 || !n.q[0].Lost {
		t.Fatalf("file : %d événements, premier %+v", len(n.q), n.q[0])
	}
}
