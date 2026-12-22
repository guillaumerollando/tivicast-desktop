package ambiance

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Le FFmpeg livré à côté du programme passe avant tout autre ; un encodeur qui ne répond pas est refusé.
func TestFFmpegBeside(t *testing.T) {
	sys, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg absent")
	}
	dir := t.TempDir()
	beside := filepath.Join(dir, exe("ffmpeg"))
	if err := os.Symlink(sys, beside); err != nil {
		t.Skip(err)
	}
	tl := &tool{dir: filepath.Join(dir, "donnees"), beside: beside}
	if enc := encoders(beside); pickEncoder(enc) == "" {
		t.Skip("ce ffmpeg n'a pas d'encodeur H.264 connu")
	}
	if got := tl.find(); got != beside {
		t.Fatalf("find = %q, attendu le FFmpeg livré %q", got, beside)
	}
	if tryEncode(sys, "h264_inexistant") {
		t.Fatal("un encodeur inconnu passe l'essai")
	}
	if e := pickEncoder(encoders(sys)); e == "libx264" && !tryEncode(sys, e) {
		t.Fatal("libx264 rate l'essai d'encodage")
	}
	if (&tool{dir: filepath.Join(dir, "vide"), beside: filepath.Join(dir, "absent")}).find() != "" {
		t.Fatal("un FFmpeg absent est trouvé")
	}
}

// macOS : plus de téléchargement, le FFmpeg livré suffit.
func TestFFmpegNoDownloadOnMac(t *testing.T) {
	for _, k := range []string{"darwin/amd64", "darwin/arm64"} {
		if _, ok := builds[k]; ok {
			t.Fatalf("téléchargement encore proposé pour %s", k)
		}
	}
}
