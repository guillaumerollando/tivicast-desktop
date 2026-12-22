package home

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPrefs(t *testing.T) {
	dir := t.TempDir()
	if p := Load(dir); p.Order == nil || p.Styles == nil || p.Hidden == nil || p.Dismissed == nil {
		t.Fatalf("vides : %+v", p)
	}
	long := strings.Repeat("é", 200)
	if err := Save(dir, Prefs{Order: []string{"s:https://arte.tv/", "c:1"}, Styles: map[string]Style{"c:1": {Name: long, Icon: "star"}}}); err != nil {
		t.Fatal(err)
	}
	p, err := Update(dir, func(p *Prefs) { p.Order = append([]string{"f:n1"}, p.Order...) })
	if err != nil || len(p.Order) != 3 || p.Order[0] != "f:n1" || len([]rune(p.Styles["c:1"].Name)) != MaxName {
		t.Fatalf("%+v %v", p, err)
	}
	if i, err := os.Stat(filepath.Join(dir, File)); err != nil || (runtime.GOOS != "windows" && i.Mode().Perm() != 0o600) {
		t.Fatal(i, err)
	}
	if (Prefs{Styles: map[string]Style{"x": {Color: strings.Repeat("#", 40)}}}).Valid() {
		t.Fatal("couleur trop longue acceptée")
	}
}
