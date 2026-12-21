// Package system : ce qui change d'un système à l'autre (démarrage avec la session, veille, pare-feu, ouverture d'un lien).
package system

import (
	"os"
	"path/filepath"
)

// AppID nomme les fichiers et réglages du programme chez le système.
const AppID = "com.rollandostudio.tivicast-desktop"

// Firewall est l'avis du programme sur le pare-feu.
type Firewall string

const (
	FirewallOK      Firewall = "ok"      // rien ne bloque, d'après ce qu'on peut lire
	FirewallBlocked Firewall = "blocked" // une règle bloque Tivicast
	FirewallMaybe   Firewall = "maybe"   // un pare-feu est actif, sans qu'on puisse savoir s'il bloque
)

// executable est le programme à relancer au démarrage : l'AppImage elle-même, et non son contenu monté pour un temps.
func executable() (string, error) {
	if a := os.Getenv("APPIMAGE"); a != "" {
		return a, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe, nil
}
