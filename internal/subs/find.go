package subs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// Online est un sous-titre trouvé en ligne : sa langue (« fre », « pob »…) et son adresse.
type Online struct {
	Lang string
	URL  string
}

// Finder cherche l'identifiant IMDb d'un film ou d'une série et ses sous-titres, par les mêmes annuaires que le
// téléphone : Cinemeta, l'annuaire des animés (Kitsu) et OpenSubtitles (par Stremio). Seuls le titre nettoyé, l'année,
// les numéros, le nom du fichier et sa taille partent en ligne, jamais le fichier ni son chemin.
type Finder struct {
	Client *http.Client
	// Adresses des annuaires (changées par les essais).
	Cinemeta, Kitsu, OpenSubtitles, IntroDB, KitsuAPI, AniSkip string

	mu    sync.Mutex
	found map[string]*Meta // dernières recherches, « introuvable » compris (nil)
	order []string
}

// Meta : un film ou une série trouvé.
type Meta struct {
	ID   string // tt…
	Name string
}

func (f *Finder) client() *http.Client {
	if f.Client != nil {
		return f.Client
	}
	return &http.Client{Timeout: 8 * time.Second}
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (f *Finder) get(ctx context.Context, address string, v any) error {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	q.Header.Set("User-Agent", "Tivicast")
	r, err := f.client().Do(q)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("réponse %d", r.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(v)
}

var accents = runes.Remove(runes.In(unicode.Mn))

var stop = map[string]bool{"the": true, "les": true, "des": true, "and": true, "une": true, "with": true, "from": true, "dans": true,
	"pour": true, "season": true, "saison": true, "part": true, "partie": true}

func words(s string) map[string]bool {
	if t, _, err := transform.String(transform.Chain(norm.NFD, accents), s); err == nil {
		s = t
	}
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		digits := strings.Trim(w, "0123456789") == ""
		if (len([]rune(w)) >= 4 || digits) && !stop[w] {
			out[w] = true
		}
	}
	return out
}

// Similar : le titre trouvé ressemble-t-il à celui cherché ? Les annuaires rendent toujours quelque chose, même sans
// rapport : il faut au moins un mot important en commun.
func Similar(query, found string) bool {
	a, b := words(query), words(found)
	if len(a) == 0 || len(b) == 0 {
		return strings.EqualFold(strings.TrimSpace(query), strings.TrimSpace(found))
	}
	for w := range a {
		if b[w] {
			return true
		}
	}
	return false
}

func sameWords(a, b string) bool {
	x, y := words(a), words(b)
	if len(x) != len(y) {
		return false
	}
	for w := range x {
		if !y[w] {
			return false
		}
	}
	return true
}

type metas struct {
	Metas []struct {
		ID          string `json:"id"`
		IMDb        string `json:"imdb_id"`
		Name        string `json:"name"`
		ReleaseInfo string `json:"releaseInfo"`
		Aliases     any    `json:"aliases"`
	} `json:"metas"`
}

// IMDb rend l'identifiant IMDb : Cinemeta (le bon type, puis l'autre), puis l'annuaire des animés.
func (f *Finder) IMDb(ctx context.Context, g titles.Guess) (Meta, bool) {
	if len([]rune(g.Title)) < 2 {
		return Meta{}, false
	}
	key := fmt.Sprintf("%s|%d|%v", strings.ToLower(g.Title), g.Year, g.Series)
	f.mu.Lock()
	if m, ok := f.found[key]; ok {
		f.mu.Unlock()
		if m == nil {
			return Meta{}, false
		}
		return *m, true
	}
	f.mu.Unlock()
	first, second := "movie", "series"
	if g.Series {
		first, second = second, first
	}
	sure := true
	m, ok := f.cinemeta(ctx, g, first, &sure)
	if !ok {
		m, ok = f.cinemeta(ctx, g, second, &sure)
	}
	if !ok {
		m, ok = f.kitsu(ctx, g, &sure)
	}
	if ok || sure {
		f.mu.Lock()
		if f.found == nil {
			f.found = map[string]*Meta{}
		}
		var keep *Meta
		if ok {
			keep = &m
		}
		f.found[key] = keep
		if f.order = append(f.order, key); len(f.order) > 32 {
			delete(f.found, f.order[0])
			f.order = f.order[1:]
		}
		f.mu.Unlock()
	}
	return m, ok
}

func (f *Finder) cinemeta(ctx context.Context, g titles.Guess, kind string, sure *bool) (Meta, bool) {
	var r metas
	u := or(f.Cinemeta, "https://v3-cinemeta.strem.io") + "/catalog/" + kind + "/top/search=" + url.PathEscape(g.Title) + ".json"
	if err := f.get(ctx, u, &r); err != nil {
		*sure = false
		return Meta{}, false
	}
	best := -1
	for i, m := range r.Metas {
		if !Similar(g.Title, m.Name) {
			continue
		}
		// Film dont l'année ne colle pas (à un an près) : une autre œuvre au titre voisin. Sans année chez l'annuaire, seul
		// un titre identique compte.
		y, err := strconv.Atoi(m.ReleaseInfo[:min(4, len(m.ReleaseInfo))])
		if !g.Series && g.Year > 0 {
			if err == nil && (y-g.Year > 1 || g.Year-y > 1) || err != nil && !sameWords(g.Title, m.Name) {
				continue
			}
		}
		if best < 0 {
			best = i
		}
		if g.Year > 0 && strings.HasPrefix(m.ReleaseInfo, strconv.Itoa(g.Year)) {
			best = i
			break
		}
	}
	if best < 0 {
		return Meta{}, false
	}
	m := r.Metas[best]
	id := or(m.IMDb, m.ID)
	if !strings.HasPrefix(id, "tt") {
		return Meta{}, false
	}
	return Meta{ID: id, Name: or(m.Name, g.Title)}, true
}

func (f *Finder) kitsu(ctx context.Context, g titles.Guess, sure *bool) (Meta, bool) {
	var r metas
	u := or(f.Kitsu, "https://anime-kitsu.strem.fun") + "/catalog/anime/kitsu-anime-list/search=" + url.PathEscape(g.Title) + ".json"
	if err := f.get(ctx, u, &r); err != nil {
		*sure = false
		return Meta{}, false
	}
	for _, m := range r.Metas {
		alias, _ := json.Marshal(m.Aliases)
		if strings.HasPrefix(m.IMDb, "tt") && (Similar(g.Title, m.Name) || Similar(g.Title, string(alias))) {
			return Meta{ID: m.IMDb, Name: or(m.Name, g.Title)}, true
		}
	}
	return Meta{}, false
}

// Find cherche les sous-titres d'un fichier : trois au plus par langue, les langues préférées en premier.
func (f *Finder) Find(ctx context.Context, file string, size int64, preferred []string) ([]Online, error) {
	g := titles.Parse(file)
	m, ok := f.IMDb(ctx, g)
	if !ok {
		return nil, nil
	}
	kind, full := "movie", m.ID
	if g.Series && g.Season > 0 && g.Episode > 0 {
		kind, full = "series", fmt.Sprintf("%s:%d:%d", m.ID, g.Season, g.Episode)
	}
	extra := "filename=" + url.PathEscape(path.Base(strings.ReplaceAll(file, `\`, "/")))
	if size > 0 {
		extra += "&videoSize=" + strconv.FormatInt(size, 10)
	}
	var r struct {
		Subtitles []struct {
			URL  string `json:"url"`
			Lang string `json:"lang"`
		} `json:"subtitles"`
	}
	u := or(f.OpenSubtitles, "https://opensubtitles-v3.strem.io") + "/subtitles/" + kind + "/" + url.PathEscape(full) + "/" + extra + ".json"
	if err := f.get(ctx, u, &r); err != nil {
		return nil, err
	}
	by := map[string][]Online{}
	for _, s := range r.Subtitles {
		if strings.HasPrefix(s.URL, "https://") && s.Lang != "" {
			if n := Norm(s.Lang); len(by[n]) < 3 {
				by[n] = append(by[n], Online{s.Lang, s.URL})
			}
		}
	}
	var out []Online
	seen := map[string]bool{}
	for _, p := range preferred {
		if p = Norm(p); !seen[p] {
			seen[p] = true
			out = append(out, by[p]...)
		}
	}
	var rest []string
	for k := range by {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		out = append(out, by[k]...)
	}
	return out, nil
}

// Norm ramène un code de langue (« fre », « fra », « ger », « pob », « pt-br ») à un code court (« fr », « de », « pt-BR »).
func Norm(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	switch c {
	case "", "und", "zxx", "mul":
		return ""
	case "pob", "pt-br", "ptbr":
		return "pt-BR"
	case "spn", "ea":
		return "es"
	case "fre":
		return "fr"
	case "ger":
		return "de"
	case "dut":
		return "nl"
	case "chi":
		return "zh"
	case "cze":
		return "cs"
	case "gre":
		return "el"
	case "rum":
		return "ro"
	case "per":
		return "fa"
	case "alb":
		return "sq"
	case "arm":
		return "hy"
	case "baq":
		return "eu"
	case "bur":
		return "my"
	case "geo":
		return "ka"
	case "ice":
		return "is"
	case "mac":
		return "mk"
	case "mao":
		return "mi"
	case "may":
		return "ms"
	case "slo":
		return "sk"
	case "tib":
		return "bo"
	case "wel":
		return "cy"
	}
	if t, err := language.Parse(c); err == nil {
		if b, conf := t.Base(); conf != language.No {
			s := b.String()
			if r, conf := t.Region(); conf == language.Exact {
				return s + "-" + r.String()
			}
			return s
		}
	}
	return c
}
