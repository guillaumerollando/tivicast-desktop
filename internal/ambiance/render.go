package ambiance

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
)

// Le dessin de chaque image de la vidéo (1920 × 1080, 25 fois par seconde) : la photo en plein écran avec un zoom très
// lent (de 100 à 108 % pendant sa durée), le fondu lent (1,8 s) depuis la précédente, puis par-dessus l'heure, la date,
// le morceau qui passe et le crédit de la photo. Les mêmes mesures que le téléphone (SlideStream et Ambiance.overlay).

const (
	W       = 1920
	H       = 1080
	maxZoom = 1.08
	fadeMs  = 1800
)

// picture : une photo prête à dessiner, déjà réduite à la taille « plein écran au zoom le plus fort ».
type picture struct {
	img    *image.RGBA
	credit string
	at     time.Time
}

// prepare réduit une photo une fois pour toutes (lissage de qualité) : chaque image n'a plus qu'un très léger
// rétrécissement à faire.
func prepare(src image.Image) *image.RGBA {
	b := src.Bounds()
	k := max(float64(W)/float64(b.Dx()), float64(H)/float64(b.Dy())) * maxZoom
	w, h := int(math.Ceil(float64(b.Dx())*k)), int(math.Ceil(float64(b.Dy())*k))
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(out, out.Rect, src, b, xdraw.Src, nil)
	for i := 3; i < len(out.Pix); i += 4 {
		out.Pix[i] = 255
	}
	return out
}

// sample pose la photo p, réduite de s (≤ 1), centrée, sur les lignes [y0, y1) de dst ; alpha (0 à 256) : fondu.
func sample(dst *image.RGBA, p *image.RGBA, s float64, alpha int32, y0, y1 int) {
	pw, ph := p.Rect.Dx(), p.Rect.Dy()
	inv := 1 / s
	// Coordonnées dans la photo, en virgule fixe 16.16 (centre des points).
	step := int64(inv * 65536)
	x0 := int64(((0.5-W/2.0)*inv + float64(pw)/2 - 0.5) * 65536)
	for y := y0; y < y1; y++ {
		fy := (float64(y)+0.5-H/2.0)*inv + float64(ph)/2 - 0.5
		iy := int(math.Floor(fy))
		wy := int32((fy - float64(iy)) * 256)
		iy0, iy1 := min(max(iy, 0), ph-1), min(max(iy+1, 0), ph-1)
		r0 := p.Pix[iy0*p.Stride:]
		r1 := p.Pix[iy1*p.Stride:]
		d := dst.Pix[y*dst.Stride : y*dst.Stride+W*4]
		fx := x0
		for x := 0; x < W; x++ {
			ix := int(fx >> 16)
			wx := int32(fx>>8) & 255
			ix0, ix1 := min(max(ix, 0), pw-1), min(max(ix+1, 0), pw-1)
			a, b := ix0*4, ix1*4
			for c := 0; c < 3; c++ {
				top := int32(r0[a+c])*(256-wx) + int32(r0[b+c])*wx
				bot := int32(r1[a+c])*(256-wx) + int32(r1[b+c])*wx
				v := (top*(256-wy) + bot*wy) >> 16
				if alpha >= 256 {
					d[x*4+c] = uint8(v)
				} else {
					d[x*4+c] = uint8((int32(d[x*4+c])*(256-alpha) + v*alpha) >> 8)
				}
			}
			d[x*4+3] = 255
			fx += step
		}
	}
}

// parallel découpe le travail par bandes de lignes sur plusieurs cœurs (au plus 6 : FFmpeg en garde pour lui).
func parallel(h int, f func(y0, y1 int)) {
	n := min(6, max(1, runtime.NumCPU()/2))
	if n == 1 {
		f(0, h)
		return
	}
	var wg sync.WaitGroup
	for i := range n {
		y0, y1 := h*i/n, h*(i+1)/n
		wg.Go(func() { f(y0, y1) })
	}
	wg.Wait()
}

// zoomAt : le zoom d'une photo arrivée il y a age, montrée pendant slide (de 1 à 1,08 ; ramené à la photo réduite).
func zoomAt(age, slide time.Duration) float64 {
	t := min(1, max(0, float64(age)/float64(slide+fadeMs*time.Millisecond)))
	return (1 + (maxZoom-1)*t) / maxZoom
}

// ease : fondu doux (accélère puis ralentit).
func ease(t float64) float64 { return t * t * (3 - 2*t) }

