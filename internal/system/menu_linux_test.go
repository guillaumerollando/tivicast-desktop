package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListeDesApplications(t *testing.T) {
	data, sys, dir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_DATA_DIRS", sys)
	t.Setenv("APPIMAGE", "/home/moi/Mes films/Tivicast.AppImage")
	file := filepath.Join(data, "applications", AppID+".desktop")
	if err := MenuEntry([]byte("image"), dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	if s := string(b); !strings.Contains(s, `Exec="/home/moi/Mes films/Tivicast.AppImage"`) || !strings.Contains(s, "Icon="+filepath.Join(dir, "icon.png")) {
		t.Error(s)
	}
	// Installé ensuite par un paquet : notre fiche s'efface.
	pkg := filepath.Join(sys, "applications", AppID+".desktop")
	if err := os.MkdirAll(filepath.Dir(pkg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pkg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MenuEntry([]byte("image"), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("deux fiches pour le même programme")
	}
	// Une fiche écrite par l'utilisateur n'est jamais touchée.
	if err := os.WriteFile(file, []byte("à moi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MenuEntry([]byte("image"), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "à moi" {
		t.Error("fiche de l'utilisateur modifiée")
	}
}
