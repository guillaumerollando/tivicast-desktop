package channels

import (
	"net/url"
	"regexp"
	"strings"
)

// Lecture d'une liste de chaînes (M3U) ajoutée sur ce PC, avec les mêmes règles que l'appli du téléphone (Iptv.kt).

// IsList dit si ce texte est une liste de chaînes, et pas la liste des morceaux d'une seule vidéo (HLS).
func IsList(text string) bool {
	head := strings.TrimLeft(text, "\ufeff \n\r\t")
	if !strings.HasPrefix(head, "#EXTM3U") || !strings.Contains(head, "#EXTINF") {
		return false
	}
	return !strings.Contains(head, "#EXT-X-TARGETDURATION") && !strings.Contains(head, "#EXT-X-STREAM-INF") &&
		!strings.Contains(head, "#EXT-X-MEDIA-SEQUENCE")
}

var (
	attr     = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)
	quality  = regexp.MustCompile(`(?i)\s*\((?:\d{3,4}p|\d+k|4k|hd|sd|fhd|uhd)\)`)
	brackets = regexp.MustCompile(`\s*\[[^\]]*]`)
	marks    = regexp.MustCompile(`[Ⓐ-ⓩ①-⓿]`)
	spaces   = regexp.MustCompile(`\s+`)
)

// Des sites qui donnent une page et pas un flux : la télé ne saurait pas les lire.
var pageHosts = []string{"youtube.com", "youtu.be", "twitch.tv", "dailymotion.com", "facebook.com", "tiktok.com"}

// CleanName : « France 24 (1080p) [Geo-blocked] Ⓖ » → « France 24 ».
func CleanName(raw string) string {
	s := quality.ReplaceAllString(raw, "")
	s = brackets.ReplaceAllString(s, "")
	s = marks.ReplaceAllString(s, "")
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

// nameStart : début du nom, après la virgule de #EXTINF, en sautant celles des attributs entre guillemets.
func nameStart(inf string) int {
	quoted := false
	for i, c := range inf {
		if c == '"' {
			quoted = !quoted
		} else if c == ',' && !quoted {
			return i + 1
		}
	}
	return -1
}

// Parse lit les chaînes d'une liste. Une adresse n'y figure qu'une fois.
func Parse(text string) []Channel {
	var out []Channel
	seen := map[string]bool{}
	info := ""
	opts := map[string]string{}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		upper := strings.ToUpper(line)
		switch {
		case line == "":
		case strings.HasPrefix(upper, "#EXTINF"):
			info = line
			clear(opts)
		case strings.HasPrefix(upper, "#EXTVLCOPT:"):
			kv := line[len("#EXTVLCOPT:"):]
			k, v, _ := strings.Cut(kv, "=")
			opts[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		case strings.HasPrefix(line, "#"):
		default:
			inf := info
			info = ""
			if inf == "" || seen[line] {
				continue
			}
			u, err := url.Parse(line)
			if err != nil || u.Host == "" {
				continue
			}
			host := strings.ToLower(u.Hostname())
			page := false
			for _, p := range pageHosts {
				page = page || host == p || strings.HasSuffix(host, "."+p)
			}
			if page {
				continue
			}
			cut := nameStart(inf)
			head, title := inf, ""
			if cut > 0 {
				head, title = inf[:cut], strings.TrimSpace(inf[cut:])
			}
			a := map[string]string{}
			for _, m := range attr.FindAllStringSubmatch(head, -1) {
				a[strings.ToLower(m[1])] = m[2]
			}
			if title == "" {
				title = a["tvg-name"]
			}
			c := Channel{Name: CleanName(title), URL: line, Headers: map[string]string{}}
			if l := a["tvg-logo"]; strings.HasPrefix(strings.ToLower(l), "http") {
				c.Logo = l
			}
			if id, _, _ := strings.Cut(a["tvg-id"], "@"); strings.TrimSpace(id) != "" {
				c.TvgID = strings.TrimSpace(id)
			}
			cc := a["tvg-country"]
			if cc != "" {
				cc, _, _ = strings.Cut(strings.ReplaceAll(cc, ",", ";"), ";")
			} else if id, _, _ := strings.Cut(a["tvg-id"], "@"); strings.Contains(id, ".") {
				cc = id[strings.LastIndex(id, ".")+1:]
			}
			if cc = strings.ToLower(strings.TrimSpace(cc)); len(cc) == 2 {
				c.Country = cc
			}
			if g, _, _ := strings.Cut(a["group-title"], ";"); strings.TrimSpace(g) != "" && !strings.EqualFold(strings.TrimSpace(g), "undefined") {
				c.Group = strings.TrimSpace(g)
			}
			for _, v := range []string{a["http-user-agent"], opts["http-user-agent"]} {
				if v != "" {
					c.Headers["User-Agent"] = v
					break
				}
			}
			for _, v := range []string{a["http-referrer"], a["http-referer"], opts["http-referrer"], opts["http-referer"]} {
				if v != "" {
					c.Headers["Referer"] = v
					break
				}
			}
			if c, ok := clean(c); ok && len(out) < maxChannels {
				seen[line] = true
				out = append(out, c)
			}
			clear(opts)
		}
	}
	return out
}

// GuideURLs : les guides des programmes que déclare la tête d'une liste (« x-tvg-url », « url-tvg »), comme
// Iptv.guideUrls du téléphone.
func GuideURLs(text string) []string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); !strings.HasPrefix(l, "#EXTM3U") {
			continue
		}
		a := map[string]string{}
		for _, m := range attr.FindAllStringSubmatch(l, -1) {
			a[strings.ToLower(m[1])] = m[2]
		}
		v := a["x-tvg-url"]
		if v == "" {
			v = a["url-tvg"]
		}
		out := []string{}
		for _, u := range strings.Split(v, ",") {
			if u = strings.TrimSpace(u); strings.HasPrefix(u, "http") {
				out = append(out, u)
			}
		}
		return out
	}
	return nil
}
