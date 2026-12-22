package control

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/rollandostudio/tivicast-desktop/internal/history"
)

// Séries vues dans le navigateur : de quelle série et de quel épisode est une page, et les autres épisodes qu'elle
// montre. Mêmes règles que le téléphone (browser/Episodes.kt, browser/PageTitle.kt) pour l'adresse et le titre, plus ce
// que la page déclare (JSON-LD TVEpisode, partOfSeries) et ses liens vers les autres épisodes. Tout vient du site : traité
// comme venant d'un inconnu (adresses revérifiées, textes coupés).

// PageMeta : ce que le repérage (sniff.js) lit dans la page.
type PageMeta struct {
	OG    string     // og:title
	LD    []LDVideo  // vidéos déclarées en JSON-LD (TVEpisode, Episode, VideoObject)
	Links []PageLink // liens de la page vers son propre site
	Next  string     // lien « épisode suivant » (rel=next, « Épisode suivant »…)
	Prev  string     // lien « épisode précédent »
}

// LDVideo : une vidéo déclarée par la page.
type LDVideo struct {
	Name, Series    string
	Season, Episode int
}

// PageLink : un lien de la page, et son texte.
type PageLink struct{ URL, Text string }

// webShow : ce qu'on sait de la vidéo d'une page. Series vide : pas une série (un film, une vidéo).
type webShow struct {
	Title           string
	Series          string
	Season, Episode int
	Eps             []history.WebEp
}

// ---------------------------------------------------------------- l'adresse (Episodes.kt)

// urlEp : un numéro d'épisode dans l'adresse d'une page. explicit : le mot « épisode » (ou ep=, ou « 2-6 », la partie
// 2 sur 6) y est, pas seulement un nombre à la fin.
type urlEp struct {
	number   int
	next     string
	explicit bool
	at, n    int
}

