//go:build !windows

package control

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

var systemLang = sync.OnceValue(func() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	if runtime.GOOS == "darwin" { // une appli lancée depuis le Finder n'a pas ces variables
		b, _ := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLocale").Output()
		return strings.TrimSpace(string(b))
	}
	return ""
})
