package thumbs

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
)

func write(t *testing.T, file string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(file, old, old)
}

func poster(t *testing.T, file string, w, h int, c color.Color) {
	t.Helper()
	write(t, file, nil)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, root string, n int) (*Store, map[string]string) {
	t.Helper()
	c := catalog.Open(t.TempDir(), slog.New(slog.DiscardHandler))
	t.Cleanup(c.Close)
	c.AddFolder("films", "Films", root, false)
	ids := map[string]string{}
	for end := time.Now().Add(10 * time.Second); len(ids) < n; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("vidéos non trouvées", ids)
		}
		for _, it := range c.Since("", 0).Items {
			ids[it.Path] = it.ID
		}
	}
	return New(c, filepath.Join(t.TempDir(), "miniatures")), ids
}

func load(t *testing.T, file string) image.Image {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestAffiches(t *testing.T) {
	root := t.TempDir()
	bad := []byte("pas une vidéo")
	write(t, filepath.Join(root, "Un.mkv"), bad)
	write(t, filepath.Join(root, "Deux.mkv"), bad)
	write(t, filepath.Join(root, "Seul", "Film.mkv"), bad)
	poster(t, filepath.Join(root, "Un.png"), 1000, 1500, color.RGBA{200, 0, 0, 255})
	poster(t, filepath.Join(root, "poster.png"), 10, 10, color.White) // à la racine : pour personne
	poster(t, filepath.Join(root, "Seul", "poster.png"), 100, 50, color.RGBA{0, 0, 200, 255})
	s, ids := open(t, root, 3)
	ctx := context.Background()

	file, err := s.File(ctx, ids["Un.mkv"])
	if err != nil {
		t.Fatal(err)
	}
	img := load(t, file)
	if b := img.Bounds(); b.Dx() != 320 || b.Dy() != 480 {
		t.Error("taille", b)
	}
	if r, g, _, _ := img.At(100, 100).RGBA(); r>>8 < 180 || g>>8 > 20 {
		t.Error("couleur", r>>8, g>>8)
	}
	if again, err := s.File(ctx, ids["Un.mkv"]); err != nil || again != file {
		t.Error("miniature refaite", again, err)
	}
	if f, err := s.File(ctx, ids["Seul/Film.mkv"]); err != nil || load(t, f).Bounds().Dx() != 100 {
		t.Error("affiche du sous-dossier", err)
	}
	if _, err := s.File(ctx, ids["Deux.mkv"]); !errors.Is(err, ErrNone) {
		t.Error("pas de miniature attendue :", err)
	}
	if _, err := s.File(ctx, "../../etc/passwd"); err == nil {
		t.Error("identifiant inconnu accepté")
	}
	// Une affiche remplacée est refaite, et l'ancienne ne reste pas.
	poster(t, filepath.Join(root, "Un.png"), 60, 60, color.White)
	if f, err := s.File(ctx, ids["Un.mkv"]); err != nil || f == file {
		t.Error("affiche non refaite", err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("ancienne miniature gardée")
	}
}

func TestLienRefuse(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "Un.mkv"), []byte("x"))
	poster(t, filepath.Join(out, "secret.png"), 10, 10, color.White)
	if err := os.Symlink(filepath.Join(out, "secret.png"), filepath.Join(root, "Un.png")); err != nil {
		t.Skip(err)
	}
	s, ids := open(t, root, 1)
	if _, err := s.File(context.Background(), ids["Un.mkv"]); !errors.Is(err, ErrNone) {
		t.Error("un lien vers l'extérieur ne doit pas servir d'affiche :", err)
	}
}

func TestMiniatureDuSysteme(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg absent : pas de vidéo d'essai")
	}
	root := t.TempDir()
	film := filepath.Join(root, "L'été 100% %u.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=green:s=640x360:d=3", film).CombinedOutput(); err != nil {
		t.Skip(strings.TrimSpace(string(out)))
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(film, old, old)
	s, ids := open(t, root, 1)
	f, err := s.File(context.Background(), ids[filepath.Base(film)])
	if err != nil {
		t.Fatal(err)
	}
	if b := load(t, f).Bounds(); b.Dx() != 480 || b.Dy() != 270 {
		t.Error(b)
	}
}
