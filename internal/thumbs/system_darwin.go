package thumbs

import (
	"context"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// fromSystem demande la miniature à Coup d'œil (Quick Look).
func fromSystem(ctx context.Context, file, _ string) (image.Image, error) {
	dir, err := os.MkdirTemp("", "tivicast-miniature")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := exec.CommandContext(ctx, "/usr/bin/qlmanage", "-t", "-s", strconv.Itoa(size), "-o", dir, file).Run(); err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, filepath.Base(file)+".png"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Decode(f)
}
