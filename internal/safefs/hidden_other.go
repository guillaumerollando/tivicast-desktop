//go:build !windows

package safefs

import "io/fs"

// HiddenInfo : attributs « caché » et « système » de Windows ; ailleurs, seul le nom compte.
func HiddenInfo(fs.FileInfo) bool { return false }
