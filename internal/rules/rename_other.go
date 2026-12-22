//go:build !linux && !windows

package rules

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// rename : vérification juste avant, puis renommage (macOS).
func rename(src, dst string) error {
	if taken(src, dst) {
		return fs.ErrExist
	}
	err := os.Rename(src, dst)
	if errors.Is(err, syscall.EXDEV) {
		return errOtherDisk
	}
	return err
}
