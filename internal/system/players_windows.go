package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var assocQuery = windows.NewLazySystemDLL("shlwapi.dll").NewProc("AssocQueryStringW")

// usual rend ce que Windows sait du programme par défaut pour ce type de fichier (programme, identifiant, nom montré).
// Rien si aucun n'est choisi.
func usual(ext string) []string {
	p, err := windows.UTF16PtrFromString(ext)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, what := range []uintptr{2, 21, 4} { // ASSOCSTR_EXECUTABLE, ASSOCSTR_APPID, ASSOCSTR_FRIENDLYAPPNAME
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if r, _, _ := assocQuery.Call(0, what, uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
			continue
		}
		s := windows.UTF16ToString(buf)
		if strings.EqualFold(filepath.Base(s), "OpenWith.exe") { // la question de Windows « Avec quoi ouvrir ? »
			return nil
		}
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Players : les lecteurs connus trouvés à leur place habituelle, puis le programme par défaut de Windows.
func Players() []Player {
	out := []Player{}
	for _, p := range [][2]string{
		{"VLC", `VideoLAN\VLC\vlc.exe`}, {"MPC-HC", `MPC-HC\mpc-hc64.exe`}, {"MPC-BE", `MPC-BE x64\mpc-be64.exe`},
		{"MPC-HC (K-Lite)", `K-Lite Codec Pack\MPC-HC64\mpc-hc64.exe`}, {"PotPlayer", `DAUM\PotPlayer\PotPlayerMini64.exe`},
		{"SMPlayer", `SMPlayer\smplayer.exe`}, {"Windows Media Player", `Windows Media Player\wmplayer.exe`},
	} {
		for _, env := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
			file := filepath.Join(os.Getenv(env), p[1])
			if i, err := os.Stat(file); os.Getenv(env) != "" && err == nil && i.Mode().IsRegular() {
				out = append(out, Player{ID: file, Name: p[0]})
				break
			}
		}
	}
	return append(out, Player{ID: SystemPlayer})
}

// PlayVideo ouvre une vidéo dans le lecteur choisi, sinon avec le programme par défaut si c'est un lecteur reconnu. Rend son
// nom s'il est connu.
func PlayVideo(id, file, _ string, play Play) (string, error) {
	list := Players()
	p, ok := find(list, id)
	if !ok {
		switch def := usual(filepath.Ext(file)); {
		case isPlayer(def...):
			p.ID = SystemPlayer
		case len(def) > 0:
			return "", ErrChoose
		case len(list) > 1:
			p = list[0]
		default:
			return "", ErrNoPlayer
		}
	}
	if p.ID == SystemPlayer {
		return "", OpenURL(file)
	}
	args := []string{file}
	if p.Name == "VLC" {
		args = append(args, ownWindow...)
	}
	args = append(args, startArgs(p.ID, play.Start)...)
	return p.Name, run(p, args, play)
}

// PlayStream ouvre une chaîne dans un lecteur vidéo et rend son nom.
func PlayStream(id, address string, headers map[string]string, relay Relay, play Play) (string, error) {
	p, err := streamPlayer(Players(), id)
	if err != nil {
		return "", err
	}
	if needsRelay(p.Name, address, headers) {
		if address, err = relay(address, headers, false); err != nil {
			return "", err
		}
		headers = nil
	}
	return p.Name, run(p, append(streamArgs(p.Name, address, headers), startArgs(p.ID, play.Start)...), play)
}

// run lance le lecteur. VLC dit où il en est (followVLC) ; les autres lecteurs de Windows n'ont pas de moyen commun.
func run(p Player, args []string, play Play) error {
	ended := make(chan struct{})
	if p.Name == "VLC" {
		args = append(args, followVLC(play, ended)...)
	}
	c := exec.Command(p.ID, args...)
	if err := c.Start(); err != nil {
		close(ended)
		return err
	}
	go func() { _ = c.Wait(); close(ended) }()
	return nil
}
