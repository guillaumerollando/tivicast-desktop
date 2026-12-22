package rules

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const maxName = 180 // octets du nom sans l'extension : de la marge pour « (2) » et les chemins longs de Windows

// safeName retire d'un nom ce que Windows refuse (< > : " / \ | ? * et les caractères de contrôle), les points et espaces
// en fin de nom et les noms réservés (CON, NUL, COM1…). Le même nom marche donc partout, même sur une clé lue sous Windows.
func safeName(s string) string {
	s = strings.NewReplacer(": ", " - ", ":", "-", "/", "-", "\\", "-", "\"", "'", "|", "-", "*", "", "?", "", "<", "", ">", "").Replace(s)
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > maxName {
		cut := maxName
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	s = strings.TrimRight(s, ". ")
	s = strings.TrimLeft(s, " ")
	if reserved(s) {
		s += "_"
	}
	return s
}

func reserved(s string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(s), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
		return true
	}
	return false
}

var accents = runes.Remove(runes.In(unicode.Mn))

func plain(s string) string {
	s = strings.NewReplacer("œ", "oe", "Œ", "Oe", "æ", "ae", "Æ", "Ae", "ß", "ss", "&", " and ").Replace(s)
	if t, _, err := transform.String(transform.Chain(norm.NFD, accents, norm.NFC), s); err == nil {
		s = t
	}
	return s
}

// words coupe un titre en mots (lettres et chiffres), apostrophes comprises : « L'Ère du Temps » → L, Ère, du, Temps.
func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// fold : minuscules, sans accents ni ponctuation, pour comparer deux titres.
func fold(s string) string { return strings.ToLower(strings.Join(words(plain(s)), " ")) }

// styled écrit un morceau de nom (titre, nom de dossier) dans un format.
func styled(s, format string) string {
	switch format {
	case Dots:
		return strings.Join(words(safeName(s)), ".")
	case Snake, Kebab:
		sep := "_"
		if format == Kebab {
			sep = "-"
		}
		return strings.ToLower(strings.Join(words(plain(s)), sep))
	}
	return safeName(s)
}

// movieName : « Titre (Année) », « Titre.Année », « titre_annee », « titre-annee » (sans l'extension).
func movieName(title string, year int, format string) string {
	t := styled(title, format)
	if t == "" {
		return ""
	}
	y := fmt.Sprint(year)
	switch format {
	case Dots:
		return t + "." + y
	case Snake:
		return t + "_" + y
	case Kebab:
		return t + "-" + y
	}
	return safeName(t + " (" + y + ")")
}

// episodeName : « Série - S01E02 - Titre de l'épisode » et ses équivalents.
func episodeName(show string, season, episode int, title, format string) string {
	t := styled(show, format)
	if t == "" {
		return ""
	}
	code := fmt.Sprintf("S%02dE%02d", season, episode)
	e := styled(title, format)
	switch format {
	case Dots:
		return join(".", t, code, e)
	case Snake:
		return join("_", t, strings.ToLower(code), e)
	case Kebab:
		return join("-", t, strings.ToLower(code), e)
	}
	return safeName(join(" - ", t, code, e))
}

func join(sep string, parts ...string) string {
	out := []string{}
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}
