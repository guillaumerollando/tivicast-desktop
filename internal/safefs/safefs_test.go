package safefs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
)

func write(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, to, from string) {
	t.Helper()
	if err := os.Symlink(to, from); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("liens symboliques interdits à ce compte Windows")
		}
		t.Fatal(err)
	}
}

func refused(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if f, _, err := Open(root, p); err == nil {
			f.Close()
			t.Errorf("%q ouvert", p)
		}
	}
}

func TestOpen(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "films")
	write(t, filepath.Join(root, "a", "film.mkv"))
	write(t, filepath.Join(root, ".cache", "film.mkv"))
	write(t, filepath.Join(root, "a", ".film.mkv"))
	write(t, filepath.Join(base, "secret.mkv"))
	f, _, err := Open(root, "a/film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	refused(t, root, "../secret.mkv", "a/../../secret.mkv", "a/../a/film.mkv", "./a/film.mkv", "a//film.mkv", "",
		".", "..", "a", "/absolu.mkv", filepath.ToSlash(filepath.Join(base, "secret.mkv")), ".cache/film.mkv", "a/.film.mkv",
		"a/absent.mkv", "a/film.mkv/", "a/film.mkv\x00")
	if runtime.GOOS == "windows" {
		refused(t, root, `..\secret.mkv`, `C:\absolu.mkv`, "C:secret.mkv", "NUL", "a/film.mkv:flux")
	}
}

func TestOpenLiens(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "films")
	write(t, filepath.Join(root, "vrai.mkv"))
	write(t, filepath.Join(base, "dehors", "secret.mkv"))
	link(t, filepath.Join(base, "dehors", "secret.mkv"), filepath.Join(root, "fichier.mkv"))
	link(t, filepath.Join(base, "dehors"), filepath.Join(root, "dossier"))
	link(t, "../dehors", filepath.Join(root, "relatif"))
	link(t, "vrai.mkv", filepath.Join(root, "dedans.mkv"))
	refused(t, root, "fichier.mkv", "dossier/secret.mkv", "relatif/secret.mkv", "dedans.mkv")
	// Le dossier partagé peut lui-même être atteint par un lien : c'est l'utilisateur qui l'a choisi.
	link(t, root, filepath.Join(base, "raccourci"))
	f, _, err := Open(filepath.Join(base, "raccourci"), "vrai.mkv")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestDossierAbsent(t *testing.T) {
	if _, _, err := Open(filepath.Join(t.TempDir(), "parti"), "a.mkv"); apierr.From(err) != apierr.FolderNotFound {
		t.Fatal(err)
	}
}
