package system

import (
	"strconv"
	"strings"
)

// streamArgs : comment donner à ce lecteur l'adresse d'une chaîne, et ce que son serveur attend (certaines chaînes refusent un
// lecteur inconnu). L'adresse a déjà été vérifiée : elle commence par http, rtsp, udp…
func streamArgs(player, address string, headers map[string]string) []string {
	args := []string{address}
	agent, referer := headers["User-Agent"], headers["Referer"]
	add := func(a, r string) {
		if agent != "" {
			args = append(args, a+agent)
		}
		if referer != "" {
			args = append(args, r+referer)
		}
	}
	switch p := strings.ToLower(player); {
	case strings.Contains(p, "vlc"):
		add(":http-user-agent=", ":http-referrer=")
	case strings.Contains(p, "mpv"):
		add("--user-agent=", "--referrer=")
	}
	return args
}

// Relay rend une adresse locale qui sert la même chaîne (voir le paquet relay).
// best : seulement la meilleure qualité.
type Relay func(address string, headers map[string]string, best bool) (string, error)

// snapVLC : VLC installé par « snap ». Ses propres connexions sont refusées par le système ; celles du lecteur FFmpeg qu'il
// contient passent. Il faut une fenêtre à lui : un VLC déjà ouvert ignorerait ce réglage.
func snapVLC(player string) bool { return strings.Contains(strings.ToLower(player), "/snap/bin/vlc") }

var snapArgs = append([]string{":demux=avformat"}, ownWindow...)

// ownWindow : un VLC rien que pour cette vidéo. Sinon elle part vers n'importe quel VLC déjà lancé, même caché ou bloqué, et
// rien ne s'ouvre à l'écran.
var ownWindow = []string{"--no-one-instance", "--no-one-instance-when-started-from-file"}

// needsRelay : ce lecteur ne peut pas ouvrir lui-même cette chaîne.
func needsRelay(player, address string, headers map[string]string) bool {
	if !strings.HasPrefix(address, "http") {
		return false
	}
	p := strings.ToLower(player)
	return strings.Contains(p, "/snap/bin/") || len(headers) > 0 && !strings.Contains(p, "vlc") && !strings.Contains(p, "mpv")
}

// streamPlayer choisit parmi les lecteurs installés : celui demandé, sinon le premier. Le programme par défaut du système
// n'est jamais utilisé : pour une adresse, ce serait le navigateur.
func streamPlayer(list []Player, id string) (Player, error) {
	if p, ok := find(list, id); ok && p.ID != SystemPlayer {
		return p, nil
	}
	for _, p := range list {
		// L'ancien lecteur de Windows ne lit pas la plupart des chaînes.
		if p.ID != SystemPlayer && p.Name != "Windows Media Player" {
			return p, nil
		}
	}
	return Player{}, ErrNoPlayer
}

// Play : où commencer (en secondes), et qui prévenir de l'endroit où l'on en est, si le lecteur sait le dire.
type Play struct {
	Start    float64
	Progress func(pos, dur float64)
}

// startArgs : comment demander à ce lecteur de commencer plus loin. Rien si on ne sait pas.
func startArgs(player string, sec float64) []string {
	if sec < 1 {
		return nil
	}
	n := strconv.Itoa(int(sec))
	switch p := strings.ToLower(player); {
	case strings.Contains(p, "vlc"):
		return []string{"--start-time=" + n}
	case strings.Contains(p, "celluloid"):
		return []string{"--mpv-start=" + n}
	case strings.Contains(p, "mpv"):
		return []string{"--start=" + n}
	case strings.Contains(p, "mpc-hc"), strings.Contains(p, "mpc-be"):
		return []string{"/start", n + "000"}
	case strings.Contains(p, "potplayer"):
		return []string{"/seek=" + n}
	}
	return nil
}
