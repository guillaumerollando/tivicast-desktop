// Package epg : le programme en cours et le suivant de chaque chaîne, d'après les guides des programmes (XMLTV) que
// déclarent les listes de chaînes, comme l'appli du téléphone (Epg.kt). On ne lit que le guide du pays de la chaîne
// (quelques Mo), une fois toutes les 12 h, et on n'en garde qu'un résumé : les programmes d'hier soir à demain, titre et
// horaires, dans un fichier du dossier de données.
package epg

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// Prog : un programme, ses heures en millisecondes.
type Prog struct {
	Title string `json:"title"`
	Start int64  `json:"start"`
	Stop  int64  `json:"stop"`
}

// Guide : l'adresse d'un guide, et s'il fait partie d'une collection découpée par pays (à ne lire que pour ce pays).
type Guide struct {
	URL       string `json:"url"`
	ByCountry bool   `json:"byCountry,omitempty"`
}

const (
	fresh     = 12 * time.Hour
	retry     = time.Hour
	keep      = 4 // guides gardés en mémoire
	hour      = int64(time.Hour / time.Millisecond)
	maxGuide  = 1 << 30
	cacheName = ".v4.tsv"
)

// Store lit les guides et répond pour chaque chaîne.
type Store struct {
	dir    string
	log    *slog.Logger
	client *http.Client

	// Guides : ceux des listes (choisis par l'utilisateur, d'un abonnement, écrits en tête de la liste).
	Guides func() []Guide
	// Country : le pays de ce PC (« fr »), pour une chaîne qui ne dit pas le sien.
	Country func() string
	// Fallback : le guide gratuit d'un pays, en dernier recours (vide : aucun).
	Fallback func(cc string) string

	load   sync.Mutex // un guide lu à la fois, comme le téléphone
	mu     sync.Mutex
	mem    []*loaded
	failed map[string]time.Time
}

type loaded struct {
	url string
	at  time.Time
	idx map[string][]Prog
}

// Open prépare les guides gardés dans dir.
func Open(dir string, log *slog.Logger) *Store {
	return &Store{dir: dir, log: log, client: &http.Client{Timeout: 3 * time.Minute}, failed: map[string]time.Time{},
		Guides: func() []Guide { return nil }, Country: func() string { return "" }, Fallback: FreeGuide}
}

// FreeGuide : le guide gratuit d'un pays, celui que déclare la liste Free-TV (« …_FR1.xml.gz »).
func FreeGuide(cc string) string {
	code := strings.ToUpper(cc)
	if cc == "gb" {
		code = "UK"
	}
	return "https://epgshare01.online/epgshare01/epg_ripper_" + code + "1.xml.gz"
}

var (
	accents   = runes.Remove(runes.In(unicode.Mn))
	notAlnum  = regexp.MustCompile(`[^a-z0-9]+`)
	byCountry = regexp.MustCompile(`(?i)_([a-z]{2})\d*\.xml`)
	skip      = []string{"all_sources", "dummy"}
)

// Key : « Canal+ Sport » → « canalplussport » (lettres et chiffres seulement), comme Text.key du téléphone.
func Key(s string) string {
	if t, _, err := transform.String(transform.Chain(norm.NFD, accents), s); err == nil {
		s = t
	}
	return notAlnum.ReplaceAllString(strings.ReplaceAll(strings.ToLower(s), "+", "plus"), "")
}

// NowNext : en ce moment et ensuite (nil : rien de prévu), ou faux si aucun guide ne connaît la chaîne. Cherchée par
// son identifiant de guide (celui de la liste), sinon par son nom.
func (s *Store) NowNext(ctx context.Context, name, country, tvg string) (Prog, *Prog, bool) {
	now := time.Now().UnixMilli()
	progs := s.programmes(ctx, name, country, tvg, func(p []Prog) bool { _, _, ok := Pick(p, now); return ok })
	return Pick(progs, now)
}

