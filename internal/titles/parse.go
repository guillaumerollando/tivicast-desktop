package titles

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Guess est ce que le nom d'un fichier dit d'un film ou d'un épisode. Mêmes règles que l'appli (SubtitleFinder.kt).
type Guess struct {
	Key     string `json:"key"` // même film, ou même série : même clé
	Title   string `json:"title"`
	Year    int    `json:"year,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Series  bool   `json:"series,omitempty"`
	// Sure : épisode écrit « S01E02 » ou « 1x02 ». Sinon, c'est un numéro au bout du nom, qui peut vouloir dire autre chose.
	Sure bool `json:"sure,omitempty"`
	// release : nom de fichier typique d'un film (qualité, codec, année entre parenthèses, « [Groupe] » devant).
	release bool
}

var (
	reSep     = regexp.MustCompile(`[._]+`)
	reSpaces  = regexp.MustCompile(`\s+`)
	reYearIn  = regexp.MustCompile(`[(\[]((?:18|19|20)\d\d)[)\]]`)
	reBracket = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)`)
	reEpisode = regexp.MustCompile(`(?i)\bS(\d{1,2})[ ._-]?E(\d{1,3})(?:v\d)?\b|\b(\d{1,2})x(\d{2})\b`)
	reAnime   = regexp.MustCompile(`(?i)^(.+?)(?:\s+(?:S(\d{1,2})|Season\s*(\d{1,2})|Saison\s*(\d{1,2})|(\d{1,2})(?:st|nd|rd|th)\s+Season))?` +
		`\s*(?:-\s*|\s(?:E|Ep|Episode|Épisode)\.?\s*)(\d{1,4})(?:v\d)?(?:\s|$)`)
	reYear = regexp.MustCompile(`\b(19[0-9]\d|20[0-4]\d)\b`)
	// Marques techniques : tout ce qui suit n'est plus le titre.
	reStrong = regexp.MustCompile(`(?i)(?:^|[\s-])(?:2160p|1080[pi]|720p|576p|480p|4k|4klight|hdlight|uhd|hdr\d*\+?|bluray|blu-ray|brrip|bdrip|web[- ]?dl|webrip|` +
		`hdtv|dvdrip|dvd|remux|x26[45]|h ?26[45]|hevc|avc|xvid|divx|aac\d?|ac3|eac3|ddp?\d|dts|atmos|truehd|10bit|8bit|` +
		`vff|vfq|vf2|vostfr|truefrench|repack)(?:$|[\s+-].*$)`)
	// Mots qui peuvent aussi appartenir à un titre (« The English Patient ») : retirés seulement à la fin.
	reWeak   = regexp.MustCompile(`(?i)[\s-]+(?:multi|vf|vo|french|english|subbed|proper|extended|imax|internal|complete|integrale|web|dv|hdr)$`)
	reWeak1  = regexp.MustCompile(`(?i)^[\s-]*(?:multi|vf|vo|french|english|subbed|proper|extended|imax|internal|complete|web|dv|cam|final|unrated|remastered|directors?|part|partie|cd ?\d)\b`)
	reSeason = regexp.MustCompile(`(?i)^(?:season|saison|series|s)\s*\d{1,2}$|^(?:specials|bonus|extras)$`)
	reLetter = regexp.MustCompile(`^[a-zA-Z0-9]{2,4}$`)
)

// Parse lit le chemin d'une vidéo. Le nom du dossier sert quand celui du fichier ne suffit pas (« Dark/Saison 1/S01E02.mkv »).
func Parse(rel string) Guess {
	base := path.Base(rel)
	if e := strings.TrimPrefix(path.Ext(base), "."); reLetter.MatchString(e) && len(e) < len(base)-1 {
		base = strings.TrimSuffix(base, "."+e)
	}
	g := parse(base)
	if g.Series && len(fold(g.Title)) < 2 {
		for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
			if name := strings.TrimSpace(reSep.ReplaceAllString(path.Base(dir), " ")); !reSeason.MatchString(name) {
				p := parse(name)
				g.Title, g.Year = p.Title, p.Year
				break
			}
		}
	}
	if g.Title == "" {
		g.Title = strings.TrimSpace(reSep.ReplaceAllString(base, " "))
	}
	kind := "m"
	if g.Series {
		kind = "s"
	}
	year := ""
	if g.Year > 0 {
		year = strconv.Itoa(g.Year)
	}
	g.Key = kind + "|" + fold(g.Title) + "|" + year
	return g
}

