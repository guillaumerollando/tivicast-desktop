package photos

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// pictures : le dossier Images du bureau (norme XDG), sinon ~/Pictures.
func pictures() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "xdg-user-dir", "PICTURES").Output(); err == nil {
		// xdg-user-dir rend le dossier personnel quand le dossier Images n'est pas réglé.
		if d := strings.TrimSpace(string(out)); filepath.IsAbs(d) && filepath.Clean(d) != filepath.Clean(home) {
			return d
		}
	}
	return filepath.Join(home, "Pictures")
}