// Schedule : la grille de la chaîne, d'hier soir à demain, sans les longs blocs « soirée » qui doublent les émissions
// qui les composent ; vide si aucun guide ne la connaît.
func (s *Store) Schedule(ctx context.Context, name, country, tvg string) []Prog {
	now := time.Now().UnixMilli()
	return WithoutBlocks(s.programmes(ctx, name, country, tvg, func(p []Prog) bool { _, _, ok := Pick(p, now); return ok }))
}

// CountryOf : le pays à retenir pour une chaîne (le sien, sinon celui de ce PC).
func (s *Store) CountryOf(country string) string {
	if cc := strings.ToLower(country); len(cc) == 2 {
		return cc
	}
	if cc := strings.ToLower(s.Country()); len(cc) == 2 {
		return cc
	}
	return ""
}

func (s *Store) programmes(ctx context.Context, name, country, tvg string, ok func([]Prog) bool) []Prog {
	cc := s.CountryOf(country)
	var urls []string
	for _, g := range s.Guides() {
		f := strings.ToLower(g.URL[strings.LastIndex(g.URL, "/")+1:])
		f, _, _ = strings.Cut(f, "?")
		if slices.ContainsFunc(skip, func(x string) bool { return strings.Contains(f, x) }) {
			continue
		}
		if m := byCountry.FindStringSubmatch(f); g.ByCountry && (m == nil || strings.ToLower(m[1]) != cc) {
			continue
		}
		if !slices.Contains(urls, g.URL) {
			urls = append(urls, g.URL)
		}
	}
	// Aucun guide déclaré ne connaît peut-être la chaîne : en dernier recours, le guide gratuit du pays.
	if cc != "" && s.Fallback != nil {
		if f := s.Fallback(cc); f != "" && !slices.Contains(urls, f) {
			urls = append(urls, f)
		}
	}
	var keys []string
	if tvg != "" {
		keys = append(keys, "id:"+strings.ToLower(tvg))
	}
	if k := Key(name); k != "" {
		keys = append(keys, k)
	}
	for _, u := range urls {
		if ctx.Err() != nil {
			return nil
		}
		idx := s.get(ctx, u, cc)
		for _, k := range keys {
			if p, found := idx[k]; found {
				if ok(p) {
					return p
				}
				break
			}
		}
	}
	return nil
}

// Pick : en ce moment, le programme commencé le plus récemment (certaines sources se chevauchent : un long bloc
// « soirée » et les épisodes qui le composent) ; ensuite, le premier qui commence après maintenant.
func Pick(progs []Prog, now int64) (Prog, *Prog, bool) {
	var cur *Prog
	for i, p := range progs {
		if now >= p.Start && now < p.Stop && (cur == nil || p.Start > cur.Start) {
			cur = &progs[i]
		}
	}
	if cur == nil {
		return Prog{}, nil, false
	}
	var next *Prog
	for i, p := range progs {
		if p.Start > now && p.Start >= cur.Start && (next == nil || p.Start < next.Start) {
			next = &progs[i]
		}
	}
	return *cur, next, true
}

