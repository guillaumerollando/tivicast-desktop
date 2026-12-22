// Package subs prépare des sous-titres pour la télé, comme l'appli mobile (Subtitles.kt, SubtitleFinder.kt) : il lit les
// fichiers SRT, WebVTT, ASS/SSA et TTML, les décale, les rend en SRT (le format que les télés DLNA lisent le mieux) ou en
// WebVTT (Google Cast), et en cherche en ligne d'après le nom du film ou de l'épisode.
package subs

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Cue est une réplique : début et fin en millisecondes, et son texte.
type Cue struct {
	Start, End int64
	Text       string
}

var (
	reBlank   = regexp.MustCompile(`\n\s*\n`)
	reSrtTime = regexp.MustCompile(`(\d{1,2}):(\d{2}):(\d{2})[,.](\d{3})\s*-->\s*(\d{1,2}):(\d{2}):(\d{2})[,.](\d{3})`)
	reTag     = regexp.MustCompile(`</?([a-zA-Z0-9.]+)[^>]*>`)
	reAssCode = regexp.MustCompile(`\{[^}]*\}`)
	reTTML    = regexp.MustCompile(`<(\w+:)?tt[\s>]`)
	reClock   = regexp.MustCompile(`^(\d+):(\d{2}):(\d{2})(?:([.:])(\d+))?$`)
	reOffset  = regexp.MustCompile(`^([\d.]+)(h|m|s|ms|f|t)$`)
)

