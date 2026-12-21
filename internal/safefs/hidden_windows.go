package safefs

import (
	"io/fs"
	"syscall"
)

// HiddenInfo : attributs « caché » et « système » de Windows.
func HiddenInfo(i fs.FileInfo) bool {
	d, ok := i.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
}