// WithoutBlocks retire les programmes qui en recouvrent entièrement au moins deux autres (un bloc « soirée » et son détail).
func WithoutBlocks(progs []Prog) []Prog {
	out := []Prog{}
	seen := map[string]bool{}
	for i, p := range progs {
		n := 0
		for j, o := range progs {
			if i != j && o.Start >= p.Start && o.Stop <= p.Stop && (o.Start != p.Start || o.Stop != p.Stop) {
				n++
			}
		}
		k := strconv.FormatInt(p.Start, 10) + "|" + Key(p.Title)
		if n < 2 && !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}

// get rend l'index d'un guide : en mémoire, sinon dans son fichier s'il a moins de 12 h, sinon téléchargé.
func (s *Store) get(ctx context.Context, u, cc string) map[string][]Prog {
	s.load.Lock()
	defer s.load.Unlock()
	s.mu.Lock()
	for i, l := range s.mem {
		if l.url == u && time.Since(l.at) < fresh {
			s.mem = append(append([]*loaded{l}, s.mem[:i]...), s.mem[i+1:]...)
			s.mu.Unlock()
			return l.idx
		}
	}
	if t, bad := s.failed[u]; bad && time.Since(t) < retry {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	h := sha256.Sum256([]byte(u))
	cache := filepath.Join(s.dir, hex.EncodeToString(h[:8])+cacheName)
	var idx map[string][]Prog
	at := time.Now()
	if fi, err := os.Stat(cache); err == nil && time.Since(fi.ModTime()) < fresh {
		idx, at = readCache(cache), fi.ModTime()
	} else {
		var err error
		if idx, err = s.download(ctx, u, cache, cc); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			s.log.Info("guide des programmes illisible", "guide", Short(u), "err", err)
			idx = nil
			if _, err := os.Stat(cache); err == nil {
				idx = readCache(cache)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if idx == nil {
		s.failed[u] = time.Now()
		return nil
	}
	s.mem = append([]*loaded{{u, at, idx}}, s.mem...)
	if len(s.mem) > keep {
		s.mem = s.mem[:keep]
	}
	return idx
}

// Short : le nom du fichier d'un guide, sans ses paramètres (ils peuvent contenir un mot de passe), pour le journal.
func Short(u string) string {
	u, _, _ = strings.Cut(u, "?")
	return u[strings.LastIndex(u, "/")+1:]
}

func (s *Store) download(ctx context.Context, u, cache, cc string) (map[string][]Prog, error) {
	t0 := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Tivicast (+https://rollandostudio.com)")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("réponse %d", res.StatusCode)
	}
	b := bufio.NewReader(io.LimitReader(res.Body, maxGuide))
	var r io.Reader = b
	if head, _ := b.Peek(2); len(head) == 2 && head[0] == 0x1f && head[1] == 0x8b {
		z, err := gzip.NewReader(b)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		r = io.LimitReader(z, 4*maxGuide)
	}
	idx, err := Parse(r, ZoneOf(cc), time.Now())
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	var w strings.Builder
	for k, list := range idx {
		for _, p := range list {
			fmt.Fprintf(&w, "%s\t%d\t%d\t%s\n", k, p.Start, p.Stop, strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(p.Title))
		}
	}
	if err := config.WriteFile(cache, []byte(w.String())); err != nil {
		return nil, err
	}
	s.log.Info("guide des programmes lu", "guide", Short(u), "chaines", len(idx), "duree", time.Since(t0).Round(time.Millisecond))
	return idx, nil
}

func readCache(f string) map[string][]Prog {
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	out := map[string][]Prog{}
	for l := range strings.SplitSeq(string(b), "\n") {
		p := strings.SplitN(l, "\t", 4)
		if len(p) != 4 {
			continue
		}
		a, e1 := strconv.ParseInt(p[1], 10, 64)
		z, e2 := strconv.ParseInt(p[2], 10, 64)
		if e1 == nil && e2 == nil {
			out[p[0]] = append(out[p[0]], Prog{p[3], a, z})
		}
	}
	return out
}

// Heure écrite dans un titre : « Le 6h info », « Journal 20h00 », « 13h15, le dimanche ».
var (
	hourMin  = regexp.MustCompile(`^([01]?\d|2[0-3]) ?[hH]([0-5]\d)`)
	hourOnly = regexp.MustCompile(`^([01]?\d|2[0-3]) ?[hH]`)
)

func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// hourIn : l'heure écrite dans un titre, en minutes ; faux s'il n'y en a pas.
func hourIn(title string) (int, bool) {
	for i := 0; i < len(title); i++ {
		if !isDigit(title[i]) || i > 0 && (isDigit(title[i-1]) || title[i-1] == '/') {
			continue
		}
		for _, re := range []*regexp.Regexp{hourMin, hourOnly} {
			m := re.FindStringSubmatchIndex(title[i:])
			if m == nil || i+m[1] < len(title) && isLetter(title[i+m[1]]) {
				continue
			}
			h, _ := strconv.Atoi(title[i+m[2] : i+m[3]])
			mins := 0
			if len(m) > 5 && m[4] >= 0 {
				mins, _ = strconv.Atoi(title[i+m[4] : i+m[5]])
			}
			return h*60 + mins, true
		}
	}
	return 0, false
}

// HourGap : écart, en heures entières, entre l'heure annoncée par le guide et celle écrite dans le titre, à l'heure du
// pays de la chaîne ; faux si le titre n'en contient pas, ou si l'écart n'est pas proche d'un nombre d'heures entier.
func HourGap(title string, start int64, zone *time.Location) (int, bool) {
	if start <= 0 {
		return 0, false
	}
	want, ok := hourIn(title)
	if !ok {
		return 0, false
	}
	t := time.UnixMilli(start).In(zone)
	d := t.Hour()*60 + t.Minute() - want
	if d > 12*60 {
		d -= 24 * 60
	}
	if d < -12*60 {
		d += 24 * 60
	}
	h := int(roundHalf(float64(d) / 60))
	if abs(d-h*60) <= 20 && abs(h) <= 3 {
		return h, true
	}
	return 0, false
}

func roundHalf(x float64) float64 { // comme Math.round de Java : vers le haut à ,5
	f := float64(int64(x))
	if x < 0 && x != f {
		f--
	}
	if x-f >= .5 {
		return f + 1
	}
	return f
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// SourceShift : le décalage d'une source, l'écart le plus fréquent s'il est net (au moins 8 titres, et 2 sur 3
// d'accord) ; sinon 0. Mesuré sur le guide France : France Télévisions 1 h trop tôt, SFR et Télérama justes.
func SourceShift(gaps []int) int {
	if len(gaps) < 8 {
		return 0
	}
	n := map[int]int{}
	best, most := 0, 0
	for _, g := range gaps {
		n[g]++
		if n[g] > most {
			best, most = g, n[g]
		}
	}
	if best != 0 && most*3 >= len(gaps)*2 {
		return best
	}
	return 0
}

var zones = sync.OnceValue(func() map[string][]string {
	out := map[string][]string{}
	b, err := os.ReadFile("/usr/share/zoneinfo/zone.tab")
	if err != nil {
		return out
	}
	for l := range strings.SplitSeq(string(b), "\n") {
		if f := strings.Split(l, "\t"); len(f) >= 3 && !strings.HasPrefix(l, "#") {
			cc := strings.ToLower(f[0])
			out[cc] = append(out[cc], f[2])
		}
	}
	return out
})

// ZoneOf : le fuseau du pays de la chaîne (celui des heures écrites dans les titres) ; celui de ce PC à défaut.
func ZoneOf(cc string) *time.Location {
	mine := time.Local
	ids := zones()[strings.ToLower(cc)]
	if len(ids) == 0 || slices.Contains(ids, mine.String()) {
		return mine
	}
	if name := os.Getenv("TZ"); name != "" && slices.Contains(ids, strings.TrimPrefix(name, ":")) {
		return mine
	}
	if b, err := os.Readlink("/etc/localtime"); err == nil {
		if _, z, ok := strings.Cut(b, "zoneinfo/"); ok && slices.Contains(ids, z) {
			return mine
		}
	}
	for _, id := range ids {
		if l, err := time.LoadLocation(id); err == nil {
			return l
		}
	}
	return mine
}

func xmlTime(s string) int64 {
	s = strings.TrimSpace(s)
	if len(s) > 14 && s[14] != ' ' {
		s = s[:14] + " " + s[14:]
	}
	t, err := time.Parse("20060102150405 -0700", s)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

// Parse lit un guide en flux (il pèse des dizaines de Mo une fois décompressé) et n'en garde que les programmes autour
// de maintenant, rangés par clé : « id:<identifiant> », et la clé de chacun de ses noms.
func Parse(r io.Reader, zone *time.Location, at time.Time) (map[string][]Prog, error) {
	now := at.UnixMilli()
	from, to := now-6*hour, now+30*hour
	names := map[string]map[string]bool{} // id de chaîne → clés de nom
	progs := map[string][]Prog{}          // id de chaîne → programmes
	source := map[string]string{}         // id de chaîne → site d'où vient son programme
	samples := map[string][]int{}         // id de chaîne → écarts relevés (heures)
	addName := func(id, k string) {
		if names[id] == nil {
			names[id] = map[string]bool{}
		}
		names[id][k] = true
	}
	base := func(id string) string {
		if i := strings.LastIndex(id, "."); i >= 0 {
			return id[:i]
		}
		return id
	}
	d := xml.NewDecoder(r)
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(label string, in io.Reader) (io.Reader, error) {
		e, err := htmlindex.Get(label)
		if err != nil {
			return nil, err
		}
		return e.NewDecoder().Reader(in), nil
	}
	var chanID, pChan, title string
	var pStart, pStop int64
	inProg, gotTitle := false, false
	attr := func(e xml.StartElement, k string) string {
		for _, a := range e.Attr {
			if a.Name.Local == k {
				return a.Value
			}
		}
		return ""
	}
	text := func() string {
		var b strings.Builder
		for depth := 0; ; {
			t, err := d.Token()
			if err != nil {
				return b.String()
			}
			switch v := t.(type) {
			case xml.CharData:
				b.Write(v)
			case xml.StartElement:
				depth++
			case xml.EndElement:
				if depth == 0 {
					return b.String()
				}
				depth--
			}
		}
	}
	seen := 0
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if seen == 0 {
				return nil, err
			}
			break // fin tronquée : ce qui est lu sert quand même
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "channel":
				chanID = attr(e, "id")
				if chanID != "" {
					addName(chanID, Key(base(chanID)))
				}
			case "display-name":
				if chanID != "" && !inProg {
					addName(chanID, Key(text()))
				}
			case "url":
				if chanID != "" && !inProg {
					u := strings.TrimSpace(text())
					if _, rest, ok := strings.Cut(u, "//"); ok {
						u = rest
					}
					u, _, _ = strings.Cut(u, "/")
					source[chanID] = u
				}
			case "programme":
				pChan, pStart, pStop = attr(e, "channel"), xmlTime(attr(e, "start")), xmlTime(attr(e, "stop"))
				inProg, gotTitle, title = true, false, ""
			case "title":
				if inProg && !gotTitle {
					title, gotTitle = strings.TrimSpace(text()), true
				}
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "channel":
				chanID = ""
			case "programme":
				seen++
				if pChan != "" && gotTitle {
					if g, ok := HourGap(title, pStart, zone); ok {
						samples[pChan] = append(samples[pChan], g)
					}
					// Fenêtre large (± 3 h de plus) : une source décalée est recalée après coup.
					if pStop > from-3*hour && pStart < to+3*hour && pStop > pStart {
						progs[pChan] = append(progs[pChan], Prog{title, pStart, pStop})
					}
				}
				inProg, pChan = false, ""
			}
		}
	}
	// Décalage de chaque source (un même guide en mélange plusieurs, et certaines se trompent d'une heure).
	bySource := map[string][]int{}
	for id, g := range samples {
		bySource[source[id]] = append(bySource[source[id]], g...)
	}
	shift := map[string]int64{}
	for src, g := range bySource {
		shift[src] = int64(SourceShift(g))
	}
	// Par nom de chaîne : la source qui a le plus de programmes l'emporte (un guide en propose parfois plusieurs).
	out := map[string][]Prog{}
	for id, raw := range progs {
		fix := shift[source[id]] * hour
		var list []Prog
		for _, p := range raw {
			p.Start, p.Stop = p.Start-fix, p.Stop-fix
			if p.Stop > from && p.Start < to {
				list = append(list, p)
			}
		}
		if len(list) == 0 {
			continue
		}
		slices.SortStableFunc(list, func(a, b Prog) int { return int(a.Start - b.Start) })
		keys := names[id]
		if keys == nil {
			keys = map[string]bool{}
		}
		keys[Key(base(id))] = true
		keys["id:"+strings.ToLower(id)] = true
		for k := range keys {
			if k != "" && len(out[k]) < len(list) {
				out[k] = list
			}
		}
	}
	if len(out) == 0 && seen == 0 {
		return nil, errors.New("aucun programme")
	}
	return out, nil
}
