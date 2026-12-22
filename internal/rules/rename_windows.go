package rules

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// rename : MoveFileEx sans MOVEFILE_REPLACE_EXISTING, donc jamais d'écrasement.
func rename(src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	err = windows.MoveFileEx(from, to, 0)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_NOT_SAME_DEVICE):
		return errOtherDisk
	case errors.Is(err, windows.ERROR_ALREADY_EXISTS), errors.Is(err, windows.ERROR_FILE_EXISTS):
		if !taken(src, dst) { // même fichier, seules les majuscules changent
			return os.Rename(src, dst)
		}
		return fs.ErrExist
	}
	return &os.LinkError{Op: "rename", Old: src, New: dst, Err: err}
}
