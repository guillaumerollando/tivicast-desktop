package ambiance

import (
	"os/exec"
	"syscall"
)

// lowPriority : FFmpeg tourne en priorité basse, sans fenêtre de console.
func lowPriority(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00004000 | 0x08000000} // BELOW_NORMAL_PRIORITY_CLASS | CREATE_NO_WINDOW
}

func afterStart(*exec.Cmd) {}
