package system

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	mpris     = "org.mpris.MediaPlayer2."
	mprisPath = dbus.ObjectPath("/org/mpris/MediaPlayer2")
)

// follow suit un lecteur par la norme des bureaux Linux (MPRIS), celle des touches « lecture » du clavier : où en est la
// vidéo (mpv, Celluloid, Totem… ; VLC l'est par sa page de commande, voir followVLC). S'arrête avec le lecteur. Une vidéo
// dont la durée reste inconnue (HLS) est notée quand même : « Reprendre » n'a besoin que de la position.
func follow(pid int, uri string, p Play, placed bool, ended <-chan struct{}) {
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer c.Close()
	name, pos, dur, gone, fails, first := "", 0.0, 0.0, 0, 0, ""
	defer func() {
		if pos > 0 {
			p.Progress(pos, dur)
		}
	}()
	saved := time.Now()
	for {
		wait := 3 * time.Second
		if name == "" {
			wait = 1500 * time.Millisecond
		}
		select {
		case <-time.After(wait):
		case <-ended:
			// Certains lecteurs passent la vidéo à une fenêtre déjà ouverte, puis s'arrêtent.
			if ended = nil; name != "" {
				return
			}
		}
		if name == "" {
			if name = findPlayer(c, pid, uri); name == "" {
				if gone++; gone > 20 {
					return
				}
				continue
			}
			gone = 0
		}
		o := c.Object(name, mprisPath)
		get := func(prop string) (dbus.Variant, error) { return o.GetProperty("org.mpris.MediaPlayer2.Player." + prop) }
		state, err := get("PlaybackStatus")
		if err != nil {
			if fails++; fails > 3 { // fermé, ou il ne répond pas à ce programme
				return
			}
			continue
		}
		fails = 0
		meta, _ := get("Metadata")
		m, _ := meta.Value().(map[string]dbus.Variant)
		// L'adresse qu'il montre n'est pas toujours celle donnée (liste HLS suivie jusqu'à sa qualité, lien redirigé) :
		// une autre vidéo, c'est une adresse qui change ensuite.
		if u, ok := m["xesam:url"].Value().(string); ok && u != "" {
			if first == "" {
				first = u
			} else if u != first && !same(u, uri) {
				return // une autre vidéo a été ouverte dans ce lecteur
			}
		}
		if s, _ := state.Value().(string); s == "Stopped" {
			continue
		}
		if n := number(m["mpris:length"]); n > 0 {
			dur = n
		}
		v, err := get("Position")
		if err != nil {
			continue
		}
		if at := number(v); at > 0 {
			if !placed {
				placed = true
				if p.Start > 1 && at < p.Start {
					o.Call("org.mpris.MediaPlayer2.Player.Seek", 0, int64((p.Start-at)*1e6))
					continue
				}
			}
			pos = at
		}
		if pos > 0 && time.Since(saved) > 15*time.Second {
			saved = time.Now()
			p.Progress(pos, dur)
		}
	}
}

func number(v dbus.Variant) float64 {
	switch n := v.Value().(type) {
	case int64:
		return float64(n) / 1e6
	case uint64:
		return float64(n) / 1e6
	case float64:
		return n / 1e6
	}
	return 0
}

func same(a, b string) bool {
	return a == b || strings.TrimPrefix(a, "file://") == strings.TrimPrefix(b, "file://")
}

func findPlayer(c *dbus.Conn, pid int, uri string) string {
	var names []string
	if c.BusObject().Call("org.freedesktop.DBus.ListNames", 0).Store(&names) != nil {
		return ""
	}
	for _, n := range names {
		if !strings.HasPrefix(n, mpris) {
			continue
		}
		var owner uint32
		if c.BusObject().Call("org.freedesktop.DBus.GetConnectionUnixProcessID", 0, n).Store(&owner) == nil && child(int(owner), pid) {
			return n
		}
		if v, err := c.Object(n, mprisPath).GetProperty("org.mpris.MediaPlayer2.Player.Metadata"); err == nil {
			if m, ok := v.Value().(map[string]dbus.Variant); ok {
				if u, _ := m["xesam:url"].Value().(string); u != "" && same(u, uri) {
					return n
				}
			}
		}
	}
	return ""
}

// child : pid est ce programme, ou lancé par lui.
func child(pid, of int) bool {
	for range 6 {
		if pid == of {
			return true
		}
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return false
		}
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
		if len(f) < 2 {
			return false
		}
		if pid, _ = strconv.Atoi(f[1]); pid <= 1 {
			return false
		}
	}
	return false
}
