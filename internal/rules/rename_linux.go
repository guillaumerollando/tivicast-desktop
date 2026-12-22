package rules

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// rename : renameat2 avec RENAME_NOREPLACE, donc jamais d'écrasement, même si un autre programme crée le fichier au même
// instant. Les systèmes de fichiers qui ne le connaissent pas passent par une vérification juste avant.
func rename(src, dst string) error {
	err := unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EXDEV):
		return errOtherDisk
	case errors.Is(err, unix.EEXIST):
		if !taken(src, dst) { // même fichier, seules les majuscules changent (disque qui les ignore)
			return os.Rename(src, dst)
		}
		return fs.ErrExist
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.ENOTSUP):
		return plainRename(src, dst)
	}
	return &os.LinkError{Op: "rename", Old: src, New: dst, Err: err}
}

func plainRename(src, dst string) error {
	if taken(src, dst) {
		return fs.ErrExist
	}
	err := os.Rename(src, dst)
	if errors.Is(err, unix.EXDEV) {
		return errOtherDisk
	}
	return err
}
