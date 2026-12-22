package mp4sub

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Un vrai MP4 (fait par FFmpeg s'il est là), sous-titré, puis relu par ffprobe et ffmpeg : la piste de texte est là,
// avec ses répliques, et l'image n'a pas bougé.
func TestPisteDeSousTitres(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg absent")
	}
	dir := t.TempDir()
	defer func(b int64) { block = b }(block)
	for _, faststart := range []bool{false, true} {
		block = 4096 // petits blocs : la lecture à cheval sur deux blocs est essayée aussi
		if faststart {
			block = 2 << 20
		}
		src := filepath.Join(dir, "film.mp4")
		args := []string{"-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=160x90:rate=10", "-t", "6", "-c:v", "libx264", "-pix_fmt", "yuv420p"}
		if faststart {
			args = append(args, "-movflags", "+faststart")
		}
		if out, err := exec.Command(ff, append(args, src)...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		b, _ := os.ReadFile(src)
		f, err := Open(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		p, err := f.Build([]Cue{{1000, 2500, "Bonjour <i>à tous</i>"}, {3000, 4000, "Deuxième réplique"}}, "fra")
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(p.Reader(bytes.NewReader(b)))
		if err != nil || int64(len(got)) != p.Size {
			t.Fatalf("%d/%d %v", len(got), p.Size, err)
		}
		out := filepath.Join(dir, "avec.mp4")
		_ = os.WriteFile(out, got, 0o600)
		srt, err := exec.Command(ff, "-loglevel", "error", "-i", out, "-map", "0:s:0", "-f", "srt", "-").CombinedOutput()
		if err != nil || !strings.Contains(string(srt), "Bonjour à tous") || !strings.Contains(string(srt), "00:00:03,000 --> 00:00:04,000") {
			t.Fatalf("faststart=%v : %v\n%s", faststart, err, srt)
		}
		a, _ := exec.Command(ff, "-loglevel", "error", "-i", src, "-map", "0:v", "-f", "md5", "-").Output()
		c, _ := exec.Command(ff, "-loglevel", "error", "-i", out, "-map", "0:v", "-f", "md5", "-").Output()
		if len(a) == 0 || !bytes.Equal(a, c) {
			t.Fatalf("faststart=%v : l'image a changé (%s / %s)", faststart, a, c)
		}
	}
}

func TestPasUnMP4(t *testing.T) {
	b := []byte("pas une vidéo du tout, juste du texte")
	if _, err := Open(bytes.NewReader(b), int64(len(b))); err == nil {
		t.Fatal("accepté")
	}
}