// drawPhotos dessine la photo du moment (et la précédente pendant le fondu).
func drawPhotos(dst *image.RGBA, prev, cur *picture, now time.Time, slide time.Duration) {
	t := 1.0
	if cur != nil {
		t = min(1, max(0, float64(now.Sub(cur.at))/float64(fadeMs*time.Millisecond)))
	}
	e := int32(ease(t) * 256)
	parallel(H, func(y0, y1 int) {
		if prev != nil && t < 1 {
			sample(dst, prev.img, zoomAt(now.Sub(prev.at), slide), 256, y0, y1)
		} else if cur == nil || t < 1 {
			fill(dst, y0, y1, color.RGBA{0, 0, 0, 255})
		}
		if cur != nil {
			sample(dst, cur.img, zoomAt(now.Sub(cur.at), slide), e, y0, y1)
		}
	})
}

func fill(dst *image.RGBA, y0, y1 int, c color.RGBA) {
	for y := y0; y < y1; y++ {
		row := dst.Pix[y*dst.Stride : y*dst.Stride+dst.Rect.Dx()*4]
		for x := 0; x < len(row); x += 4 {
			row[x], row[x+1], row[x+2], row[x+3] = c.R, c.G, c.B, c.A
		}
	}
}

// ---------------------------------------------------------------- calque : heure, date, morceau, crédit

// Clock : comment écrire l'heure et la date dans la langue choisie (internal/lang : ambiance.clock*).
type Clock struct {
	Time   string   // « HH:mm », « h:mm a »…
	AmPm   []string // matin, après-midi
	Days   []string // dimanche d'abord
	Months []string
}

// format : l'heure, puis la date (« Lundi 21 décembre » : même forme que le téléphone, EEEE d MMMM).
func (c Clock) format(t time.Time) (string, string) {
	p := c.Time
	if p == "" {
		p = "HH:mm"
	}
	var b strings.Builder
	for i := 0; i < len(p); {
		j := i
		for j < len(p) && p[j] == p[i] {
			j++
		}
		tok := p[i:j]
		switch tok[0] {
		case 'H':
			b.WriteString(pad(t.Hour(), len(tok)))
		case 'h':
			h := t.Hour() % 12
			if h == 0 {
				h = 12
			}
			b.WriteString(pad(h, len(tok)))
		case 'K':
			b.WriteString(pad(t.Hour()%12, len(tok)))
		case 'm':
			b.WriteString(pad(t.Minute(), 2))
		case 'a', 'B', 'b':
			if len(c.AmPm) == 2 {
				b.WriteString(c.AmPm[t.Hour()/12])
			}
		case '\'':
			k := strings.IndexByte(p[i+1:], '\'')
			if k < 0 {
				k = len(p) - i - 1
			}
			b.WriteString(p[i+1 : i+1+k])
			j = min(len(p), i+k+2)
		default:
			b.WriteString(tok)
		}
		i = j
	}
	day, month := "", ""
	if len(c.Days) == 7 {
		day = c.Days[int(t.Weekday())]
	}
	if len(c.Months) == 12 {
		month = c.Months[int(t.Month())-1]
	}
	date := strings.TrimSpace(day + " " + itoa(t.Day()) + " " + month)
	if r := []rune(date); len(r) > 0 {
		date = strings.ToUpper(string(r[:1])) + string(r[1:])
	}
	return strings.TrimSpace(b.String()), date
}

func itoa(n int) string { return pad(n, 1) }

func pad(n, w int) string {
	s := ""
	for n > 0 || s == "" {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	for len(s) < w {
		s = "0" + s
	}
	return s
}

// overlay : ce qui est dessiné par-dessus chaque image. Les textes sont dessinés une fois et gardés.
type overlay struct {
	clock     Clock
	time      *faceSet
	date      *faceSet
	small     *faceSet
	songTitle *faceSet
	songArt   *faceSet
	note      *faceSet
	cache     map[string]*sprite
	order     []string
	shade     [H]int32 // assombrissement du bas, par ligne (0 à 256)

	accent              uint32 // couleur de la note (celle de l'ambiance)
	shownSong, prevSong string
	songAt              time.Time
}

func newOverlay(c Clock) *overlay {
	o := &overlay{clock: c, cache: map[string]*sprite{},
		time: newFaceSet(fontDisplay, 120), date: newFaceSet(fontRegular, 40), small: newFaceSet(fontRegular, 18),
		songTitle: newFaceSet(fontBold, 30), songArt: newFaceSet(fontRegular, 23), note: newFaceSet(fontRegular, 30)}
	// Dégradé du bas : transparent à 62 % de la hauteur, 60 % de noir en bas (0x99).
	for y := range H {
		f := (float64(y) - H*0.62) / (H * 0.38)
		if f > 0 {
			o.shade[y] = int32(min(1, f) * 0x99)
		}
	}
	return o
}

func (o *overlay) sprite(fs *faceSet, kind, text string, blur float64, dy int) *sprite {
	k := kind + "\x00" + text
	if s, ok := o.cache[k]; ok {
		return s
	}
	s := fs.render(text, blur, dy)
	o.cache[k] = s
	if o.order = append(o.order, k); len(o.order) > 64 {
		delete(o.cache, o.order[0])
		o.order = o.order[1:]
	}
	return s
}

// shadeBottom assombrit le bas de l'image, sous les textes.
func (o *overlay) shadeBottom(dst *image.RGBA) {
	parallel(H, func(y0, y1 int) {
		for y := max(y0, H*62/100); y < y1; y++ {
			k := 255 - o.shade[y]
			row := dst.Pix[y*dst.Stride : y*dst.Stride+W*4]
			for x := 0; x < len(row); x += 4 {
				row[x] = uint8(int32(row[x]) * k / 255)
				row[x+1] = uint8(int32(row[x+1]) * k / 255)
				row[x+2] = uint8(int32(row[x+2]) * k / 255)
			}
		}
	})
}

var (
	white    = color.NRGBA{255, 255, 255, 255}
	shadow66 = color.NRGBA{0, 0, 0, 0x66}
	shadow88 = color.NRGBA{0, 0, 0, 0x88}
)

// argb : une couleur 0xAARRGGBB.
func argb(c uint32) color.NRGBA {
	return color.NRGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), uint8(c >> 24)}
}

