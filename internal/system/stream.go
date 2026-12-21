package system

import "strings"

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
