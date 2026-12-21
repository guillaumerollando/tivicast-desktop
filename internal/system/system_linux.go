package system

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"
)

func autostartFile() (string, error) {
	d, err := os.UserConfigDir()
	return filepath.Join(d, "autostart", AppID+".desktop"), err
}

// SetAutostart règle le lancement avec la session (norme XDG : GNOME, KDE, etc.). Aucun droit particulier.
func SetAutostart(on bool) error {
	file, err := autostartFile()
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
	if strings.ContainsAny(exe, "\n\r") {
		return errors.New("chemin du programme inattendu")
	}
	q := quote(exe)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, fmt.Appendf(nil, `[Desktop Entry]
Type=Application
Name=Tivicast pour PC
Name[en]=Tivicast for PC
Exec="%s" --background
Icon=%s
Terminal=false
X-GNOME-Autostart-enabled=true
`, q, AppID), 0o644)
}

// quote écrit un chemin pour la ligne Exec d'un fichier .desktop.
func quote(exe string) string {
	return strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`).Replace(exe)
}

const ownEntry = "X-Tivicast-Auto=true"

// MenuEntry ajoute le programme à la liste des applications de ce compte, s'il n'a pas été installé par un paquet
// (AppImage, essai). C'est aussi là que le bureau prend l'icône de la fenêtre.
func MenuEntry(icon []byte, dir string) error {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	file := filepath.Join(data, "applications", AppID+".desktop")
	old, err := os.ReadFile(file)
	if err == nil && !strings.Contains(string(old), ownEntry) {
		return nil // écrit par quelqu'un d'autre : on n'y touche pas
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	for _, d := range filepath.SplitList(dirs) {
		if _, err := os.Stat(filepath.Join(d, "applications", AppID+".desktop")); err == nil {
			if old != nil {
				return os.Remove(file) // installé par un paquet depuis : sa fiche suffit
			}
			return nil
		}
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	picture := filepath.Join(dir, "icon.png")
	if strings.ContainsAny(exe+picture, "\n\r") {
		return errors.New("chemin du programme inattendu")
	}
	esc := strings.NewReplacer(`\`, `\\`)
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Tivicast pour PC
Name[en]=Tivicast for PC
Comment=Regarde sur la télé les films de cet ordinateur
Comment[en]=Watch this computer's movies on your TV
Exec="%s"
TryExec=%s
Icon=%s
Terminal=false
Categories=AudioVideo;Video;
StartupWMClass=%s
%s
`, quote(exe), esc.Replace(exe), esc.Replace(picture), AppID, ownEntry)
	if _, err := os.Stat(picture); err == nil && entry == string(old) {
		return nil
	}
	if err := os.WriteFile(picture, icon, 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(entry), 0o644)
}

// Autostart dit si le programme se lance avec la session.
func Autostart() bool {
	file, err := autostartFile()
	if err != nil {
		return false
	}
	b, err := os.ReadFile(file)
	return err == nil && !strings.Contains(string(b), "X-GNOME-Autostart-enabled=false") && !strings.Contains(string(b), "Hidden=true")
}

// Awake empêche la mise en veille automatique ; l'écran, lui, peut s'éteindre.
type Awake struct {
	mu   sync.Mutex
	conn *dbus.Conn
	file *os.File
}

// Hold empêche la veille, avec une raison que le système peut montrer.
func (a *Awake) Hold(reason string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.conn != nil || a.file != nil {
		return nil
	}
	// La demande vaut tant que la connexion (ou le fichier) reste ouverte : si le programme s'arrête, la veille revient.
	conn, err := dbus.ConnectSessionBus()
	if err == nil {
		var cookie uint32
		// GNOME : 4 = « ne pas mettre en veille ».
		err = conn.Object("org.gnome.SessionManager", "/org/gnome/SessionManager").Call(
			"org.gnome.SessionManager.Inhibit", dbus.FlagNoAutoStart, AppID, uint32(0), reason, uint32(4)).Store(&cookie)
		if err != nil {
			// KDE, Xfce, Cinnamon…
			err = conn.Object("org.freedesktop.PowerManagement", "/org/freedesktop/PowerManagement/Inhibit").Call(
				"org.freedesktop.PowerManagement.Inhibit.Inhibit", dbus.FlagNoAutoStart, "Tivicast", reason).Store(&cookie)
		}
		if err == nil {
			a.conn = conn
			return nil
		}
		conn.Close()
	}
	// Autre bureau, ou pas de bureau : directement auprès de systemd.
	sys, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer sys.Close()
	var fd dbus.UnixFD
	if err := sys.Object("org.freedesktop.login1", "/org/freedesktop/login1").Call(
		"org.freedesktop.login1.Manager.Inhibit", 0, "sleep:idle", "Tivicast", reason, "block").Store(&fd); err != nil {
		return err
	}
	a.file = os.NewFile(uintptr(fd), "inhibit")
	return nil
}

// Release rend la veille au système.
func (a *Awake) Release() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.conn != nil {
		a.conn.Close()
		a.conn = nil
	}
	if a.file != nil {
		a.file.Close()
		a.file = nil
	}
}

// OnSleep appelle fn(true) juste avant la mise en veille et fn(false) au réveil.
func OnSleep(fn func(sleeping bool)) (stop func()) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return func() {}
	}
	if err := conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.login1.Manager"), dbus.WithMatchMember("PrepareForSleep")); err != nil {
		conn.Close()
		return func() {}
	}
	ch := make(chan *dbus.Signal, 4)
	conn.Signal(ch)
	go func() {
		for s := range ch {
			if len(s.Body) == 1 {
				if b, ok := s.Body[0].(bool); ok {
					fn(b)
				}
			}
		}
	}()
	return func() { conn.Close() }
}

// CheckFirewall : sous Linux, on peut voir si ufw ou firewalld est actif, pas ce qu'ils bloquent (il faudrait les droits
// administrateur).
func CheckFirewall() Firewall {
	if f, err := os.Open("/etc/ufw/ufw.conf"); err == nil {
		defer f.Close()
		for s := bufio.NewScanner(f); s.Scan(); {
			if strings.EqualFold(strings.TrimSpace(s.Text()), "ENABLED=yes") {
				return FirewallMaybe
			}
		}
	}
	if _, err := os.Stat("/run/firewalld"); err == nil {
		return FirewallMaybe
	}
	return FirewallOK
}

// OpenURL ouvre un lien avec le programme habituel.
func OpenURL(u string) error {
	c := exec.Command("xdg-open", u)
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }()
	return nil
}

// TrayAvailable dit si le bureau montre les icônes près de l'horloge (GNOME sans extension ne le fait pas).
func TrayAvailable() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	var ok bool
	err = conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&ok)
	return err == nil && ok
}

// Reveal montre un fichier, ou ouvre un dossier, dans le gestionnaire de fichiers. On s'adresse à lui directement : le
// programme par défaut des dossiers est parfois un éditeur de code ou un lecteur de musique.
func Reveal(path string, dir bool) error {
	method := "org.freedesktop.FileManager1.ShowItems"
	if dir {
		method = "org.freedesktop.FileManager1.ShowFolders"
	}
	if conn, err := dbus.SessionBus(); err == nil {
		u := (&url.URL{Scheme: "file", Path: path}).String()
		if conn.Object("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1").Call(method, 0, []string{u}, "").Err == nil {
			return nil
		}
	}
	if !dir {
		path = filepath.Dir(path)
	}
	return OpenURL(path)
}
