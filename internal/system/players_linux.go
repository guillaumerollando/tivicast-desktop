package system

import (
	"bufio"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

type launcher struct {
	Player
	exec  string
	mimes map[string]bool
}

// launchers cherche les vrais lecteurs vidéo parmi les applications installées. Un logiciel de montage déclare aussi
// ouvrir les vidéos, et le bureau le choisit parfois à la place du lecteur : seule la catégorie « Player » compte.
func launchers() []launcher {
	home, _ := os.UserHomeDir()
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	all := append([]string{data}, filepath.SplitList(dirs)...)
	all = append(all, filepath.Join(data, "flatpak", "exports", "share"), "/var/lib/flatpak/exports/share", "/var/lib/snapd/desktop")
	seen := map[string]bool{}
	out := []launcher{}
	for _, d := range all {
		files, _ := filepath.Glob(filepath.Join(d, "applications", "*.desktop"))
		for _, f := range files {
			id := filepath.Base(f)
			if seen[id] {
				continue
			}
			seen[id] = true // le premier dossier l'emporte, comme pour le bureau
			if l, ok := readLauncher(f); ok {
				l.ID = id
				out = append(out, l)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func readLauncher(file string) (launcher, bool) {
	f, err := os.Open(file)
	if err != nil {
		return launcher{}, false
	}
	defer f.Close()
	v, in := map[string]string{}, false
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "[Desktop Entry]"
		} else if key, val, ok := strings.Cut(line, "="); in && ok {
			v[strings.TrimSpace(key)] = strings.TrimSpace(val)
		}
	}
	l := launcher{Player: Player{Name: v["Name"]}, exec: v["Exec"], mimes: map[string]bool{}}
	video := false
	for _, m := range strings.Split(v["MimeType"], ";") {
		l.mimes[m] = true
		video = video || strings.HasPrefix(m, "video/")
	}
	cat := ";" + v["Categories"] + ";"
	ok := video && l.exec != "" && l.Name != "" && strings.Contains(cat, ";Player;") && !strings.Contains(cat, ";AudioVideoEditing;") &&
		v["Terminal"] != "true" && v["NoDisplay"] != "true" && v["Hidden"] != "true"
	return l, ok
}

// Players rend les lecteurs vidéo installés, puis le programme par défaut du bureau.
func Players() []Player {
	out := []Player{}
	for _, l := range launchers() {
		out = append(out, l.Player)
	}
	return append(out, Player{ID: SystemPlayer})
}

// choose : le lecteur demandé ; sinon celui du bureau pour ce type de vidéo, si c'en est un ; sinon celui des MP4, que
// l'utilisateur a pu choisir sans penser aux autres types ; sinon le premier qui connaît ce type.
func choose(list []launcher, id, mime string, usual func(string) string) (launcher, bool) {
	for _, want := range []func() string{func() string { return id }, func() string { return usual(mime) }, func() string { return usual("video/mp4") }} {
		if w := want(); w != "" {
			for _, l := range list {
				if l.ID == w {
					return l, true
				}
			}
		}
	}
	for _, l := range list {
		if l.mimes[mime] {
			return l, true
		}
	}
	if len(list) > 0 {
		return list[0], true
	}
	return launcher{}, false
}

func usual(mime string) string {
	b, _ := exec.Command("xdg-mime", "query", "default", mime).Output()
	return strings.TrimSpace(string(b))
}

// PlayVideo ouvre une vidéo dans le lecteur choisi, ou à défaut dans un vrai lecteur vidéo. Rend son nom.
func PlayVideo(id, file, mime string, p Play) (string, error) {
	if id == SystemPlayer {
		return "", OpenURL(file)
	}
	l, ok := choose(launchers(), id, mime, usual)
	if !ok {
		if usual(mime) != "" { // peut-être un lecteur qui se décrit mal : à l'utilisateur de le dire
			return "", ErrChoose
		}
		return "", ErrNoPlayer
	}
	args := command(l.exec, file)
	if len(args) == 0 {
		return "", ErrNoPlayer
	}
	if isVLC(l.exec) {
		args = append(args, ownWindow...)
	}
	at := startArgs(l.exec, p.Start)
	return l.Name, start(append(args, at...), filepath.Dir(file), (&url.URL{Scheme: "file", Path: file}).String(), p, at != nil, isVLC(l.exec))
}

// command découpe la ligne « Exec » d'une application (norme XDG) et y met le fichier. Aucun shell n'est utilisé.
func command(line, file string) []string {
	return fill(line, file, (&url.URL{Scheme: "file", Path: file}).String())
}

func fill(line, file, uri string) []string {
	var args []string
	var b strings.Builder
	quoted, started := false, false
	flush := func() {
		if started {
			args = append(args, b.String())
		}
		b.Reset()
		started = false
	}
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && quoted && i+1 < len(line):
			i++
			b.WriteByte(line[i])
		case c == '"':
			quoted, started = !quoted, true
		case c == ' ' && !quoted:
			flush()
		default:
			b.WriteByte(c)
			started = true
		}
	}
	flush()
	out, placed := []string{}, false
	for _, a := range args {
		switch a {
		case "%f", "%F":
			out, placed = append(out, file), true
		case "%u", "%U":
			out, placed = append(out, uri), true
		case "%i", "%c", "%k", "%d", "%D", "%n", "%N", "%v", "%m":
		default:
			out = append(out, strings.ReplaceAll(a, "%%", "%"))
		}
	}
	if !placed && len(out) > 0 {
		out = append(out, file)
	}
	return out
}

// PlayStream ouvre une chaîne dans un lecteur vidéo et rend son nom.
func PlayStream(id, address string, headers map[string]string, relay Relay, p Play) (string, error) {
	l, ok := choose(launchers(), id, "video/mp4", usual)
	if !ok {
		return "", ErrNoPlayer
	}
	extra := []string{}
	if needsRelay(l.exec, address, headers) {
		local, err := relay(address, headers, snapVLC(l.exec))
		if err != nil {
			return "", err
		}
		address = local
		if snapVLC(l.exec) {
			address = snapAddress(local)
			extra = snapArgs(strings.HasSuffix(local, ".m3u8") && onDemand(local)) // un fichier vidéo n'est pas une liste
		}
	} else {
		extra = streamArgs(l.Name+" "+l.exec, address, headers)[1:]
	}
	args := fill(l.exec, address, address)
	if len(args) == 0 {
		return "", ErrNoPlayer
	}
	at := startArgs(l.exec, p.Start)
	return l.Name, start(append(append(args, extra...), at...), "", address, p, at != nil, isVLC(l.exec))
}

// start lance un lecteur. Il remplace celui que Tivicast avait ouvert avant : pas deux sons à la fois.
// uri : ce qu'il lit, pour le retrouver ; placed : il commence déjà au bon endroit. vlc : c'est VLC, suivi par sa page de
// commande (followVLC) ; les autres lecteurs le sont par MPRIS (follow).
func start(args []string, dir, uri string, p Play, placed, vlc bool) error {
	playing.Lock()
	defer playing.Unlock()
	if playing.old != nil {
		stop(playing.old)
	}
	ended := make(chan struct{})
	if vlc {
		args = append(args, followVLC(p, ended)...)
	}
	c := exec.Command(args[0], args[1:]...)
	c.Dir = dir
	if err := c.Start(); err != nil {
		close(ended)
		return err
	}
	playing.old = c.Process
	if p.Progress != nil && !vlc {
		go follow(c.Process.Pid, uri, p, placed, ended)
	}
	go func() {
		_ = c.Wait()
		close(ended)
		playing.Lock()
		defer playing.Unlock()
		if playing.old == c.Process {
			playing.old = nil
		}
	}()
	return nil
}

// stop ferme un lecteur. Un programme « snap » peut refuser le signal : son groupe de processus est alors arrêté par systemd.
func stop(p *os.Process) {
	if err := p.Signal(syscall.SIGTERM); !errors.Is(err, os.ErrPermission) {
		return
	}
	b, _ := os.ReadFile("/proc/" + strconv.Itoa(p.Pid) + "/cgroup")
	if unit := filepath.Base(strings.TrimSpace(string(b))); strings.HasPrefix(unit, "snap.") && strings.HasSuffix(unit, ".scope") {
		_ = exec.Command("systemctl", "--user", "stop", unit).Run()
	}
}

// playing : le dernier lecteur ouvert par Tivicast, tant qu'il tourne.
var playing struct {
	sync.Mutex
	old *os.Process
}
