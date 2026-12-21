package system

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"
)

// followVLC demande à VLC où il en est, par sa page de commande, ouverte seulement à ce PC et avec un mot de passe tiré au
// hasard. Rend les options à lui donner.
func followVLC(name string, p Play) []string {
	if name != "VLC" || p.Progress == nil {
		return nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	word := rand.Text()
	go func() {
		c := &http.Client{Timeout: 3 * time.Second}
		pos, dur, lost, saved := 0.0, 0.0, 0, time.Now()
		for lost < 5 {
			time.Sleep(3 * time.Second)
			r, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/requests/status.json", port), nil)
			r.SetBasicAuth("", word)
			res, err := c.Do(r)
			if err != nil {
				lost++
				continue
			}
			var s struct {
				Time, Length float64
				State        string
			}
			_ = json.NewDecoder(res.Body).Decode(&s)
			res.Body.Close()
			lost = 0
			if s.Length > 0 && s.Time > 0 && s.State != "stopped" {
				pos, dur = s.Time, s.Length
			}
			if dur > 0 && time.Since(saved) > 15*time.Second {
				saved = time.Now()
				p.Progress(pos, dur)
			}
		}
		if dur > 0 {
			p.Progress(pos, dur)
		}
	}()
	return []string{"--extraintf=http", "--http-host=127.0.0.1", fmt.Sprint("--http-port=", port), "--http-password=" + word}
}
