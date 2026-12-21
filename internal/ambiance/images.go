package ambiance

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
)

// Les photos de l'ambiance : tirées au hasard, sans répétition tant qu'il en reste. « Aléatoire » pioche à chaque photo
// dans un thème au hasard. Une photo trop proche d'une déjà montrée (le même tableau en deux fichiers) est passée, et une
// texture trop unie aussi.

var (
	htmlTag       = regexp.MustCompile(`<[^>]+>`)
	spaces        = regexp.MustCompile(`\s+`)
	wikidataCodes = regexp.MustCompile(`\s*(label|title)\s+QS:.*$`)
	notPhoto      = regexp.MustCompile(`map|carte|diagram|panorama|pano|chart|comparison|size`)
	notArt        = regexp.MustCompile(`(?i)coin|münze|monnaie|obverse|reverse|stater|dinar|aureus|solidus|mouton|ducat|florin|denier|gulden|medal|médaille|\bmap\b|carte|atlas|karte`)
)

// skip : écartées à la main (Guillaume) : la Lune trop petite au-dessus d'éoliennes ou de bureaux.
var skip = []string{"Windpark Gollenberg", "Super moon over City of London"}

// keep : ce qu'on garde d'un thème (tout doit remplir un écran 16/9 et rester net sur une grande télé).
func keep(theme, title string, w, h int) bool {
	l := strings.ToLower(title)
	if w <= 0 || h <= 0 {
		return false
	}
	for _, s := range skip {
		if strings.Contains(title, s) {
			return false
		}
	}
	fw, fh := float64(w), float64(h)
	jpeg := strings.HasSuffix(l, ".jpg") || strings.HasSuffix(l, ".jpeg")
	switch theme {
	case "TEXTURES": // ambientCG : seule la photo de la matière, très grande, recadrée
		return strings.HasSuffix(l, " color.png") && min(w, h) >= 2000
	case "MUSEUM": // œuvres : horizontales et grandes, pas de monnaies ni de cartes
		return jpeg && w >= 2400 && fw >= fh*1.4 && fw <= fh*2.1 && !notArt.MatchString(title)
	}
	return jpeg && w >= 2400 && fw >= fh*1.4 && fw <= fh*2.2 && !notPhoto.MatchString(l)
}

// commons : les demandes à Wikimedia Commons.
type commons struct {
	ua     string
	client *http.Client
	cache  string // dossier des listes de fichiers (une semaine)
}

func (c *commons) api(ctx context.Context, params string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var o map[string]any
	err := getJSON(ctx, c.client, c.ua, "https://commons.wikimedia.org/w/api.php?format=json&"+params, &o)
	return o, err
}

func obj(m any, k string) map[string]any {
	if o, ok := m.(map[string]any); ok {
		v, _ := o[k].(map[string]any)
		return v
	}
	return nil
}

