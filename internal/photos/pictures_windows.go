package photos

import "golang.org/x/sys/windows"

// pictures : le dossier Images de Windows, là où il a été déplacé s'il l'a été.
func pictures() string {
	d, err := windows.KnownFolderPath(windows.FOLDERID_Pictures, 0)
	if err != nil {
		return ""
	}
	return d
}
