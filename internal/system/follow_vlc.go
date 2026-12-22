package system

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// isVLC : ce programme (nom montré, ligne de commande ou chemin) est VLC.
func isVLC(player string) bool { return strings.Contains(strings.ToLower(player), "vlc") }

// followVLC demande à VLC où il en est, par sa page de commande, ouverte seulement à ce PC et avec un mot de passe tiré au
// hasard. Rend les options à lui donner ; rien si personne n'attend la position. Commun à Linux, Windows et macOS.
//
// Sous Linux, c'est par là plutôt que par MPRIS (la norme des bureaux) : le VLC de « snap » ne répond sur DBus qu'aux
// programmes sans profil AppArmor, et Tivicast lancé depuis un autre programme confiné n'en obtient rien (relevé du
// 22/12 : « Flow » lu jusqu'à la 35e minute, rien de noté, refus « apparmor DENIED … Properties.Get » dans le journal).
// ended : fermé quand VLC s'arrête (nil si on ne le sait pas : la page qui ne répond plus le dit).
func followVLC(p Play, ended <-chan struct{}) []string {
	if p.Progress == nil {
		return nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	word := rand.Text()
	go askVLC(fmt.Sprintf("http://127.0.0.1:%d/requests/status.json", port), word, p, ended, 3*time.Second)
	return []string{"--extraintf=http", "--http-host=127.0.0.1", fmt.Sprint("--http-port=", port), "--http-password=" + word}
}

// vlcStatus : ce que dit la page de commande de VLC (secondes ; length vaut 0 ou -1 tant qu'elle est inconnue, et pour
// une vidéo HLS dont VLC ne connaît pas la fin).
type vlcStatus struct {
	Time, Length float64
	State        string
}

// askVLC relève la position toutes les « every », la note toutes les 15 secondes et une dernière fois à la fin. Une vidéo
// dont la durée reste inconnue est notée quand même : « Reprendre » n'a besoin que de la position. Si VLC n'a pas commencé
// à l'endroit demandé (option --start-time ignorée par certaines vidéos), il y est envoyé.
func askVLC(address, word string, p Play, ended <-chan struct{}, every time.Duration) {
	c := &http.Client{Timeout: 3 * time.Second}
	ask := func(cmd string) (vlcStatus, bool) {
		var s vlcStatus
		r, _ := http.NewRequest(http.MethodGet, address+cmd, nil)
		r.SetBasicAuth("", word)
		res, err := c.Do(r)
		if err != nil {
			return s, false
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&s) != nil {
			return s, false
		}
		return s, true
	}
	// VLC met du temps à s'ouvrir (celui de « snap » surtout) : une minute pour répondre la première fois, puis il est
	// fermé après quelques silences.
	pos, dur, lost, seen, placed, saved := 0.0, 0.0, 0, false, p.Start < 1, time.Now()
	defer func() {
		if pos > 0 {
			p.Progress(pos, dur)
		}
	}()
	for {
		select {
		case <-time.After(every):
		case <-ended:
			return
		}
		s, ok := ask("")
		if !ok {
			if lost++; seen && lost >= 3 || lost >= 20 {
				return
			}
			continue
		}
		seen, lost = true, 0
		if s.State == "stopped" || s.Time <= 0 {
			continue
		}
		if !placed {
			placed = true
			if s.Time < p.Start-10 {
				ask(fmt.Sprintf("?command=seek&val=%d", int(p.Start)))
				continue
			}
		}
		pos = s.Time
		if s.Length > 0 {
			dur = s.Length
		}
		if time.Since(saved) > 15*time.Second {
			saved = time.Now()
			p.Progress(pos, dur)
		}
	}
}
