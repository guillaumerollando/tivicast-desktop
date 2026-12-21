package system

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	runName     = "Tivicast"
)

// SetAutostart règle le lancement avec la session, pour ce compte seulement : aucun droit administrateur.
func SetAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(runName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	// Coupé auparavant dans le Gestionnaire des tâches : l'utilisateur vient de le redemander ici.
	if a, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE); err == nil {
		_ = a.DeleteValue(runName)
		a.Close()
	}
	return k.SetStringValue(runName, `"`+exe+`" --background`)
}

// Autostart dit si le programme se lance avec la session.
func Autostart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if _, _, err := k.GetStringValue(runName); err != nil {
		return false
	}
	if a, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.QUERY_VALUE); err == nil {
		defer a.Close()
		// Le Gestionnaire des tâches note ici ce que l'utilisateur a désactivé (premier octet impair).
		if b, _, err := a.GetBinaryValue(runName); err == nil && len(b) > 0 && b[0]&1 == 1 {
			return false
		}
	}
	return true
}

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	powerCreateRequest = kernel32.NewProc("PowerCreateRequest")
	powerSetRequest    = kernel32.NewProc("PowerSetRequest")
	powrprof           = windows.NewLazySystemDLL("powrprof.dll")
	registerSuspend    = powrprof.NewProc("PowerRegisterSuspendResumeNotification")
	unregisterSuspend  = powrprof.NewProc("PowerUnregisterSuspendResumeNotification")
)

// reasonContext est REASON_CONTEXT, dans sa forme simple (un texte). Le reste de la structure n'est là que pour la taille.
type reasonContext struct {
	version uint32
	flags   uint32
	reason  *uint16
	_       [2]uintptr
}

// Awake empêche la mise en veille automatique ; l'écran, lui, peut s'éteindre. Visible avec « powercfg /requests ».
type Awake struct {
	mu sync.Mutex
	h  windows.Handle
}

// Hold empêche la veille, avec une raison que Windows peut montrer.
func (a *Awake) Hold(reason string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.h != 0 {
		return nil
	}
	text, err := windows.UTF16PtrFromString(reason)
	if err != nil {
		return err
	}
	r, _, e := powerCreateRequest.Call(uintptr(unsafe.Pointer(&reasonContext{flags: 1, reason: text})))
	h := windows.Handle(r)
	if h == 0 || h == windows.InvalidHandle {
		return e
	}
	if ok, _, e := powerSetRequest.Call(uintptr(h), 1); ok == 0 { // 1 : PowerRequestSystemRequired
		windows.CloseHandle(h)
		return e
	}
	a.h = h
	return nil
}

// Release rend la veille au système.
func (a *Awake) Release() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.h != 0 {
		windows.CloseHandle(a.h)
		a.h = 0
	}
}

type suspendParams struct {
	callback uintptr
	context  uintptr
}

// OnSleep appelle fn(true) juste avant la mise en veille et fn(false) au réveil.
func OnSleep(fn func(sleeping bool)) (stop func()) {
	if registerSuspend.Find() != nil {
		return func() {}
	}
	p := &suspendParams{callback: syscall.NewCallback(func(_, kind, _ uintptr) uintptr {
		switch kind {
		case 4: // PBT_APMSUSPEND
			fn(true)
		case 18: // PBT_APMRESUMEAUTOMATIC
			fn(false)
		}
		return 0
	})}
	var h uintptr
	if r, _, _ := registerSuspend.Call(2, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&h))); r != 0 { // 2 : DEVICE_NOTIFY_CALLBACK
		return func() {}
	}
	return func() {
		unregisterSuspend.Call(h)
		_ = p
	}
}

// CheckFirewall cherche une règle qui bloque ce programme : c'est ce que Windows crée quand on répond non à sa question,
// ou quand le compte n'est pas administrateur. La liste se lit sans droit particulier.
func CheckFirewall() Firewall {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`, registry.QUERY_VALUE)
	if err != nil {
		return FirewallMaybe
	}
	defer k.Close()
	exe, err := os.Executable()
	if err != nil {
		return FirewallMaybe
	}
	names, err := k.ReadValueNames(-1)
	if err != nil {
		return FirewallMaybe
	}
	allowed := false
	for _, n := range names {
		v, _, err := k.GetStringValue(n)
		if err != nil {
			continue
		}
		var app string
		active, block, in := false, false, false
		for _, p := range strings.Split(v, "|") {
			key, val, _ := strings.Cut(p, "=")
			switch strings.ToLower(key) {
			case "app":
				app, _ = registry.ExpandString(val)
			case "active":
				active = strings.EqualFold(val, "TRUE")
			case "action":
				block = strings.EqualFold(val, "Block")
			case "dir":
				in = strings.EqualFold(val, "In")
			}
		}
		if active && in && strings.EqualFold(app, exe) {
			if block {
				return FirewallBlocked
			}
			allowed = true
		}
	}
	if allowed {
		return FirewallOK
	}
	return FirewallMaybe
}

// OpenURL ouvre un lien avec le programme habituel.
func OpenURL(u string) error {
	p, err := windows.UTF16PtrFromString(u)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL)
}

// TrayAvailable : toujours vrai ici.
func TrayAvailable() bool { return true }

// MenuEntry : rien à faire ici, l'icône est dans le programme.
func MenuEntry([]byte, string) error { return nil }

// Reveal montre un fichier, ou ouvre un dossier, dans l'Explorateur.
func Reveal(path string, dir bool) error {
	line := `explorer.exe /select,"` + path + `"` // un nom de fichier Windows ne contient jamais de guillemet
	if dir {
		line = `explorer.exe "` + path + `"`
	}
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"))
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: line}
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }() // l'Explorateur rend une erreur même quand tout va bien
	return nil
}
