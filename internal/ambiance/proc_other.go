//go:build !windows

package ambiance

import (
	"os/exec"
	"syscall"
)

func lowPriority(*exec.Cmd) {}

// afterStart : FFmpeg passe en priorité basse (comme « nice 10 ») : le reste du PC reste vif.
func afterStart(c *exec.Cmd) {
	if c.Process != nil {
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, c.Process.Pid, 10)
	}
}