// Parse lit des sous-titres, quel que soit leur format. Rien de lisible : une liste vide.
func Parse(b []byte) []Cue {
	s := decode(b)
	s = strings.TrimPrefix(s, "\uFEFF")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	head := strings.TrimSpace(s)
	var out []Cue
	switch {
	case strings.HasPrefix(head, "WEBVTT"):
		out = fromVtt(s)
	case reTTML.MatchString(head[:min(len(head), 4000)]):
		out = fromTTML(s)
	case strings.HasPrefix(head, "[Script Info]") || strings.Contains(s, "\n[Events]"):
		out = fromAss(s)
	default:
		out = fromSrt(s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// decode : UTF-8, sinon Windows-1252 (les vieux SRT français).
func decode(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	if s, err := charmap.Windows1252.NewDecoder().Bytes(b); err == nil {
		return string(s)
	}
	return string(b)
}

func ms(h, m, s, f string) int64 {
	a, _ := strconv.ParseInt(h, 10, 64)
	b, _ := strconv.ParseInt(m, 10, 64)
	c, _ := strconv.ParseInt(s, 10, 64)
	d, _ := strconv.ParseInt(f, 10, 64)
	return ((a*60+b)*60+c)*1000 + d
}

func fromSrt(s string) []Cue {
	var out []Cue
	for _, block := range reBlank.Split(s, -1) {
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		for i, l := range lines {
			if g := reSrtTime.FindStringSubmatch(l); g != nil {
				if t := strings.TrimSpace(strings.Join(lines[i+1:], "\n")); t != "" {
					out = append(out, Cue{ms(g[1], g[2], g[3], g[4]), ms(g[5], g[6], g[7], g[8]), t})
				}
				break
			}
		}
	}
	return out
}

// keepTags : seuls l'italique, le gras et le souligné restent (les télés les comprennent) ; les autres balises s'en vont.
func keepTags(s string) string {
	return reTag.ReplaceAllStringFunc(s, func(t string) string {
		if n := strings.ToLower(reTag.FindStringSubmatch(t)[1]); n == "i" || n == "b" || n == "u" {
			if strings.HasPrefix(t, "</") {
				return "</" + n + ">"
			}
			return "<" + n + ">"
		}
		return ""
	})
}

func vttTime(t string) (int64, bool) {
	p := strings.Split(strings.TrimSpace(t), ":")
	if len(p) == 2 {
		p = append([]string{"0"}, p...)
	}
	if len(p) != 3 {
		return 0, false
	}
	sec, frac, _ := strings.Cut(p[2], ".")
	frac = (frac + "000")[:3]
	return ms(p[0], p[1], sec, frac), true
}

func fromVtt(s string) []Cue {
	var out []Cue
	for _, block := range reBlank.Split(s, -1) {
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		for i, l := range lines {
			a, b, ok := strings.Cut(l, "-->")
			if !ok {
				continue
			}
			f := strings.Fields(b)
			start, ok1 := vttTime(a)
			if len(f) == 0 || !ok1 {
				break
			}
			end, ok2 := vttTime(f[0])
			t := strings.TrimSpace(keepTags(strings.Join(lines[i+1:], "\n")))
			if ok2 && t != "" {
				out = append(out, Cue{start, end, t})
			}
			break
		}
	}
	return out
}

func assTime(t string) int64 {
	p := strings.Split(strings.TrimSpace(t), ":")
	if len(p) != 3 {
		return 0
	}
	sec, cs, _ := strings.Cut(p[2], ".")
	return ms(p[0], p[1], sec, (cs + "000")[:3])
}

func fromAss(s string) []Cue {
	fields := []string{"Layer", "Start", "End", "Style", "Name", "MarginL", "MarginR", "MarginV", "Effect", "Text"}
	events := false
	var out []Cue
	at := func(name string) int {
		for i, f := range fields {
			if strings.EqualFold(f, name) {
				return i
			}
		}
		return -1
	}
	for _, l := range strings.Split(s, "\n") {
		line := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(line, "["):
			events = strings.EqualFold(line, "[Events]")
		case !events:
		case strings.HasPrefix(line, "Format:"):
			fields = strings.Split(strings.TrimPrefix(line, "Format:"), ",")
			for i := range fields {
				fields[i] = strings.TrimSpace(fields[i])
			}
		case strings.HasPrefix(line, "Dialogue:"):
			parts := strings.SplitN(strings.TrimPrefix(line, "Dialogue:"), ",", len(fields))
			a, b, c := at("Start"), at("End"), at("Text")
			if len(parts) < len(fields) || a < 0 || b < 0 || c < 0 {
				continue
			}
			t := reAssCode.ReplaceAllString(parts[c], "")
			t = strings.TrimSpace(strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ").Replace(t))
			if t != "" {
				out = append(out, Cue{assTime(parts[a]), assTime(parts[b]), t})
			}
		}
	}
	return out
}

// fromTTML : TTML, EBU-TT-D, IMSC (sous-titres des diffuseurs européens). Chaque <p begin end> est une réplique.
func fromTTML(s string) []Cue {
	d := xml.NewDecoder(strings.NewReader(s))
	d.Strict = false
	frameRate, tickRate := 30.0, 1e7
	seconds := func(v string) (float64, bool) {
		v = strings.TrimSpace(v)
		if g := reClock.FindStringSubmatch(v); g != nil {
			h, _ := strconv.ParseFloat(g[1], 64)
			m, _ := strconv.ParseFloat(g[2], 64)
			x, _ := strconv.ParseFloat(g[3], 64)
			f := 0.0
			if g[5] != "" {
				if g[4] == "." {
					f, _ = strconv.ParseFloat("0."+g[5], 64)
				} else {
					n, _ := strconv.ParseFloat(g[5], 64)
					f = n / frameRate
				}
			}
			return h*3600 + m*60 + x + f, true
		}
		if g := reOffset.FindStringSubmatch(v); g != nil {
			n, _ := strconv.ParseFloat(g[1], 64)
			switch g[2] {
			case "h":
				return n * 3600, true
			case "m":
				return n * 60, true
			case "s":
				return n, true
			case "ms":
				return n / 1000, true
			case "f":
				return n / frameRate, true
			}
			return n / tickRate, true
		}
		return 0, false
	}
	var out []Cue
	var cur *Cue
	var text strings.Builder
	depth := 0
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			attr := func(n string) string {
				for _, a := range t.Attr {
					if a.Name.Local == n {
						return a.Value
					}
				}
				return ""
			}
			switch t.Name.Local {
			case "tt":
				if f, err := strconv.ParseFloat(attr("frameRate"), 64); err == nil && f > 0 {
					frameRate = f
				}
				if f, err := strconv.ParseFloat(attr("tickRate"), 64); err == nil && f > 0 {
					tickRate = f
				}
			case "p":
				b, ok := seconds(attr("begin"))
				e, ok2 := seconds(attr("end"))
				if !ok2 {
					if du, ok3 := seconds(attr("dur")); ok3 {
						e, ok2 = b+du, true
					}
				}
				if ok && ok2 {
					cur, depth = &Cue{Start: int64(b * 1000), End: int64(e * 1000)}, 0
					text.Reset()
				}
			case "br":
				if cur != nil {
					text.WriteByte('\n')
				}
			}
			if cur != nil {
				depth++
			}
		case xml.EndElement:
			if cur != nil {
				if depth--; depth == 0 {
					lines := strings.Split(text.String(), "\n")
					for i := range lines {
						lines[i] = strings.Join(strings.Fields(lines[i]), " ")
					}
					if cur.Text = strings.TrimSpace(strings.Join(lines, "\n")); cur.Text != "" {
						out = append(out, *cur)
					}
					cur = nil
				}
			}
		case xml.CharData:
			if cur != nil {
				text.Write(t)
			}
		}
	}
	return out
}

func stamp(ms int64, sep string) string {
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", ms/3600000, ms/60000%60, ms/1000%60, sep, ms%1000)
}

// shifted décale les répliques de shift millisecondes (positif : plus tard). Celles qui tomberaient avant le début s'en vont.
func shifted(cues []Cue, shift int64) []Cue {
	out := make([]Cue, 0, len(cues))
	for _, c := range cues {
		c.Start, c.End = c.Start+shift, c.End+shift
		if c.End <= 0 {
			continue
		}
		c.Start = max(0, c.Start)
		out = append(out, c)
	}
	return out
}

// SRT écrit les répliques en SRT UTF-8 (avec la marque du début, que certaines télés attendent pour les accents).
func SRT(cues []Cue, shift int64) []byte {
	var b strings.Builder
	b.WriteString("\uFEFF")
	for i, c := range shifted(cues, shift) {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, stamp(c.Start, ","), stamp(c.End, ","), c.Text)
	}
	return []byte(b.String())
}

// VTT écrit les répliques en WebVTT, le format de Google Cast.
func VTT(cues []Cue, shift int64) []byte {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range shifted(cues, shift) {
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", stamp(c.Start, "."), stamp(c.End, "."), c.Text)
	}
	return []byte(b.String())
}
