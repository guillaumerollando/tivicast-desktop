//go:build !linux && !windows

package photos

import (
	"os"
	"path/filepath"
)

// pictures : ~/Pictures (macOS le montre sous le nom « Images »).
func pictures() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Pictures")
}
