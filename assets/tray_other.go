//go:build !windows

package assets

import _ "embed"

//go:embed tray.png
var Tray []byte

//go:embed tray-paused.png
var TrayPaused []byte
