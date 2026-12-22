package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/lang"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

// Ce que le navigateur dit quand il ne trouve pas la vidéo d'une page, comme le téléphone : « Ne plus afficher pour ce
// site » (gardé par site), et « Signaler ce site », un mail préparé qui joint ce que le navigateur a vu sur la page.

var muteMu sync.Mutex

const mutedFile = "sites-sans-message.json"

// SiteReport : ce que la fenêtre a vu sur la page signalée.
type SiteReport struct {
	URL     string
	Blocked map[string]int // fenêtres de pub bloquées sur la page, par site
	Popups  *bool          // blocage des fenêtres de pub (menu « ⋮ ») ; nil : inconnu
	DRM     bool
	Found   []struct {
		Host string
		HLS  bool
		Dur  float64
	}
}

func (s *Server) webReportRoutes(do func(string, func(*http.Request) error)) {
	do("POST /api/browser/mute", func(r *http.Request) error {
		var q struct{ Site string }
		if json.NewDecoder(r.Body).Decode(&q) != nil || q.Site == "" || len(q.Site) > 255 || strings.ContainsAny(q.Site, "/ \r\n") {
			return apierr.BadRequest
		}
		muteMu.Lock()
		defer muteMu.Unlock()
		list := s.muted()
		for _, h := range list {
			if h == q.Site {
				return nil
			}
		}
		b, _ := json.Marshal(append(list, strings.ToLower(q.Site)))
		return config.WriteFile(filepath.Join(s.Engine.Config.Dir(), mutedFile), b)
	})
	do("POST /api/browser/report", func(r *http.Request) error {
		var q SiteReport
		if json.NewDecoder(r.Body).Decode(&q) != nil || !strings.HasPrefix(q.URL, "http://") && !strings.HasPrefix(q.URL, "https://") {
			return apierr.BadRequest
		}
		return system.OpenURL(s.siteMail(q))
	})
}

// muted : les sites où l'utilisateur ne veut plus voir « Vidéo pas encore repérée ».
func (s *Server) muted() []string {
	list := []string{}
	if b, err := os.ReadFile(filepath.Join(s.Engine.Config.Dir(), mutedFile)); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	return list
}

// siteMail prépare le mail « Signaler ce site ». Sans les lignes jointes, on ne sait pas si une fenêtre de pub a pris
// le clic ou si la vidéo est protégée (retour du 22/12) ; elles restent en français, elles sont pour nous.
func (s *Server) siteMail(q SiteReport) string {
	st := s.state()
	page := q.URL
	if len(page) > 2000 {
		page = page[:2000]
	}
	host := page
	if u, err := url.Parse(page); err == nil {
		host = strings.TrimPrefix(u.Hostname(), "www.")
	}
	var d strings.Builder
	fmt.Fprintf(&d, "Page : %s\r\n", page)
	if q.Popups != nil {
		d.WriteString("Blocage des fenêtres de pub : " + map[bool]string{true: "actif", false: "coupé"}[*q.Popups] + "\r\n")
	}
	type count struct {
		host string
		n    int
	}
	var by []count
	total := 0
	for h, n := range q.Blocked {
		if n > 0 && len(by) < 50 {
			by = append(by, count{clipText(h, 80), n})
			total += n
		}
	}
	sort.Slice(by, func(i, j int) bool { return by[i].n > by[j].n || by[i].n == by[j].n && by[i].host < by[j].host })
	fmt.Fprintf(&d, "Fenêtres de pub bloquées sur la page : %d", total)
	if len(by) > 0 {
		var l []string
		for i, c := range by {
			if i == 10 {
				l = append(l, "…")
				break
			}
			l = append(l, c.host+" ×"+strconv.Itoa(c.n))
		}
		d.WriteString(" (" + strings.Join(l, ", ") + ")")
	}
	d.WriteString("\r\nVidéo protégée (DRM) : " + map[bool]string{true: "oui", false: "non"}[q.DRM] + "\r\n")
	fmt.Fprintf(&d, "Vidéos repérées : %d", len(q.Found))
	var l []string
	for i, f := range q.Found {
		if i == 10 {
			l = append(l, "…")
			break
		}
		x := clipText(f.Host, 80)
		if f.HLS {
			x += " HLS"
		}
		switch {
		case f.Dur < 0:
			x += " direct"
		case f.Dur > 0:
			x += " " + strconv.Itoa(int(f.Dur+.5)) + " s"
		}
		l = append(l, x)
	}
	if len(l) > 0 {
		d.WriteString(" (" + strings.Join(l, ", ") + ")")
	}
	body := lang.Text(st.Lang, "browser.reportIntro") + "\r\n\r\n\r\n\r\n" + strings.Repeat("-", 20) + "\r\n" + d.String() + "\r\n" +
		"Tivicast PC " + st.App + "\r\nOS: " + st.OS + "/" + runtime.GOARCH + "\r\n"
	v := url.Values{"subject": {"[Site] " + host + " · Tivicast pour PC " + st.App}, "body": {body}}
	return "mailto:support@rollandostudio.com?" + strings.ReplaceAll(v.Encode(), "+", "%20")
}

func clipText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
