package system

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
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

// snapVLC : VLC installé par « snap ». Ses nouvelles connexions HTTP sont refusées par le système, même vers ce PC (le relais) ;
// celles du lecteur FFmpeg qu'il contient passent, et aussi celles de ses anciens modules HTTP et FTP. Il faut une fenêtre
// à lui : un VLC déjà ouvert ignorerait ces réglages.
func snapVLC(player string) bool { return strings.Contains(strings.ToLower(player), "/snap/bin/vlc") }

// snapArgs : comment ce VLC lit la chaîne.
//   - Vidéo à la demande (Arte…) : son propre lecteur HLS, qui passe alors par l'ancien module HTTP. Avec le lecteur FFmpeg,
//     un saut dans la vidéo repartait au mauvais endroit des morceaux (image brouillée, lecture figée, puis VLC bloqué).
//   - Direct : le lecteur FFmpeg, comme avant ; une chaîne en direct ne se parcourt pas.
func snapArgs(onDemand bool) []string {
	demux := ":demux=avformat"
	if onDemand {
		demux = ":adaptive-use-access"
	}
	return append([]string{demux}, ownWindow...)
}

// snapAddress : ce que ce VLC ouvre. Un fichier vidéo (MP4 d'un film libre, film d'un abonnement) lui arrive du relais en
// FTP (voir internal/relay/ftp.go) : son module FTP sait sauter dans le fichier et se mettre en pause. L'ancien module HTTP
// de VLC, le seul autre qui passe avec celui de FFmpeg, ne sait pas sauter (un saut lisait tout le film jusqu'au point
// voulu : environ 50 s pour 30 minutes plus loin) ; celui de FFmpeg (avio) saute, mais VLC n'y permet pas la pause (retour
// du 22/12). Il ne sert plus qu'en repli, si le relais n'a pas pu ouvrir son serveur FTP. Une liste HLS reste à VLC (voir
// snapArgs). Le lecteur FFmpeg (:demux=avformat) lit le fichier dans les deux cas : avec le lecteur MP4 de VLC, chaque saut
// décode d'abord 4 secondes de film.
func snapAddress(local string) string {
	if strings.HasSuffix(local, ".m3u8") || strings.HasPrefix(local, "ftp://") {
		return local
	}
	return "avio://" + local
}

// onDemand : la liste HLS servie à cette adresse est une vidéo à la demande, qui a une fin (#EXT-X-ENDLIST). Pour une liste
// de qualités, c'est la première qualité qui le dit. Dans le doute (pas de réponse, pas une liste), non : on lit comme une
// chaîne en direct.
func onDemand(address string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for range 2 {
		b, at, err := fetchList(ctx, address)
		if err != nil || !bytes.HasPrefix(bytes.TrimPrefix(b, []byte("\ufeff")), []byte("#EXTM3U")) {
			return false
		}
		next := ""
		for l := range strings.Lines(string(b)) {
			l = strings.TrimSpace(l)
			switch {
			case l == "#EXT-X-ENDLIST", l == "#EXT-X-PLAYLIST-TYPE:VOD":
				return true
			case strings.HasPrefix(l, "#EXT-X-STREAM-INF"):
				next = "?"
			case next == "?" && l != "" && !strings.HasPrefix(l, "#"):
				next = l
			}
		}
		if next == "" || next == "?" {
			return false
		}
		u, err := at.Parse(next)
		if err != nil {
			return false
		}
		address = u.String()
	}
	return false
}

func fetchList(ctx context.Context, address string) ([]byte, *url.URL, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("liste : %s", res.Status)
	}
	// Pas une liste (un fichier vidéo) : rien de plus n'est lu, au lieu de télécharger 8 Mo de film pour rien.
	body := bufio.NewReader(res.Body)
	if head, _ := body.Peek(10); !bytes.HasPrefix(bytes.TrimPrefix(head, []byte("\ufeff")), []byte("#EXTM3U")) {
		return head, res.Request.URL, nil
	}
	b, err := io.ReadAll(io.LimitReader(body, 8<<20))
	return b, res.Request.URL, err
}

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
