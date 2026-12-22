package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// usual rend l'application par défaut pour ce fichier, ou rien.
func usual(file string) string {
	b, _ := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", `ObjC.import("AppKit");
function run(a) { const u = $.NSWorkspace.sharedWorkspace.URLForApplicationToOpenURL($.NSURL.fileURLWithPath(a[0])); return u.isNil() ? "" : u.path.js }`, file).Output()
	return strings.TrimSpace(string(b))
}

// Players : les lecteurs connus trouvés dans les applications, puis l'application par défaut de macOS.
func Players() []Player {
	home, _ := os.UserHomeDir()
	out := []Player{}
	for _, name := range []string{"IINA", "VLC", "Infuse", "mpv", "Elmedia Video Player", "QuickTime Player"} {
		for _, d := range []string{"/Applications", filepath.Join(home, "Applications"), "/System/Applications"} {
			file := filepath.Join(d, name+".app")
			if _, err := os.Stat(file); err == nil {
				out = append(out, Player{ID: file, Name: name})
				break
			}
		}
	}
	return append(out, Player{ID: SystemPlayer})
}

// PlayVideo ouvre une vidéo dans le lecteur choisi, sinon avec l'application par défaut si c'est un lecteur reconnu. Rend
// son nom s'il est connu.
func PlayVideo(id, file, mime string, play Play) (string, error) {
	list := Players()
	p, ok := find(list, id)
	if !ok {
		switch def := usual(file); {
		case isPlayer(filepath.Base(def)):
			p.ID = SystemPlayer
		case def != "":
			return "", ErrChoose
		case len(list) > 1 && (list[0].Name != "QuickTime Player" || mime == "video/mp4" || mime == "video/quicktime"): // QuickTime ne lit que ceux-là
			p = list[0]
		default:
			return "", ErrNoPlayer
		}
	}
	if p.ID == SystemPlayer {
		return "", OpenURL(file)
	}
	return p.Name, open(p, file, play)
}

// PlayStream ouvre une chaîne dans un lecteur vidéo et rend son nom.
func PlayStream(id, address string, headers map[string]string, relay Relay, play Play) (string, error) {
	p, err := streamPlayer(Players(), id)
	if err != nil {
		return "", err
	}
	if len(headers) > 0 { // « open » ne transmet pas d'options au lecteur
		if address, err = relay(address, headers, false); err != nil {
			return "", err
		}
	}
	return p.Name, open(p, address, play)
}

// open lance le lecteur par « open ». VLC dit où il en est (followVLC) ; les autres lecteurs du Mac n'ont pas de moyen
// commun. « open » rend la main tout de suite : la page de VLC qui ne répond plus dit qu'il est fermé.
func open(p Player, what string, play Play) error {
	args := []string{"-a", p.ID, what}
	opt := startArgs(p.Name, play.Start)
	if p.Name == "VLC" {
		opt = append(opt, followVLC(play, nil)...)
	}
	if opt != nil { // les options ne passent qu'à une fenêtre neuve
		args = append([]string{"-n"}, append(append(args, "--args"), opt...)...)
	}
	return exec.Command("/usr/bin/open", args...).Run()
}
