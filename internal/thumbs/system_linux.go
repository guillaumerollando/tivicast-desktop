package thumbs

import (
	"context"
	"image"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// fromSystem utilise ffmpeg s'il est déjà installé (il n'est pas livré avec Tivicast), sinon le programme de miniatures
// du bureau (norme « thumbnailers » de GNOME), qui ne sait pas toujours lire le H.264 : sur Ubuntu, il lui manque un module.
func fromSystem(ctx context.Context, file, mime string) (image.Image, error) {
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		// Après le générique si la vidéo est assez longue, sinon plus tôt.
		for _, at := range []string{"180", "20", "1", "0"} {
			img, err := runThumbnailer(ctx, []string{"ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-ss", at, "-i", "file:%i", "-an", "-sn", "-dn",
				"-frames:v", "1", "-vf", "scale=iw*sar:ih,scale=%s:%s:force_original_aspect_ratio=decrease", "-threads", "1", "%o"}, file)
			if err == nil {
				return img, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
	}
	for _, cmd := range thumbnailers(mime) {
		if img, err := runThumbnailer(ctx, cmd, file); err == nil {
			return img, nil
		}
	}
	return nil, ErrNone
}

func thumbnailers(mime string) (out [][]string) {
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	for _, d := range filepath.SplitList(dirs) {
		files, _ := filepath.Glob(filepath.Join(d, "thumbnailers", "*.thumbnailer"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			var args, mimes []string
			for line := range strings.Lines(string(b)) {
				k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
				switch strings.TrimSpace(k) {
				case "Exec":
					args = strings.Fields(v)
				case "MimeType":
					mimes = strings.Split(strings.TrimSpace(v), ";")
				}
			}
			if len(args) == 0 || !slices.Contains(mimes, mime) {
				continue
			}
			if _, err := exec.LookPath(args[0]); err == nil {
				out = append(out, args)
			}
		}
	}
	return out
}

func runThumbnailer(ctx context.Context, args []string, file string) (image.Image, error) {
	dir, err := os.MkdirTemp("", "tivicast-miniature")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	png := filepath.Join(dir, "image.png")
	r := strings.NewReplacer("%u", (&url.URL{Scheme: "file", Path: file}).String(), "%i", file, "%o", png, "%s", strconv.Itoa(size), "%%", "%")
	real := make([]string, len(args))
	for i, a := range args {
		real[i] = r.Replace(a)
	}
	c := exec.CommandContext(ctx, real[0], real[1:]...)
	if err := c.Start(); err != nil {
		return nil, err
	}
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, c.Process.Pid, 10) // passe après ce que fait l'utilisateur
	if err := c.Wait(); err != nil {
		return nil, err
	}
	f, err := os.Open(png)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Decode(f)
}