func num(m map[string]any, k string) int {
	f, _ := m[k].(float64)
	return int(f)
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func (c *commons) subcats(ctx context.Context, cat string) []string {
	o, err := c.api(ctx, "action=query&list=categorymembers&cmtype=subcat&cmlimit=500&cmtitle="+url.QueryEscape("Category:"+cat))
	if err != nil {
		return nil
	}
	list, _ := obj(o, "query")["categorymembers"].([]any)
	var out []string
	for _, x := range list {
		if m, ok := x.(map[string]any); ok {
			out = append(out, strings.TrimPrefix(str(m, "title"), "Category:"))
		}
	}
	return out
}

// files : les fichiers d'une catégorie qui conviennent au thème, d'après leur taille (sans les télécharger).
func (c *commons) files(ctx context.Context, cat, theme string) []string {
	var out []string
	cont := ""
	for {
		o, err := c.api(ctx, "action=query&generator=categorymembers&gcmtype=file&gcmlimit=50&prop=imageinfo&iiprop=size&gcmtitle="+
			url.QueryEscape("Category:"+cat)+cont)
		if err != nil {
			break
		}
		for _, p := range obj(obj(o, "query"), "pages") {
			pg, _ := p.(map[string]any)
			infos, _ := pg["imageinfo"].([]any)
			if len(infos) == 0 {
				continue
			}
			ii, _ := infos[0].(map[string]any)
			if t := str(pg, "title"); keep(theme, t, num(ii, "width"), num(ii, "height")) {
				out = append(out, t)
			}
		}
		cont = ""
		if m := obj(o, "continue"); m != nil {
			for k, v := range m {
				if s, ok := v.(string); ok {
					cont += "&" + k + "=" + url.QueryEscape(s)
				}
			}
		}
		if cont == "" || len(out) >= 800 || ctx.Err() != nil {
			break
		}
		time.Sleep(120 * time.Millisecond)
	}
	return out
}

// titles : les fichiers d'un thème, gardés une semaine en cache.
func (c *commons) titles(ctx context.Context, th Theme) []string {
	cache := filepath.Join(c.cache, "v2-"+th.ID+".txt")
	if fi, err := os.Stat(cache); err == nil && time.Since(fi.ModTime()) < 7*24*time.Hour {
		if b, err := os.ReadFile(cache); err == nil {
			var l []string
			for _, s := range strings.Split(string(b), "\n") {
				if strings.TrimSpace(s) != "" {
					l = append(l, s)
				}
			}
			if len(l) > 0 {
				return l
			}
		}
	}
	seen := map[string]bool{}
	var all []string
	for _, cat := range strings.Split(th.Category, "|") {
		list := []string{cat}
		if root, ok := strings.CutSuffix(cat, "/*"); ok {
			list = append([]string{root}, c.subcats(ctx, root)...)
		}
		var got []string
		for _, x := range list {
			time.Sleep(120 * time.Millisecond)
			got = append(got, c.files(ctx, x, th.ID)...)
		}
		if th.ID == "TEXTURES" { // autant de chaque matière (le bois, très fourni, prendrait toute la place)
			rand.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
			got = got[:min(12, len(got))]
		}
		for _, t := range got {
			if !seen[t] {
				seen[t] = true
				all = append(all, t)
			}
		}
	}
	if len(all) > 0 {
		_ = os.MkdirAll(c.cache, 0o700)
		_ = os.WriteFile(cache, []byte(strings.Join(all, "\n")), 0o600)
	}
	return all
}

func clean1(s string) string {
	return strings.TrimSpace(spaces.ReplaceAllString(htmlTag.ReplaceAllString(s, " "), " "))
}

// photo : une image de Commons en 1920 px de large, avec son crédit (et le titre de l'œuvre pour l'art).
func (c *commons) photo(ctx context.Context, title, theme string) (image.Image, string, error) {
	o, err := c.api(ctx, "action=query&prop=imageinfo&iiprop=url|size|extmetadata&iiurlwidth=1920&titles="+url.QueryEscape(title))
	if err != nil {
		return nil, "", err
	}
	var info map[string]any
	for _, p := range obj(obj(o, "query"), "pages") {
		pg, _ := p.(map[string]any)
		if l, _ := pg["imageinfo"].([]any); len(l) > 0 {
			info, _ = l[0].(map[string]any)
		}
	}
	if info == nil || !keep(theme, title, num(info, "width"), num(info, "height")) {
		return nil, "", errors.New("image écartée")
	}
	thumb := str(info, "thumburl")
	if thumb == "" {
		return nil, "", errors.New("pas de miniature")
	}
	meta, _ := info["extmetadata"].(map[string]any)
	field := func(k string) string {
		if m, ok := meta[k].(map[string]any); ok {
			if s, ok := m["value"].(string); ok {
				return clean1(s)
			}
		}
		return ""
	}
	artist := cut(field("Artist"), 60)
	license := field("LicenseShortName")
	work := ""
	if theme == "MUSEUM" { // titre de l'œuvre, sans les codes Wikidata qui le suivent parfois
		work = cut(strings.TrimSpace(wikidataCodes.ReplaceAllString(field("ObjectName"), "")), 70)
	}
	ctx2, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx2, http.MethodGet, thumb, nil)
	if err != nil {
		return nil, "", err
	}
	q.Header.Set("User-Agent", c.ua)
	res, err := c.client.Do(q)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", errors.New(res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, "", err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, "", err
	}
	var parts []string
	for _, s := range []string{work, artist, license, "Wikimedia Commons"} {
		if strings.TrimSpace(s) != "" {
			parts = append(parts, s)
		}
	}
	return img, strings.Join(parts, " · "), nil
}

