package rules

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// openFiles : Windows refuse de toute façon de déplacer un fichier ouvert ; le déplacement est alors retenté plus tard.
func openFiles() map[string]bool { return map[string]bool{} }

// Remote : dossier sur un partage réseau (\\serveur\partage, ou lecteur réseau Z:).
func Remote(root string) bool {
	if strings.HasPrefix(root, `\\`) {
		return true
	}
	v := filepath.VolumeName(root)
	if v == "" {
		return false
	}
	p, err := windows.UTF16PtrFromString(v + `\`)
	if err != nil {
		return false
	}
	return windows.GetDriveType(p) == windows.DRIVE_REMOTE
}
