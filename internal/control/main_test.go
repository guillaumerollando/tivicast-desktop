package control

import (
	"os"
	"testing"
)

// TestMain : les essais ne touchent jamais aux réglages de la vraie session. Le premier démarrage du serveur active le
// lancement automatique (firstAutostart), qui s'écrivait dans le vrai ~/.config/autostart avec le chemin du binaire
// d'essai.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "tivicast-control-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("XDG_CONFIG_HOME", home+"/.config")
	os.Setenv("XDG_DATA_HOME", home+"/.local/share")
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
