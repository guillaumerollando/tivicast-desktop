package system

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLancementAvecLaSession(t *testing.T) {
	switch runtime.GOOS {
	case "linux":
		d := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", d)
		t.Setenv("APPIMAGE", `/home/moi/Mes $trucs/Tivi"cast.AppImage`)
		if err := SetAutostart(true); err != nil || !Autostart() {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(d, "autostart", AppID+".desktop"))
		if !strings.Contains(string(b), `Exec="/home/moi/Mes \\$trucs/Tivi\\"cast.AppImage" --background`) {
			t.Error(string(b))
		}
	case "darwin":
		t.Setenv("HOME", t.TempDir())
		fallthrough
	default: // Windows : le vrai registre, donc seulement sur les machines de GitHub.
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skip("ne touche pas au réglage de ce PC")
		}
		if err := SetAutostart(true); err != nil || !Autostart() {
			t.Fatal(err)
		}
	}
	if err := SetAutostart(false); err != nil || Autostart() {
		t.Fatal("pas retiré", err)
	}
	if err := SetAutostart(false); err != nil {
		t.Fatal("retirer deux fois :", err)
	}
}

func TestVeille(t *testing.T) {
	var a Awake
	if err := a.Hold("test"); err != nil {
		if runtime.GOOS == "linux" {
			t.Skip("pas de bureau ni de systemd ici :", err)
		}
		t.Fatal(err)
	}
	if err := a.Hold("test"); err != nil {
		t.Fatal(err)
	}
	a.Release()
	a.Release()
}

func TestPareFeuEtReveil(t *testing.T) {
	if f := CheckFirewall(); f != FirewallOK && f != FirewallMaybe && f != FirewallBlocked {
		t.Error(f)
	}
	stop := OnSleep(func(bool) {})
	stop()
}
