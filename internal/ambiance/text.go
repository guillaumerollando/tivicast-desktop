package ambiance

import (
	"image"
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Les textes dessinés sur l'image (heure, date, crédit, morceau), dans les polices de l'appli (Inter) ; une lettre
// qu'Inter n'a pas (chinois, arabe, thaï…) est prise dans une police du système, comme le fait le téléphone.

// Fonts : où lire les polices Inter (le dossier fonts/ de la fenêtre).
var Fonts fs.FS

const (
	fontRegular = "fonts/Inter-Regular.otf"
	fontBold    = "fonts/Inter-SemiBold.otf"
	fontDisplay = "fonts/InterDisplay-ExtraBold.otf"
)

var (
	fontMu    sync.Mutex
	fontCache = map[string]*sfnt.Font{}
	fallbacks []*sfnt.Font
	fbLoaded  bool
)

func loadFont(name string) *sfnt.Font {
	fontMu.Lock()
	defer fontMu.Unlock()
	if f, ok := fontCache[name]; ok {
		return f
	}
	var f *sfnt.Font
	if Fonts != nil {
		if b, err := fs.ReadFile(Fonts, name); err == nil {
			f, _ = opentype.Parse(b)
		}
	}
	fontCache[name] = f
	return f
}

// systemFonts : polices de secours, de la plus courante à la plus rare.
func systemFonts() []string {
	switch runtime.GOOS {
	case "windows":
		d := filepath.Join(os.Getenv("WINDIR"), "Fonts")
		if os.Getenv("WINDIR") == "" {
			d = `C:\Windows\Fonts`
		}
		var l []string
		for _, n := range []string{"segoeui.ttf", "seguisym.ttf", "arial.ttf", "tahoma.ttf", "msyh.ttc", "msjh.ttc", "YuGothR.ttc", "meiryo.ttc", "malgun.ttf", "Nirmala.ttc", "Nirmala.ttf", "LeelawUI.ttf", "seguiemj.ttf"} {
			l = append(l, filepath.Join(d, n))
		}
		return l
	case "darwin":
		return []string{"/System/Library/Fonts/Helvetica.ttc", "/System/Library/Fonts/Supplemental/Arial Unicode.ttf", "/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/Hiragino Sans GB.ttc", "/System/Library/Fonts/AppleSDGothicNeo.ttc", "/System/Library/Fonts/GeezaPro.ttc",
			"/System/Library/Fonts/Kohinoor.ttc", "/System/Library/Fonts/Supplemental/Thonburi.ttc", "/System/Library/Fonts/Apple Symbols.ttf"}
	}
	l := []string{"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"}
	for _, pat := range []string{"/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf", "/usr/share/fonts/truetype/noto/NotoSansArabic-Regular.ttf",
		"/usr/share/fonts/truetype/noto/NotoNaskhArabic-Regular.ttf", "/usr/share/fonts/truetype/noto/NotoSansDevanagari-Regular.ttf",
		"/usr/share/fonts/truetype/noto/NotoSansThai-Regular.ttf", "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc", "/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/truetype/noto/NotoSansSymbols2-Regular.ttf", "/usr/share/fonts/truetype/freefont/FreeSans.ttf",
		"/usr/share/fonts/TTF/DejaVuSans.ttf", "/usr/share/fonts/dejavu/DejaVuSans.ttf"} {
		l = append(l, pat)
	}
	return l
}

func loadFallbacks() []*sfnt.Font {
	fontMu.Lock()
	defer fontMu.Unlock()
	if fbLoaded {
		return fallbacks
	}
	fbLoaded = true
	for _, p := range systemFonts() {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if strings.HasSuffix(strings.ToLower(p), ".ttc") {
			if c, err := opentype.ParseCollection(b); err == nil {
				if f, err := c.Font(0); err == nil {
					fallbacks = append(fallbacks, f)
				}
			}
		} else if f, err := opentype.Parse(b); err == nil {
			fallbacks = append(fallbacks, f)
		}
	}
	return fallbacks
}

// faceSet : une police et ses secours, à une taille.
type faceSet struct {
	size  float64
	main  *sfnt.Font
	faces map[*sfnt.Font]font.Face
	buf   sfnt.Buffer
}

func newFaceSet(name string, size float64) *faceSet {
	return &faceSet{size: size, main: loadFont(name), faces: map[*sfnt.Font]font.Face{}}
}

func (s *faceSet) face(f *sfnt.Font) font.Face {
	if fc, ok := s.faces[f]; ok {
		return fc
	}
	fc, err := opentype.NewFace(f, &opentype.FaceOptions{Size: s.size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil
	}
	s.faces[f] = fc
	return fc
}

// forRune : la police qui a cette lettre (Inter d'abord).
func (s *faceSet) forRune(r rune) font.Face {
	has := func(f *sfnt.Font) bool {
		if f == nil {
			return false
		}
		i, err := f.GlyphIndex(&s.buf, r)
		return err == nil && i != 0
	}
	if has(s.main) {
		return s.face(s.main)
	}
	if unicode.IsSpace(r) && s.main != nil {
		return s.face(s.main)
	}
	for _, f := range loadFallbacks() {
		if has(f) {
			return s.face(f)
		}
	}
	if s.main != nil {
		return s.face(s.main)
	}
	return nil
}

// sprite : un texte déjà dessiné (masque), prêt à poser sur l'image.
type sprite struct {
	mask    *image.Alpha // le texte
	shadow  *image.Alpha // son ombre floue (nil : pas d'ombre)
	dx, dy  int          // décalage du coin du masque par rapport au point de départ (ligne de base)
	sdx     int          // décalage de l'ombre par rapport au masque
	sdy     int
	advance int
}

// measure : largeur d'un texte (après mise en forme).
func (s *faceSet) measure(text string) int {
	text = visual(text)
	var w fixed.Int26_6
	prev := rune(-1)
	var pf font.Face
	for _, r := range text {
		f := s.forRune(r)
		if f == nil {
			continue
		}
		if pf == f && prev >= 0 {
			w += f.Kern(prev, r)
		}
		a, _ := f.GlyphAdvance(r)
		w += a
		prev, pf = r, f
	}
	return w.Ceil()
}

// render dessine un texte ; blur : rayon de l'ombre (0 : pas d'ombre), sdy : son décalage vers le bas.
func (s *faceSet) render(text string, blur float64, sdy int) *sprite {
	text = visual(text)
	asc := int(s.size * 1.1)
	desc := int(s.size * 0.45)
	w := s.measure(text) + 4
	pad := int(blur*1.5) + 2
	m := image.NewAlpha(image.Rect(0, 0, w+2*pad, asc+desc+2*pad))
	dot := fixed.P(pad, pad+asc)
	prev := rune(-1)
	var pf font.Face
	for _, r := range text {
		f := s.forRune(r)
		if f == nil {
			continue
		}
		if pf == f && prev >= 0 {
			dot.X += f.Kern(prev, r)
		}
		dr, mask, mp, adv, ok := f.Glyph(dot, r)
		if ok {
			for y := dr.Min.Y; y < dr.Max.Y; y++ {
				for x := dr.Min.X; x < dr.Max.X; x++ {
					if !(image.Point{x, y}).In(m.Rect) {
						continue
					}
					_, _, _, a := mask.At(mp.X+x-dr.Min.X, mp.Y+y-dr.Min.Y).RGBA()
					i := m.PixOffset(x, y)
					if v := uint8(a >> 8); v > m.Pix[i] {
						m.Pix[i] = v
					}
				}
			}
		}
		dot.X += adv
		prev, pf = r, f
	}
	sp := &sprite{mask: m, dx: -pad, dy: -(pad + asc), advance: w - 4, sdy: sdy}
	if blur > 0 {
		sp.shadow = blurAlpha(m, blur)
	}
	return sp
}

// blurAlpha : flou proche d'un flou gaussien (trois flous en boîte), comme l'ombre d'un texte sur Android.
func blurAlpha(m *image.Alpha, radius float64) *image.Alpha {
	sigma := radius*0.57735 + 0.5
	r := max(1, int(sigma*0.9))
	w, h := m.Rect.Dx(), m.Rect.Dy()
	a := make([]int32, w*h)
	for i, v := range m.Pix {
		a[i] = int32(v)
	}
	b := make([]int32, w*h)
	for range 3 {
		boxH(a, b, w, h, r)
		boxV(b, a, w, h, r)
	}
	out := image.NewAlpha(m.Rect)
	for i, v := range a {
		out.Pix[i] = uint8(min(255, max(0, v)))
	}
	return out
}

func boxH(src, dst []int32, w, h, r int) {
	n := int32(2*r + 1)
	for y := 0; y < h; y++ {
		row := src[y*w : (y+1)*w]
		var sum int32
		for x := -r; x <= r; x++ {
			if x >= 0 && x < w {
				sum += row[x]
			}
		}
		for x := 0; x < w; x++ {
			dst[y*w+x] = sum / n
			if o := x - r; o >= 0 {
				sum -= row[o]
			}
			if i := x + r + 1; i < w {
				sum += row[i]
			}
		}
	}
}

func boxV(src, dst []int32, w, h, r int) {
	n := int32(2*r + 1)
	for x := 0; x < w; x++ {
		var sum int32
		for y := -r; y <= r; y++ {
			if y >= 0 && y < h {
				sum += src[y*w+x]
			}
		}
		for y := 0; y < h; y++ {
			dst[y*w+x] = sum / n
			if o := y - r; o >= 0 {
				sum -= src[o*w+x]
			}
			if i := y + r + 1; i < h {
				sum += src[i*w+x]
			}
		}
	}
}

// draw pose le texte : (x, y) = début de la ligne de base ; c : sa couleur ; sc : celle de l'ombre ; alpha : 0 à 1.
func (sp *sprite) draw(dst *image.RGBA, x, y int, c, sc color.NRGBA, alpha float64) {
	if sp.shadow != nil {
		blend(dst, sp.shadow, x+sp.dx+sp.sdx, y+sp.dy+sp.sdy, sc, alpha)
	}
	blend(dst, sp.mask, x+sp.dx, y+sp.dy, c, alpha)
}

// blend : une couleur posée à travers un masque.
func blend(dst *image.RGBA, m *image.Alpha, ox, oy int, c color.NRGBA, alpha float64) {
	ca := int32(float64(c.A) * alpha)
	if ca <= 0 {
		return
	}
	b := dst.Rect
	for y := 0; y < m.Rect.Dy(); y++ {
		dy := oy + y
		if dy < b.Min.Y || dy >= b.Max.Y {
			continue
		}
		row := m.Pix[y*m.Stride : y*m.Stride+m.Rect.Dx()]
		for x, v := range row {
			if v == 0 {
				continue
			}
			dx := ox + x
			if dx < b.Min.X || dx >= b.Max.X {
				continue
			}
			a := int32(v) * ca / 255
			i := dst.PixOffset(dx, dy)
			p := dst.Pix[i : i+3 : i+3]
			p[0] = uint8((int32(p[0])*(255-a) + int32(c.R)*a) / 255)
			p[1] = uint8((int32(p[1])*(255-a) + int32(c.G)*a) / 255)
			p[2] = uint8((int32(p[2])*(255-a) + int32(c.B)*a) / 255)
		}
	}
}

// ---------------------------------------------------------------- écriture de droite à gauche (arabe)

// arabic : formes isolée, finale, initiale, médiane (0 : n'existe pas : la lettre ne se lie pas à la suivante).
var arabic = map[rune][4]rune{
	0x0621: {0xFE80, 0, 0, 0}, 0x0622: {0xFE81, 0xFE82, 0, 0}, 0x0623: {0xFE83, 0xFE84, 0, 0}, 0x0624: {0xFE85, 0xFE86, 0, 0},
	0x0625: {0xFE87, 0xFE88, 0, 0}, 0x0626: {0xFE89, 0xFE8A, 0xFE8B, 0xFE8C}, 0x0627: {0xFE8D, 0xFE8E, 0, 0},
	0x0628: {0xFE8F, 0xFE90, 0xFE91, 0xFE92}, 0x0629: {0xFE93, 0xFE94, 0, 0}, 0x062A: {0xFE95, 0xFE96, 0xFE97, 0xFE98},
	0x062B: {0xFE99, 0xFE9A, 0xFE9B, 0xFE9C}, 0x062C: {0xFE9D, 0xFE9E, 0xFE9F, 0xFEA0}, 0x062D: {0xFEA1, 0xFEA2, 0xFEA3, 0xFEA4},
	0x062E: {0xFEA5, 0xFEA6, 0xFEA7, 0xFEA8}, 0x062F: {0xFEA9, 0xFEAA, 0, 0}, 0x0630: {0xFEAB, 0xFEAC, 0, 0},
	0x0631: {0xFEAD, 0xFEAE, 0, 0}, 0x0632: {0xFEAF, 0xFEB0, 0, 0}, 0x0633: {0xFEB1, 0xFEB2, 0xFEB3, 0xFEB4},
	0x0634: {0xFEB5, 0xFEB6, 0xFEB7, 0xFEB8}, 0x0635: {0xFEB9, 0xFEBA, 0xFEBB, 0xFEBC}, 0x0636: {0xFEBD, 0xFEBE, 0xFEBF, 0xFEC0},
	0x0637: {0xFEC1, 0xFEC2, 0xFEC3, 0xFEC4}, 0x0638: {0xFEC5, 0xFEC6, 0xFEC7, 0xFEC8}, 0x0639: {0xFEC9, 0xFECA, 0xFECB, 0xFECC},
	0x063A: {0xFECD, 0xFECE, 0xFECF, 0xFED0}, 0x0641: {0xFED1, 0xFED2, 0xFED3, 0xFED4}, 0x0642: {0xFED5, 0xFED6, 0xFED7, 0xFED8},
	0x0643: {0xFED9, 0xFEDA, 0xFEDB, 0xFEDC}, 0x0644: {0xFEDD, 0xFEDE, 0xFEDF, 0xFEE0}, 0x0645: {0xFEE1, 0xFEE2, 0xFEE3, 0xFEE4},
	0x0646: {0xFEE5, 0xFEE6, 0xFEE7, 0xFEE8}, 0x0647: {0xFEE9, 0xFEEA, 0xFEEB, 0xFEEC}, 0x0648: {0xFEED, 0xFEEE, 0, 0},
	0x0649: {0xFEEF, 0xFEF0, 0, 0}, 0x064A: {0xFEF1, 0xFEF2, 0xFEF3, 0xFEF4},
}

// lamAlef : ligatures obligatoires lam + alef (isolée, finale).
var lamAlef = map[rune][2]rune{0x0622: {0xFEF5, 0xFEF6}, 0x0623: {0xFEF7, 0xFEF8}, 0x0625: {0xFEF9, 0xFEFA}, 0x0627: {0xFEFB, 0xFEFC}}

func isRTL(r rune) bool { return r >= 0x0590 && r <= 0x08FF || r >= 0xFB1D && r <= 0xFEFC }

// visual : le texte dans l'ordre où on le dessine, de gauche à droite. Sans écriture de droite à gauche, tel quel ;
// sinon les lettres arabes prennent leur forme liée, et les morceaux de droite à gauche sont retournés.
func visual(s string) string {
	rtl := false
	for _, r := range s {
		if isRTL(r) {
			rtl = true
			break
		}
	}
	if !rtl {
		return s
	}
	in := []rune(s)
	shaped := make([]rune, 0, len(in))
	joinsNext := func(r rune) bool { f, ok := arabic[r]; return ok && f[2] != 0 }
	for i := 0; i < len(in); i++ {
		r := in[i]
		forms, ok := arabic[r]
		if !ok {
			shaped = append(shaped, r)
			continue
		}
		prev := i > 0 && joinsNext(in[i-1])
		if r == 0x0644 && i+1 < len(in) {
			if la, ok := lamAlef[in[i+1]]; ok {
				if prev {
					shaped = append(shaped, la[1])
				} else {
					shaped = append(shaped, la[0])
				}
				i++
				continue
			}
		}
		nextArabic := false
		if i+1 < len(in) {
			_, nextArabic = arabic[in[i+1]]
		}
		next := forms[2] != 0 && nextArabic
		switch {
		case prev && next:
			shaped = append(shaped, forms[3])
		case prev && forms[1] != 0:
			shaped = append(shaped, forms[1])
		case next:
			shaped = append(shaped, forms[2])
		default:
			shaped = append(shaped, forms[0])
		}
	}
	// Ordre : le texte va de droite à gauche ; les nombres et les mots latins gardent leur sens.
	type run struct {
		r   []rune
		rtl bool
	}
	var runs []run
	for _, r := range shaped {
		dir := isRTL(r)
		neutral := unicode.IsSpace(r) || unicode.IsPunct(r)
		if len(runs) > 0 && (neutral || runs[len(runs)-1].rtl == dir) {
			runs[len(runs)-1].r = append(runs[len(runs)-1].r, r)
			continue
		}
		runs = append(runs, run{[]rune{r}, dir})
	}
	var out []rune
	for i := len(runs) - 1; i >= 0; i-- {
		rr := runs[i].r
		if runs[i].rtl {
			for j := len(rr) - 1; j >= 0; j-- {
				out = append(out, rr[j])
			}
		} else {
			out = append(out, rr...)
		}
	}
	return string(out)
}