// ---------------------------------------------------------------- la suite des photos

type images struct {
	theme  string
	c      *commons
	mine   func(context.Context) []string // fichiers de « Mes photos »
	queues map[string][]string
	shown  [][]byte
	bag    []string
	last   string
}

func newImages(theme string, c *commons, mine func(context.Context) []string) *images {
	return &images{theme: theme, c: c, mine: mine, queues: map[string][]string{}}
}

func shuffled(l []string) []string {
	out := append([]string(nil), l...)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// nextMixed : « Aléatoire » : les thèmes passent chacun une fois par tour, dans un ordre mélangé (pas deux fois de suite).
func (im *images) nextMixed() string {
	if len(im.bag) == 0 {
		order := shuffled(mixed)
		if order[0] == im.last && len(order) > 1 {
			order = append(order[1:], order[0])
		}
		im.bag = order
	}
	th := im.bag[0]
	im.bag = im.bag[1:]
	im.last = th
	return th
}

// next : la photo suivante (déjà décodée) et son crédit ; nil si rien ne vient.
func (im *images) next(ctx context.Context) (image.Image, string) {
	if im.theme == "MINE" {
		for range 3 {
			q := im.queues["MINE"]
			if len(q) == 0 {
				q = shuffled(im.mine(ctx))
				if len(q) == 0 {
					return nil, ""
				}
			}
			path := q[0]
			im.queues["MINE"] = q[1:]
			if img := decodeFile(path); img != nil {
				return img, ""
			}
		}
		return nil, ""
	}
	for range 8 {
		if ctx.Err() != nil {
			return nil, ""
		}
		th := im.theme
		if th == "MIX" {
			th = im.nextMixed()
		}
		t, ok := themeByID(th)
		if !ok || t.Category == "" {
			return nil, ""
		}
		q := im.queues[th]
		if len(q) == 0 {
			q = shuffled(im.c.titles(ctx, t))
		}
		if len(q) == 0 {
			continue
		}
		title := q[0]
		im.queues[th] = q[1:]
		img, credit, err := im.c.photo(ctx, title, th)
		if err != nil {
			continue
		}
		sig := signature(img)
		dup := false
		for _, s := range im.shown {
			if similar(s, sig) {
				dup = true
				break
			}
		}
		if dup || th == "TEXTURES" && detail(img) < 1 {
			continue
		}
		if im.shown = append(im.shown, sig); len(im.shown) > 300 {
			im.shown = im.shown[1:]
		}
		return img, credit
	}
	return nil, ""
}

func decodeFile(path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, _, err := image.Decode(io.LimitReader(f, 256<<20))
	if err != nil {
		return nil
	}
	return img
}

func scaled(img image.Image, w, h int) *image.RGBA {
	s := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.ApproxBiLinear.Scale(s, s.Rect, img, img.Bounds(), xdraw.Src, nil)
	return s
}

func lum(p []uint8) int { return (int(p[0])*3 + int(p[1])*6 + int(p[2])) / 10 }

// signature : empreinte d'une image (16 × 9 niveaux de gris) : deux fichiers du même tableau se ressemblent à
// quelques points près.
func signature(img image.Image) []byte {
	s := scaled(img, 16, 9)
	out := make([]byte, 144)
	for i := range out {
		out[i] = byte(lum(s.Pix[i*4:]))
	}
	return out
}

func similar(a, b []byte) bool {
	d := 0
	for i := range a {
		x := int(a[i]) - int(b[i])
		if x < 0 {
			x = -x
		}
		d += x
	}
	return d/len(a) < 10
}

// detail : écart moyen entre points voisins (en 192 × 108) : sous 1, c'est un aplat (peinture unie, enduit blanc…).
func detail(img image.Image) float64 {
	w, h := 192, 108
	s := scaled(img, w, h)
	l := func(x, y int) int { return lum(s.Pix[s.PixOffset(x, y):]) }
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	sum := 0
	for y := 0; y < h-1; y++ {
		for x := 0; x < w-1; x++ {
			v := l(x, y)
			sum += abs(v-l(x+1, y)) + abs(v-l(x, y+1))
		}
	}
	return float64(sum) / float64((w-1)*(h-1)*2)
}