var (
	epQuery    = regexp.MustCompile(`(?i)([?&](?:ep|episode|e)=)(\d{1,4})(?:\D|$)`)
	epNamed    = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:episode|episodio|épisode|folge|ep|e)[-_ ./]?(\d{1,4})(?:\D|$)`)
	epPartOf   = regexp.MustCompile(`[-_](\d{1,2})[-_](\d{1,2})/?$`)
	epTrailing = regexp.MustCompile(`(?i)[-_/](\d{1,4})((?:[-_/.](?:vostfr|vf|vo|fr|en|sub|dub|hd|html?|php))*/?)$`)
	programID  = regexp.MustCompile(`/(\d{4,})-(\d{3})-([A-Z])/`)
)

func findEp(u string) *urlEp {
	cut := strings.IndexAny(u, "?#")
	if cut < 0 {
		cut = len(u)
	}
	path, rest := u[:cut], u[cut:]
	build := func(at int, digits string) *urlEp {
		n, _ := strconv.Atoi(digits)
		if n <= 0 || n >= 1900 && n <= 2100 { // une année, pas un épisode
			return nil
		}
		next := strconv.Itoa(n + 1)
		for len(next) < len(digits) {
			next = "0" + next
		}
		return &urlEp{number: n, next: u[:at] + next + u[at+len(digits):], explicit: true, at: at, n: len(digits)}
	}
	if m := epQuery.FindStringSubmatchIndex(rest); m != nil {
		return build(cut+m[4], rest[m[4]:m[5]])
	}
	after := 0
	if i := strings.Index(path, "://"); i >= 0 {
		if j := strings.Index(path[i+3:], "/"); j >= 0 {
			after = i + 3 + j
		} else {
			after = len(path)
		}
	}
	p := path[after:]
	if all := epNamed.FindAllStringSubmatchIndex(p, -1); len(all) > 0 {
		m := all[len(all)-1]
		return build(after+m[2], p[m[2]:m[3]])
	}
	if m := epPartOf.FindStringSubmatchIndex(p); m != nil {
		n, _ := strconv.Atoi(p[m[2]:m[3]])
		of, _ := strconv.Atoi(p[m[4]:m[5]])
		if n >= 1 && n <= of && of >= 2 && of <= 99 {
			e := build(after+m[2], p[m[2]:m[3]])
			if e == nil {
				return nil
			}
			if n == of { // dernière partie : pas de suivant
				e.next = ""
			} else if id := programID.FindStringSubmatchIndex(e.next); id != nil {
				// Identifiant qui porte aussi le numéro de partie (Arte : « 130430-001-A » → « 130430-002-A »).
				if k, _ := strconv.Atoi(e.next[id[4]:id[5]]); k == n {
					e.next = e.next[:id[4]] + pad3(n+1) + e.next[id[5]:]
				}
			}
			return e
		}
	}
	if m := epTrailing.FindStringSubmatchIndex(p); m != nil {
		if e := build(after+m[2], p[m[2]:m[3]]); e != nil {
			e.explicit = false
			return e
		}
	}
	return nil
}

func pad3(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 3 {
		s = "0" + s
	}
	return s
}

// seriesKey : l'adresse sans le numéro d'épisode (ni http, www, #ancre). Deux épisodes de la même série ont la même
// clé ; deux séries d'un même site, non.
func seriesKey(u string) string {
	u, _, _ = strings.Cut(u, "#")
	base, _, _ := strings.Cut(u, "?")
	e := findEp(u)
	if e != nil {
		base = u[:e.at] + "#" + u[e.at+e.n:]
		// Identifiant qui porte aussi le numéro de partie (Arte : « 130430-003-A ») : sans lui, chaque épisode aurait sa
		// propre clé.
		base = programID.ReplaceAllString(base, "/$1-#-$3/")
	}
	if i := strings.Index(base, "://"); i >= 0 {
		base = base[i+3:]
	}
	return strings.ToLower(strings.TrimRight(strings.TrimPrefix(base, "www."), "/"))
}

// ---------------------------------------------------------------- le titre (PageTitle.kt)

var (
	titleSep   = regexp.MustCompile(`\s+[·|•–—-]\s+`)
	watchPart  = regexp.MustCompile(`(?i)^(regarder|voir|watch|ansehen|hier anschauen|guarda|ver|kijk|stream(ing)?|free download|téléchargement)\b|\b(en streaming|streaming( vf| vostfr)?|online|en ligne|en replay|replay)$`)
	titleSxE   = regexp.MustCompile(`(?i)(?:^|[^\pL\d])S(\d{1,2})\s?E(\d{1,4})(?:[^\d]|$)`)
	titleSea   = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:saison|season|staffel|temporada|stagione|seizoen|sezon|sezona|säsong)\s*(\d{1,3})(?:[^\d]|$)`)
	titleEp    = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:épisode|episode|episodio|episódio|folge|aflevering|odcinek|avsnitt|ep\.?)\s*(\d{1,4})(?:[^\d]|$)`)
	titlePart  = regexp.MustCompile(`\((\d{1,2})\s*/\s*(\d{1,2})\)`)
	titleTrail = regexp.MustCompile(`[\s·|•–—:,(-]+$`)
	titleTail  = regexp.MustCompile(`(?i)\s+(en streaming|streaming( vf| vostfr)?( gratuit)?|online free|online|free online|gratuit|en ligne|hd)$`)
)

// cleanTitle retire le nom du site et les formules (« – Regarder la série », « | ARTE »).
func cleanTitle(t, host string) string {
	t = strings.Join(strings.Fields(t), " ")
	if t == "" {
		return ""
	}
	site := letters(strings.Split(strings.TrimPrefix(strings.ToLower(host), "www."), ".")[0])
	var keep []string
	for _, p := range titleSep.Split(t, -1) {
		n := letters(p)
		if n == "" || len(site) >= 3 && (strings.Contains(n, site) || strings.Contains(site, n) && len(n) >= 4) || watchPart.MatchString(strings.TrimSpace(p)) {
			continue
		}
		keep = append(keep, strings.TrimSpace(p))
	}
	out := strings.Join(keep, " – ")
	if len(keep) == 0 {
		out = t
	}
	for range 2 {
		out = titleTail.ReplaceAllString(out, "")
	}
	return out
}

func letters(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// parseTitle : la série, la saison et l'épisode écrits dans un titre déjà nettoyé (« Blood – Saison 1 (2/6) »,
// « Frieren – Épisode 8 », « Dark S01E03 »).
func parseTitle(t string) (series string, season, episode int) {
	cut := len(t)
	at := func(m []int) {
		if m != nil && m[0] < cut {
			cut = m[0]
		}
	}
	num := func(m []int, k int) int { n, _ := strconv.Atoi(t[m[2*k]:m[2*k+1]]); return n }
	if m := titleSxE.FindStringSubmatchIndex(t); m != nil {
		season, episode = num(m, 1), num(m, 2)
		at(m)
	}
	if m := titleSea.FindStringSubmatchIndex(t); m != nil {
		if season == 0 {
			season = num(m, 1)
		}
		at(m)
	}
	if m := titleEp.FindStringSubmatchIndex(t); m != nil {
		if episode == 0 {
			episode = num(m, 1)
		}
		at(m)
	}
	if m := titlePart.FindStringSubmatchIndex(t); m != nil {
		if n, of := num(m, 1), num(m, 2); n >= 1 && n <= of && of >= 2 {
			if episode == 0 {
				episode = n
			}
			at(m)
		}
	}
	if episode == 0 {
		return "", 0, 0
	}
	series = strings.TrimSpace(titleTrail.ReplaceAllString(t[:cut], ""))
	return series, season, episode
}

// ---------------------------------------------------------------- la page

// webSeries : la série et l'épisode de la page, et les autres épisodes qu'elle montre.
func webSeries(page, title string, m PageMeta) webShow {
	pu, err := url.Parse(page)
	if err != nil {
		return webShow{Title: title}
	}
	host := pu.Hostname()
	clean := cleanTitle(title, host)
	out := webShow{Title: clean}
	if out.Title == "" {
		out.Title = cleanTitle(m.OG, host)
	}
	// Ce que la page déclare, puis son titre, puis l'adresse.
	for _, v := range m.LD {
		name := cleanTitle(v.Series, host)
		s, sea, ep := parseTitle(name)
		if s == "" {
			s = name
		}
		if v.Episode > 0 {
			ep = v.Episode
		}
		if v.Season > 0 {
			sea = v.Season
		}
		if ep == 0 {
			_, _, ep = parseTitle(cleanTitle(v.Name, host))
		}
		if ep > 0 {
			out.Series, out.Season, out.Episode = s, sea, ep
			break
		}
	}
	for _, t := range []string{clean, cleanTitle(m.OG, host)} {
		s, sea, ep := parseTitle(t)
		if ep == 0 {
			continue
		}
		if out.Episode == 0 {
			out.Episode = ep
		}
		if out.Season == 0 {
			out.Season = sea
		}
		if out.Series == "" || len(s) > 0 && len(s) < len(out.Series) {
			out.Series = s
		}
		break
	}
	here := findEp(page)
	if out.Episode == 0 && here != nil && here.explicit {
		out.Episode = here.number
		out.Series = clean
	}
	if out.Episode == 0 || out.Series == "" {
		return webShow{Title: out.Title}
	}
	out.Series = clip(out.Series, 120)
	// Les autres épisodes : les liens de la page vers la même série (même adresse au numéro près, ou titre « Épisode 3 »
	// de la même série).
	key, sameURL := seriesKey(page), here != nil && here.explicit
	by := map[string]history.WebEp{}
	add := func(u, text string, ep int) {
		a := webAddress(u)
		if a == nil || !strings.EqualFold(a.Hostname(), host) {
			return
		}
		s := a.String()
		if _, ok := by[s]; ok && ep == 0 {
			return
		}
		name := cleanTitle(text, host)
		ts, tsea, tep := parseTitle(name)
		sea := out.Season
		if tsea > 0 && (ts == "" || strings.EqualFold(ts, out.Series)) {
			sea = tsea
		}
		if ep == 0 {
			if e := findEp(s); sameURL && e != nil && seriesKey(s) == key {
				ep = e.number
			} else if tep > 0 && strings.EqualFold(ts, out.Series) {
				ep = tep
			}
		}
		if ep <= 0 {
			return
		}
		by[s] = history.WebEp{URL: s, Title: clip(name, 120), Season: sea, Episode: ep}
	}
	for i, l := range m.Links {
		if i >= 400 {
			break
		}
		add(l.URL, l.Text, 0)
	}
	if m.Next != "" {
		add(m.Next, "", 0)
		if a := webAddress(m.Next); a != nil {
			if _, ok := by[a.String()]; !ok {
				add(m.Next, "", out.Episode+1)
			}
		}
	}
	if m.Prev != "" && out.Episode > 1 {
		add(m.Prev, "", 0)
		if a := webAddress(m.Prev); a != nil {
			if _, ok := by[a.String()]; !ok {
				add(m.Prev, "", out.Episode-1)
			}
		}
	}
	if p := webAddress(page); p != nil {
		by[p.String()] = history.WebEp{URL: p.String(), Title: clip(clean, 120), Season: out.Season, Episode: out.Episode}
	}
	if len(by) > 1 {
		for _, e := range by {
			out.Eps = append(out.Eps, e)
		}
	}
	return out
}

// webNext : l'épisode qui suit celui-ci, d'après la liste connue de la série, sinon d'après l'adresse.
func webNext(h history.Entry, eps []history.WebEp) (history.WebEp, bool) {
	if len(eps) > 0 {
		for _, e := range eps { // la liste est rangée par saison puis épisode
			if e.URL != h.Key && (e.Season > h.Season || e.Season == h.Season && e.Episode > h.Episode) {
				return e, true
			}
		}
		return history.WebEp{}, false
	}
	if e := findEp(h.Key); e != nil && e.explicit && e.next != "" && webAddress(e.next) != nil {
		return history.WebEp{URL: e.next, Season: h.Season, Episode: h.Episode + 1}, true
	}
	return history.WebEp{}, false
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
