// Package safefs ouvre un fichier d'un dossier partagé, et rien d'autre. Le chemin vient du catalogue, jamais du réseau,
// mais il est vérifié à chaque ouverture : le disque a pu changer depuis (dossier remplacé par un lien, par exemple).
package safefs

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
)

// Open ouvre le fichier rel (séparé par des « / ») du dossier root, en lecture seule.
// os.Root garantit, même si le disque change pendant l'ouverture, qu'aucun « .. » ni aucun lien ne fait sortir du dossier.
func Open(root, rel string) (*os.File, fs.FileInfo, error) {
	if rel == "." || !filepath.IsLocal(filepath.FromSlash(rel)) || path.Clean(rel) != rel {
		return nil, nil, apierr.FileNotFound
	}
	for _, part := range strings.Split(rel, "/") {
		if HiddenName(part) {
			return nil, nil, apierr.FileNotFound
		}
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, nil, RootError(root, err)
	}
	defer r.Close()
	name := filepath.FromSlash(rel)
	// Lien, dossier, tube… : refusé avant d'ouvrir (ouvrir un tube bloquerait).
	before, err := r.Lstat(name)
	if err != nil {
		return nil, nil, fileError(err)
	}
	if !before.Mode().IsRegular() {
		return nil, nil, apierr.FileNotFound
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, nil, fileError(err)
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		f.Close()
		return nil, nil, apierr.FileNotFound
	}
	return f, info, nil
}

func fileError(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return apierr.AccessDenied
	}
	return apierr.FileNotFound
}

// RootError dit pourquoi un dossier partagé ne s'ouvre pas : disque débranché, dossier disparu ou accès refusé.
func RootError(root string, err error) *apierr.Error {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return apierr.AccessDenied
	case !errors.Is(err, fs.ErrNotExist):
		return apierr.DiskMissing
	case removable(root):
		return apierr.DiskMissing
	}
	return apierr.FolderNotFound
}

func removable(root string) bool {
	if runtime.GOOS == "windows" {
		_, err := os.Stat(filepath.VolumeName(root) + `\`)
		return err != nil
	}
	for _, base := range []string{"/media/", "/run/media/", "/mnt/", "/Volumes/"} {
		if strings.HasPrefix(root, base) {
			return true
		}
	}
	return false
}

// HiddenName : fichiers cachés et dossiers techniques, jamais montrés.
func HiddenName(name string) bool {
	if name == "" || name[0] == '.' {
		return true
	}
	switch strings.ToLower(name) {
	case "$recycle.bin", "system volume information", "recycler", // Windows
		"lost+found", "@eadir", "#recycle":
		return true
	}
	return false
}

// Dir vérifie qu'un sous-dossier est bien dans le dossier partagé, sans lien qui en sorte, et rend son chemin complet.
func Dir(root, rel string) (string, error) {
	if rel == "" {
		rel = "."
	}
	if !filepath.IsLocal(filepath.FromSlash(rel)) || path.Clean(rel) != rel {
		return "", apierr.FolderNotFound
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", RootError(root, err)
	}
	defer r.Close()
	i, err := r.Stat(filepath.FromSlash(rel))
	if err != nil || !i.IsDir() {
		return "", apierr.FolderNotFound
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}
