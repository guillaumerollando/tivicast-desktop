package system

import (
	"errors"
	"strings"
)

// Player est un lecteur vidéo installé sur ce PC.
type Player struct {
	ID   string `json:"id"`
	Name string `json:"name"` // vide pour SystemPlayer : la fenêtre le nomme
}

// SystemPlayer : toujours le programme par défaut du système, quel qu'il soit. Seulement si l'utilisateur l'a choisi.
const SystemPlayer = "system"

var (
	// ErrNoPlayer : aucun lecteur vidéo n'est installé.
	ErrNoPlayer = errors.New("aucun lecteur vidéo")
	// ErrChoose : le programme par défaut n'est pas un lecteur reconnu. C'est peut-être un logiciel de montage, qui
	// s'est attribué les vidéos en s'installant : on demande au lieu de le lancer.
	ErrChoose = errors.New("lecteur vidéo à choisir")
)

// Lecteurs reconnus, par leur nom ou celui de leur programme (Windows et macOS ne disent pas à quoi sert un programme).
var players = []string{"vlc", "mpv", "mpc-hc", "mpc-be", "mpc-qt", "media player", "lecteur multimédia", "lecteur windows media", "wmplayer",
	"zunevideo", "zunemusic", "films et tv", "movies & tv", "potplayer", "kmplayer", "gom player", "gom.exe", "smplayer", "bsplayer", "powerdvd",
	"5kplayer", "kodi", "screenbox", "quicktime player", "iina", "infuse", "elmedia", "movist", "nplayer", "optimusplayer", "plex", "jellyfin"}

// isPlayer dit si l'un de ces noms est celui d'un lecteur reconnu.
func isPlayer(names ...string) bool {
	for _, n := range names {
		n = strings.ToLower(n)
		for _, p := range players {
			if strings.Contains(n, p) {
				return true
			}
		}
	}
	return false
}

// find rend le lecteur choisi, s'il est toujours installé.
func find(list []Player, id string) (Player, bool) {
	for _, p := range list {
		if id != "" && p.ID == id {
			return p, true
		}
	}
	return Player{}, false
}
