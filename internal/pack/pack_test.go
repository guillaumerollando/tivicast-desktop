package pack

import (
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

func TestPack(t *testing.T) {
	dir := t.TempDir()
	devs := []config.Device{{ID: "a"}, {ID: "b"}}
	s := Open(dir, nil, devs)
	if s.Unlocked() {
		t.Fatal("ouvert sans téléphone")
	}
	changes := 0
	s.OnChange = func() { changes++ }
	s.FromPhone("a", false)
	if s.Unlocked() || changes != 0 {
		t.Fatal("ouvert par un non")
	}
	s.FromPhone("b", true)
	s.FromPhone("a", false) // l'autre téléphone n'a pas le pack : il reste ouvert
	if !s.Unlocked() || changes != 1 {
		t.Fatalf("pas ouvert (%d)", changes)
	}
	// Gardé d'un lancement à l'autre.
	if !Open(dir, nil, devs).Unlocked() {
		t.Fatal("pas gardé")
	}
	// Le téléphone qui l'a dit est oublié : refermé, et sur le disque aussi.
	s.Devices([]config.Device{{ID: "a"}})
	if s.Unlocked() || changes != 2 {
		t.Fatal("toujours ouvert après l'oubli")
	}
	if Open(dir, nil, devs).Unlocked() {
		t.Fatal("rouvert après l'oubli")
	}
	// Un fichier qui parle d'un téléphone qui n'est plus relié ne compte pas.
	s.FromPhone("a", true)
	if Open(dir, nil, nil).Unlocked() {
		t.Fatal("ouvert sans téléphone relié")
	}
	var nilStore *Store
	if nilStore.Unlocked() {
		t.Fatal("nil ouvert")
	}
}

// Un téléphone appairé de nouveau (son ancien identifiant disparaît sans Devices) ne compte plus.
func TestLinked(t *testing.T) {
	s := Open(t.TempDir(), nil, []config.Device{{ID: "a"}})
	linked := true
	s.Linked = func(string) bool { return linked }
	s.FromPhone("a", true)
	if !s.Unlocked() {
		t.Fatal("pas ouvert")
	}
	linked = false
	if s.Unlocked() {
		t.Fatal("ouvert par un téléphone qui n'est plus relié")
	}
}