func parse(base string) Guess {
	var g Guess
	sure := reYearIn.FindStringSubmatch(base)
	clean := reSep.ReplaceAllString(base, " ")
	clean = reYearIn.ReplaceAllString(clean, " $1 ")
	clean = strings.TrimSpace(reSpaces.ReplaceAllString(reBracket.ReplaceAllString(clean, " "), " "))
	title := clean
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if m := reEpisode.FindStringSubmatchIndex(clean); m != nil {
		s := reEpisode.FindStringSubmatch(clean)
		g.Series, g.Sure = true, true
		g.Season, g.Episode = num(s[1]+s[3]), num(s[2]+s[4])
		title = clean[:m[0]]
	} else if a := reAnime.FindStringSubmatch(clean); a != nil && num(a[6]) > 0 && num(a[6]) < 1900 {
		g.Series, g.Season, g.Episode = true, max(1, num(a[2]+a[3]+a[4]+a[5])), num(a[6])
		title = a[1]
	}
	full := title
	g.release = reStrong.MatchString(clean) || sure != nil || strings.HasPrefix(base, "[")
	if m := reYear.FindAllStringIndex(title, -1); m != nil {
		at := m[len(m)-1]
		if sure != nil { // une année entre parenthèses est sûre, même ancienne
			if i := strings.LastIndex(title, sure[1]); i >= 0 {
				at = []int{i, i + 4}
			}
		}
		rest := title[at[1]:]
		known := strings.TrimSpace(rest) == "" || sure != nil || g.Series || reWeak1.MatchString(rest) || strings.TrimSpace(reStrong.ReplaceAllString(rest, "")) == ""
		if at[0] > 0 && known {
			g.Year = num(title[at[0]:at[1]])
			title = title[:at[0]]
		}
	} else if sure != nil {
		if i := strings.LastIndex(title, sure[1]); i > 0 {
			g.Year, title = num(sure[1]), title[:i]
		}
	}
	title = reStrong.ReplaceAllString(title, "")
	if g.Year == 0 {
		for {
			t := reWeak.ReplaceAllString(title, "")
			if t == title {
				break
			}
			title = t
		}
	}
	g.Title = strings.Trim(reSpaces.ReplaceAllString(title, " "), " -")
	if g.Title == "" && !g.Series {
		g.Title = strings.Trim(full, " -")
	}
	return g
}

var accents = runes.Remove(runes.In(unicode.Mn))

// fold : minuscules, sans accents ni ponctuation. Deux titres écrits autrement mais identiques donnent le même texte.
func fold(s string) string {
	s = strings.NewReplacer("œ", "oe", "Œ", "oe", "æ", "ae", "&", " and ").Replace(s)
	if t, _, err := transform.String(transform.Chain(norm.NFD, accents), s); err == nil {
		s = t
	}
	var b strings.Builder
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(w)
	}
	return b.String()
}

// likeness : part de mots communs entre deux titres déjà passés par fold, de 0 à 1.
func likeness(a, b string) float64 {
	x, y := strings.Fields(a), map[string]bool{}
	for _, w := range strings.Fields(b) {
		y[w] = true
	}
	n := 0
	seen := map[string]bool{}
	for _, w := range x {
		if y[w] && !seen[w] {
			n++
		}
		seen[w] = true
	}
	if t := len(seen) + len(y) - n; t > 0 {
		return float64(n) / float64(t)
	}
	return 0
}

func (g Guess) String() string {
	return fmt.Sprintf("%s (%d) S%02dE%02d", g.Title, g.Year, g.Season, g.Episode)
}
