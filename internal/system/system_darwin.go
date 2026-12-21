package system

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
)

func agentFile() (string, error) {
	h, err := os.UserHomeDir()
	return filepath.Join(h, "Library", "LaunchAgents", AppID+".plist"), err
}

// SetAutostart règle le lancement avec la session, pour cet utilisateur seulement.
func SetAutostart(on bool) error {
	file, err := agentFile()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>--background</string></array>
<key>RunAtLoad</key><true/>
<key>ProcessType</key><string>Interactive</string>
</dict></plist>
`, AppID, html.EscapeString(exe)), 0o644)
}

// Autostart dit si le programme se lance avec la session.
func Autostart() bool {
	file, err := agentFile()
	if err != nil {
		return false
	}
	_, err = os.Stat(file)
	return err == nil
}

// Awake empêche la mise en veille automatique ; l'écran, lui, peut s'éteindre.
type Awake struct {
	mu  sync.Mutex
	cmd *exec.Cmd
}

// Hold s'appuie sur caffeinate, fourni par macOS ; il s'arrête tout seul si le programme disparaît (-w).
func (a *Awake) Hold(string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cmd != nil {
		return nil
	}
	c := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if err := c.Start(); err != nil {
		return err
	}
	a.cmd = c
	return nil
}

// Release rend la veille au système.
func (a *Awake) Release() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cmd != nil {
		_ = a.cmd.Process.Kill()
		_ = a.cmd.Wait()
		a.cmd = nil
	}
}

// OnSleep : pas encore fait sur macOS (l'appli voit alors la connexion se couper).
func OnSleep(func(bool)) (stop func()) { return func() {} }

// CheckFirewall : macOS pose lui-même la question au premier lancement.
func CheckFirewall() Firewall { return FirewallOK }

// OpenURL ouvre un lien avec le programme habituel.
func OpenURL(u string) error { return exec.Command("/usr/bin/open", u).Run() }

// TrayAvailable : toujours vrai ici.
func TrayAvailable() bool { return true }

// MenuEntry : rien à faire ici, l'icône est dans le programme.
func MenuEntry([]byte, string) error { return nil }

// Reveal montre un fichier, ou ouvre un dossier, dans le Finder.
func Reveal(path string, dir bool) error {
	if dir {
		return exec.Command("/usr/bin/open", "-a", "Finder", path).Run()
	}
	return exec.Command("/usr/bin/open", "-R", path).Run()
}