func easeOut(t float64) float64 { return 1 - (1-t)*(1-t)*(1-t) }

// draw : heure et date en bas à gauche, morceau en bas à droite (il glisse en changeant), crédit en tout petit.
func (o *overlay) draw(dst *image.RGBA, now time.Time, showClock bool, credit, song string) {
	if showClock || credit != "" || song != "" || o.prevSong != "" {
		o.shadeBottom(dst)
	}
	if showClock {
		t, d := o.clock.format(now)
		o.sprite(o.time, "t", t, 18, 3).draw(dst, 96, H-150, white, shadow66, 1)
		o.sprite(o.date, "d", d, 12, 2).draw(dst, 100, H-92, color.NRGBA{255, 255, 255, 0xE6}, shadow66, 1)
	}
	// Changement de morceau : l'ancien titre glisse vers le bas en s'effaçant, le nouveau monte en apparaissant (0,7 s,
	// ralenti en fin de course), et la note bat une fois.
	if song != o.shownSong {
		o.prevSong, o.shownSong, o.songAt = o.shownSong, song, now
	}
	age := float64(now.Sub(o.songAt).Milliseconds())
	tIn, tOut := min(1, max(0, age/700)), min(1, max(0, age/450))
	if tOut < 1 && o.prevSong != "" {
		o.drawSong(dst, o.prevSong, 1-tOut, 18*easeOut(tOut), 1)
	} else if tOut >= 1 {
		o.prevSong = ""
	}
	if o.shownSong != "" {
		beat := 1.0
		if tIn < 1 {
			beat = 1 + 0.35*math.Sin(math.Pi*tIn)
		}
		o.drawSong(dst, o.shownSong, easeOut(tIn), -26*(1-easeOut(tIn)), beat)
	}
	if credit != "" {
		sp := o.sprite(o.small, "c", credit, 6, 1)
		sp.draw(dst, W-40-sp.advance, H-28, color.NRGBA{255, 255, 255, 0x73}, shadow66, 1)
	}
}

func cutText(t string, n int) string {
	r := []rune(t)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return t
}

// drawSong : « Artiste - Titre » sur deux lignes (titre blanc, artiste plus pâle), une note à la couleur de l'appli.
func (o *overlay) drawSong(dst *image.RGBA, s string, a, dy, noteK float64) {
	title, artist := s, ""
	if i := strings.Index(s, " - "); i >= 0 {
		artist, title = strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+3:])
	}
	right := W - 40
	yTitle := H - 62
	if artist != "" {
		yTitle = H - 92
	}
	yTitle -= int(dy)
	t := o.sprite(o.songTitle, "s", cutText(title, 48), 10, 2)
	t.draw(dst, right-t.advance, yTitle, color.NRGBA{255, 255, 255, 0xF2}, shadow88, a)
	size := math.Round(30 * noteK)
	n := o.sprite(newNoteFace(o, size), "n"+itoa(int(size)), "♪", 10, 2)
	ac := argb(o.accent)
	n.draw(dst, right-t.advance-14-n.advance, yTitle, ac, shadow88, a)
	if artist != "" {
		ar := o.sprite(o.songArt, "a", cutText(artist, 56), 8, 1)
		ar.draw(dst, right-ar.advance, H-60-int(dy), color.NRGBA{255, 255, 255, 0xB3}, shadow88, a)
	}
}

// newNoteFace : la note grossit un instant quand le morceau change ; une police par taille.
func newNoteFace(o *overlay, size float64) *faceSet {
	if size == 30 {
		return o.note
	}
	return newFaceSet(fontRegular, size)
}
