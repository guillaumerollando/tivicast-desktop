package ambiance

import (
	"image"
	"image/draw"
	"math"
	"sync"

	"golang.org/x/image/vector"
)

// Un petit outil de dessin pour les visualiseurs (ce que fait le canevas d'Android sur le téléphone) : formes pleines
// ou en traits arrondis, lissées, en couleur unie ou en dégradé, dans les coordonnées de la maquette de chaque scène
// (mises à l'échelle de l'image).

type rgba struct{ R, G, B, A float64 } // composantes de 0 à 255

func col(c uint32) rgba {
	return rgba{float64(c >> 16 & 255), float64(c >> 8 & 255), float64(c & 255), float64(c >> 24)}
}

func rgbc(r, g, b float64) rgba { return rgba{r, g, b, 255} }

func rgbac(r, g, b, a float64) rgba { return rgba{r, g, b, clampf(a, 0, 255)} }

func (c rgba) withA(a float64) rgba { c.A = clampf(math.Trunc(a), 0, 255); return c }

func (c rgba) scale(k float64) rgba {
	return rgba{clampf(c.R*k, 0, 255), clampf(c.G*k, 0, 255), clampf(c.B*k, 0, 255), c.A}
}

func mixc(a, b rgba, t float64) rgba {
	return rgba{a.R*(1-t) + b.R*t, a.G*(1-t) + b.G*t, a.B*(1-t) + b.B*t, 255}
}

func clampf(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// hsv : comme Color.HSVToColor d'Android (h en degrés, s et v de 0 à 1).
func hsv(h, s, v float64) rgba {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 60
	i := math.Floor(h)
	f := h - i
	p, q, t := v*(1-s), v*(1-s*f), v*(1-s*(1-f))
	var r, g, b float64
	switch int(i) {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	default:
		r, g, b = v, p, q
	}
	return rgba{r * 255, g * 255, b * 255, 255}
}

func hueOf(c rgba) float64 {
	r, g, b := c.R/255, c.G/255, c.B/255
	mx, mn := max(r, max(g, b)), min(r, min(g, b))
	d := mx - mn
	if d == 0 {
		return 0
	}
	var h float64
	switch mx {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return math.Mod(h*60+360, 360)
}

// gradient : dégradé linéaire (x0,y0 → x1,y1) ou radial (centre x0,y0, rayon r), dans les coordonnées de la scène.
type gradient struct {
	radial         bool
	x0, y0, x1, y1 float64
	r              float64
	lut            [512]rgba
}

func newGradient(stops []float64, cols []rgba) *gradient {
	g := &gradient{}
	if stops == nil {
		stops = make([]float64, len(cols))
		for i := range cols {
			stops[i] = float64(i) / float64(max(1, len(cols)-1))
		}
	}
	for i := range g.lut {
		t := float64(i) / float64(len(g.lut)-1)
		k := 0
		for k < len(stops)-1 && t > stops[k+1] {
			k++
		}
		if t <= stops[0] {
			g.lut[i] = cols[0]
			continue
		}
		if k >= len(stops)-1 {
			g.lut[i] = cols[len(cols)-1]
			continue
		}
		f := (t - stops[k]) / max(1e-9, stops[k+1]-stops[k])
		a, b := cols[k], cols[k+1]
		g.lut[i] = rgba{a.R + (b.R-a.R)*f, a.G + (b.G-a.G)*f, a.B + (b.B-a.B)*f, a.A + (b.A-a.A)*f}
	}
	return g
}

func linear(x0, y0, x1, y1 float64, stops []float64, cols ...rgba) *gradient {
	g := newGradient(stops, cols)
	g.x0, g.y0, g.x1, g.y1 = x0, y0, x1, y1
	return g
}

func radial(x, y, r float64, stops []float64, cols ...rgba) *gradient {
	g := newGradient(stops, cols)
	g.radial, g.x0, g.y0, g.r = true, x, y, max(r, 1e-6)
	return g
}

// paint : une couleur unie, ou un dégradé.
type paint struct {
	c rgba
	g *gradient
}

func solid(c rgba) paint { return paint{c: c} }

// canvas dessine dans img ; un point de la scène (x, y) tombe en (x·s + ox, y·s + oy).
type canvas struct {
	img    *image.RGBA
	s      float64
	ox, oy float64
	clip   func(px, py float64) float64 // coupe (0 à 1) ; nil : aucune
	ras    vector.Rasterizer
	cover  []byte
	mask   []float32
	rows   []int
}

func newCanvas(img *image.RGBA, sceneW float64) *canvas {
	return &canvas{img: img, s: float64(img.Rect.Dx()) / sceneW}
}

// zoomAbout : agrandit la scène de z autour de (cx, cy) (le léger coup de zoom au battement).
func (c *canvas) zoomAbout(sceneW float64, z, cx, cy float64) {
	base := float64(c.img.Rect.Dx()) / sceneW
	c.s = base * z
	c.ox = cx*base - cx*base*z
	c.oy = cy*base - cy*base*z
}

func (c *canvas) px(x, y float64) (float64, float64) { return x*c.s + c.ox, y*c.s + c.oy }

// clear peint tout d'une couleur opaque.
func (c *canvas) clear(k rgba) {
	r, g, b := uint8(k.R), uint8(k.G), uint8(k.B)
	pix := c.img.Pix
	parallel(c.img.Rect.Dy(), func(y0, y1 int) {
		for i := y0 * c.img.Stride; i < y1*c.img.Stride; i += 4 {
			pix[i], pix[i+1], pix[i+2], pix[i+3] = r, g, b, 255
		}
	})
}

// at : la couleur de la peinture au point (en pixels) ; pour un dégradé, calcul dans la scène.
func (c *canvas) at(p *paint, px, py float64) rgba {
	g := p.g
	x, y := (px-c.ox)/c.s, (py-c.oy)/c.s
	var t float64
	if g.radial {
		dx, dy := x-g.x0, y-g.y0
		t = math.Sqrt(dx*dx+dy*dy) / g.r
	} else {
		dx, dy := g.x1-g.x0, g.y1-g.y0
		t = ((x-g.x0)*dx + (y-g.y0)*dy) / max(1e-9, dx*dx+dy*dy)
	}
	i := int(clampf(t, 0, 1) * float64(len(g.lut)-1))
	k := g.lut[i]
	if p.c.A > 0 && p.c.A < 255 { // dégradé rendu plus transparent
		k.A *= p.c.A / 255
	}
	return k
}

// put pose une couleur avec la couverture a (0 à 1).
func (c *canvas) put(i int, k rgba, a float64) {
	a *= k.A / 255
	if a <= 0.002 {
		return
	}
	if a >= 1 {
		c.img.Pix[i], c.img.Pix[i+1], c.img.Pix[i+2] = uint8(k.R), uint8(k.G), uint8(k.B)
		return
	}
	p := c.img.Pix[i : i+3 : i+3]
	p[0] = uint8(float64(p[0]) + (k.R-float64(p[0]))*a)
	p[1] = uint8(float64(p[1]) + (k.G-float64(p[1]))*a)
	p[2] = uint8(float64(p[2]) + (k.B-float64(p[2]))*a)
}

// span : pose la peinture sur une zone (en pixels), avec la couverture cov(x, y) ; découpée sur plusieurs cœurs si
// elle est grande.
func (c *canvas) span(p paint, x0, y0, x1, y1 int, cov func(x, y int) float64) {
	b := c.img.Rect
	x0, y0 = max(x0, b.Min.X), max(y0, b.Min.Y)
	x1, y1 = min(x1, b.Max.X), min(y1, b.Max.Y)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	if p.g == nil && p.c.A <= 0 {
		return
	}
	vertical := p.g != nil && !p.g.radial && p.g.x0 == p.g.x1
	work := func(ya, yb int) {
		for y := ya; y < yb; y++ {
			i := c.img.PixOffset(x0, y)
			var rowK rgba
			if vertical { // dégradé de haut en bas : une couleur par ligne
				rowK = c.at(&p, float64(x0)+0.5, float64(y)+0.5)
			}
			for x := x0; x < x1; x, i = x+1, i+4 {
				a := 1.0
				if cov != nil {
					if a = cov(x, y); a <= 0 {
						continue
					}
				}
				if c.clip != nil {
					if a *= c.clip(float64(x)+0.5, float64(y)+0.5); a <= 0 {
						continue
					}
				}
				k := p.c
				if vertical {
					k = rowK
				} else if p.g != nil {
					k = c.at(&p, float64(x)+0.5, float64(y)+0.5)
				}
				c.put(i, k, a)
			}
		}
	}
	if (x1-x0)*(y1-y0) > 60000 {
		h := y1 - y0
		parallel(h, func(a, b int) { work(y0+a, y0+b) })
		return
	}
	work(y0, y1)
}

// rect : rectangle plein.
func (c *canvas) rect(x0, y0, x1, y1 float64, p paint) {
	ax, ay := c.px(x0, y0)
	bx, by := c.px(x1, y1)
	ix0, iy0, ix1, iy1 := int(math.Floor(ax)), int(math.Floor(ay)), int(math.Ceil(bx)), int(math.Ceil(by))
	c.span(p, ix0, iy0, ix1, iy1, func(x, y int) float64 {
		fx, fy := float64(x), float64(y)
		if fx >= ax && fx+1 <= bx && fy >= ay && fy+1 <= by {
			return 1
		}
		return clampf(min(fx+1, bx)-max(fx, ax), 0, 1) * clampf(min(fy+1, by)-max(fy, ay), 0, 1)
	})
}

// fillAll : toute l'image (un fond en dégradé).
func (c *canvas) fillAll(p paint) {
	b := c.img.Rect
	c.span(p, b.Min.X, b.Min.Y, b.Max.X, b.Max.Y, nil)
}

// circle : disque plein.
func (c *canvas) circle(x, y, r float64, p paint) {
	if r <= 0 {
		return
	}
	cx, cy := c.px(x, y)
	rr := r * c.s
	c.span(p, int(cx-rr-1), int(cy-rr-1), int(cx+rr+2), int(cy+rr+2), func(px, py int) float64 {
		dx, dy := float64(px)+0.5-cx, float64(py)+0.5-cy
		d2 := dx*dx + dy*dy
		if d2 <= (rr-0.5)*(rr-0.5) && rr > 0.5 {
			return 1
		}
		return clampf(rr-math.Sqrt(d2)+0.5, 0, 1) * min(1, rr*2)
	})
}

// ring : cercle en trait (épaisseur wd).
func (c *canvas) ring(x, y, r, wd float64, p paint) {
	cx, cy := c.px(x, y)
	rr, hw := r*c.s, max(wd*c.s, 0.5)/2
	o := rr + hw + 2
	c.span(p, int(cx-o), int(cy-o), int(cx+o+1), int(cy+o+1), func(px, py int) float64 {
		dx, dy := float64(px)+0.5-cx, float64(py)+0.5-cy
		return clampf(hw-math.Abs(math.Sqrt(dx*dx+dy*dy)-rr)+0.5, 0, 1) * min(1, hw*2)
	})
}

// Path : une suite de points (les courbes sont découpées en petits segments).
type Path struct {
	pts    [][]float64 // un tableau x0,y0,x1,y1… par sous-chemin
	closed []bool
}

func (p *Path) reset() { p.pts, p.closed = p.pts[:0], p.closed[:0] }

func (p *Path) moveTo(x, y float64) {
	p.pts = append(p.pts, []float64{x, y})
	p.closed = append(p.closed, false)
}

func (p *Path) lineTo(x, y float64) {
	if len(p.pts) == 0 {
		p.moveTo(x, y)
		return
	}
	k := len(p.pts) - 1
	p.pts[k] = append(p.pts[k], x, y)
}

func (p *Path) quadTo(bx, by, x, y float64) {
	if len(p.pts) == 0 {
		p.moveTo(bx, by)
	}
	l := p.pts[len(p.pts)-1]
	ax, ay := l[len(l)-2], l[len(l)-1]
	for i := 1; i <= 8; i++ {
		t := float64(i) / 8
		u := 1 - t
		p.lineTo(u*u*ax+2*u*t*bx+t*t*x, u*u*ay+2*u*t*by+t*t*y)
	}
}

func (p *Path) close() {
	if len(p.closed) > 0 {
		p.closed[len(p.closed)-1] = true
	}
}

// poly : un chemin d'un seul tenant fait d'une liste de points.
func poly(pts []float64, closed bool) *Path {
	p := &Path{}
	p.pts = [][]float64{pts}
	p.closed = []bool{closed}
	return p
}

// bounds : la zone (en pixels) que couvre le chemin, marge m comprise.
func (c *canvas) bounds(p *Path, m float64) (int, int, int, int, bool) {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, sp := range p.pts {
		for i := 0; i+1 < len(sp); i += 2 {
			x, y := c.px(sp[i], sp[i+1])
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		}
	}
	b := c.img.Rect
	ix0, iy0 := max(b.Min.X, int(math.Floor(x0-m))), max(b.Min.Y, int(math.Floor(y0-m)))
	ix1, iy1 := min(b.Max.X, int(math.Ceil(x1+m))), min(b.Max.Y, int(math.Ceil(y1+m)))
	return ix0, iy0, ix1, iy1, ix0 < ix1 && iy0 < iy1 && !math.IsInf(x0, 0)
}

// fill : chemin plein (les morceaux qui se croisent restent pleins).
func (c *canvas) fill(p *Path, pt paint) {
	x0, y0, x1, y1, ok := c.bounds(p, 1)
	if !ok {
		return
	}
	w, h := x1-x0, y1-y0
	c.ras.Reset(w, h)
	for k, sp := range p.pts {
		if len(sp) < 6 {
			continue
		}
		fx, fy := c.px(sp[0], sp[1])
		c.ras.MoveTo(float32(fx-float64(x0)), float32(fy-float64(y0)))
		for i := 2; i+1 < len(sp); i += 2 {
			x, y := c.px(sp[i], sp[i+1])
			c.ras.LineTo(float32(x-float64(x0)), float32(y-float64(y0)))
		}
		_ = k
		c.ras.ClosePath()
	}
	if cap(c.cover) < w*h {
		c.cover = make([]byte, w*h)
	}
	sub := &image.Alpha{Pix: c.cover[:w*h], Stride: w, Rect: image.Rect(0, 0, w, h)}
	c.ras.DrawOp = draw.Src
	c.ras.Draw(sub, sub.Rect, image.Opaque, image.Point{})
	stride := w
	pix := sub.Pix
	c.span(pt, x0, y0, x1, y1, func(x, y int) float64 {
		return float64(pix[(y-y0)*stride+(x-x0)]) / 255
	})
}

// stroke : trait le long du chemin (bouts ronds si round, sinon coupés net), lissé, posé en une fois (pas de
// surépaisseur aux jointures d'un trait transparent). Seuls les points proches du trait sont calculés.
func (c *canvas) stroke(p *Path, wd float64, pt paint, round bool) {
	hw := max(wd*c.s, 0.6) / 2
	x0, y0, x1, y1, ok := c.bounds(p, hw+2)
	if !ok {
		return
	}
	w, h := x1-x0, y1-y0
	if cap(c.mask) < w*h {
		c.mask = make([]float32, w*h)
	}
	m := c.mask[:w*h]
	if cap(c.rows) < 2*h {
		c.rows = make([]int, 2*h)
	}
	rows := c.rows[:2*h]
	for y := 0; y < h; y++ {
		rows[2*y], rows[2*y+1] = w, 0
	}
	thin := float32(min(1, hw*2))
	seg := func(ax, ay, bx, by float64) {
		ax, ay = ax-float64(x0), ay-float64(y0)
		bx, by = bx-float64(x0), by-float64(y0)
		dx, dy := bx-ax, by-ay
		l2 := dx*dx + dy*dy
		l := math.Sqrt(l2)
		// Un long trait est parcouru par petits morceaux : on ne calcule que les points voisins.
		pieces := max(1, int(l/24))
		for k := 0; k < pieces; k++ {
			t0, t1 := float64(k)/float64(pieces), float64(k+1)/float64(pieces)
			sx, sy, ex, ey := ax+dx*t0, ay+dy*t0, ax+dx*t1, ay+dy*t1
			lx0, ly0 := max(0, int(min(sx, ex)-hw-1)), max(0, int(min(sy, ey)-hw-1))
			lx1, ly1 := min(w, int(max(sx, ex)+hw+2)), min(h, int(max(sy, ey)+hw+2))
			for y := ly0; y < ly1; y++ {
				py := float64(y) + 0.5
				touched := false
				for x := lx0; x < lx1; x++ {
					px := float64(x) + 0.5
					t := 0.0
					if l2 > 0 {
						t = ((px-ax)*dx + (py-ay)*dy) / l2
					}
					var v float32
					if !round && l2 > 0 && (t < 0 || t > 1) {
						// Bout coupé net : on ne dépasse pas la fin du trait (au demi-point près, pour le lissage).
						along := -t * l
						if t > 1 {
							along = (t - 1) * l
						}
						perp := math.Abs((px-ax)*dy-(py-ay)*dx) / l
						v = float32(clampf(hw-perp+0.5, 0, 1)*clampf(0.5-along, 0, 1)) * thin
					} else {
						t = clampf(t, 0, 1)
						qx, qy := ax+t*dx-px, ay+t*dy-py
						v = float32(clampf(hw-math.Sqrt(qx*qx+qy*qy)+0.5, 0, 1)) * thin
					}
					if v > 0 {
						touched = true
						if v > m[y*w+x] {
							m[y*w+x] = v
						}
					}
				}
				if touched {
					rows[2*y] = min(rows[2*y], lx0)
					rows[2*y+1] = max(rows[2*y+1], lx1)
				}
			}
		}
	}
	for k, sp := range p.pts {
		n := len(sp) / 2
		for i := 0; i+1 < n; i++ {
			ax, ay := c.px(sp[2*i], sp[2*i+1])
			bx, by := c.px(sp[2*i+2], sp[2*i+3])
			seg(ax, ay, bx, by)
		}
		if p.closed[k] && n > 2 {
			ax, ay := c.px(sp[2*n-2], sp[2*n-1])
			bx, by := c.px(sp[0], sp[1])
			seg(ax, ay, bx, by)
		}
	}
	for y := 0; y < h; y++ {
		a, b := rows[2*y], rows[2*y+1]
		if a >= b {
			continue
		}
		row := m[y*w : y*w+w]
		c.span(pt, x0+a, y0+y, x0+b, y0+y+1, func(x, _ int) float64 { return float64(row[x-x0]) })
		clear(row[a:b])
	}
}

// halfDisc : demi-disque du haut (une vague des estampes), plus un rectangle dessous si below > 0.
func (c *canvas) halfDisc(x, y, r, below float64, p paint) {
	cx, cy := c.px(x, y)
	rr, bl := r*c.s, below*c.s
	c.span(p, int(cx-rr-1), int(cy-rr-1), int(cx+rr+2), int(cy+bl+2), func(px, py int) float64 {
		fx, fy := float64(px)+0.5, float64(py)+0.5
		if fy > cy+0.5 && fy < cy+bl-0.5 && math.Abs(fx-cx) < rr-0.5 {
			return 1
		}
		if fy > cy {
			if bl <= 0 {
				return clampf(cy-fy+0.5, 0, 1) * clampf(rr-math.Abs(fx-cx)+0.5, 0, 1)
			}
			return clampf(cy+bl-fy+0.5, 0, 1) * clampf(rr-math.Abs(fx-cx)+0.5, 0, 1)
		}
		dx, dy := fx-cx, fy-cy
		d2 := dx*dx + dy*dy
		if rr > 0.5 && d2 < (rr-0.5)*(rr-0.5) {
			return 1
		}
		return clampf(rr-math.Sqrt(d2)+0.5, 0, 1)
	})
}

// ellipseFill : ovale plein (lissage approché, suffisant pour des halos).
func (c *canvas) ellipseFill(x0, y0, x1, y1 float64, p paint) {
	ax, ay := c.px(x0, y0)
	bx, by := c.px(x1, y1)
	cx, cy, rx, ry := (ax+bx)/2, (ay+by)/2, math.Abs(bx-ax)/2, math.Abs(by-ay)/2
	if rx <= 0 || ry <= 0 {
		return
	}
	k := min(rx, ry)
	c.span(p, int(cx-rx-1), int(cy-ry-1), int(cx+rx+2), int(cy+ry+2), func(px, py int) float64 {
		dx, dy := (float64(px)+0.5-cx)/rx, (float64(py)+0.5-cy)/ry
		return clampf((1-math.Sqrt(dx*dx+dy*dy))*k+0.5, 0, 1)
	})
}

// line : un trait droit.
func (c *canvas) line(x0, y0, x1, y1, wd float64, p paint, round bool) {
	c.stroke(poly([]float64{x0, y0, x1, y1}, false), wd, p, round)
}

// ellipse : points d'un arc d'ellipse (degrés, sens des aiguilles comme Android), au centre si pie.
func ellipse(x0, y0, x1, y1, start, sweep float64, pie bool) []float64 {
	cx, cy, rx, ry := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2, (y1-y0)/2
	n := max(12, int(math.Abs(sweep)/4))
	var pts []float64
	if pie {
		pts = append(pts, cx, cy)
	}
	for i := 0; i <= n; i++ {
		a := (start + sweep*float64(i)/float64(n)) * math.Pi / 180
		pts = append(pts, cx+rx*math.Cos(a), cy+ry*math.Sin(a))
	}
	return pts
}

func (c *canvas) oval(x0, y0, x1, y1 float64, p paint) { c.ellipseFill(x0, y0, x1, y1, p) }

// roundRect : rectangle aux coins arrondis (rayon r).
func roundRect(x0, y0, x1, y1, r float64) []float64 {
	r = min(r, min((x1-x0)/2, (y1-y0)/2))
	if r <= 0 {
		return []float64{x0, y0, x1, y0, x1, y1, x0, y1}
	}
	var pts []float64
	corner := func(cx, cy, a0 float64) {
		for i := 0; i <= 6; i++ {
			a := (a0 + 90*float64(i)/6) * math.Pi / 180
			pts = append(pts, cx+r*math.Cos(a), cy+r*math.Sin(a))
		}
	}
	corner(x1-r, y0+r, 270)
	corner(x1-r, y1-r, 0)
	corner(x0+r, y1-r, 90)
	corner(x0+r, y0+r, 180)
	return pts
}

// glowDisc : halo lumineux (disque en dégradé radial, comme glow() du téléphone).
func (c *canvas) glowDisc(x, y, r float64, k rgba) {
	g := radial(x, y, r*1.6, []float64{0, 0.55, 1}, k, k.withA(k.A*0.4), rgba{})
	c.circle(x, y, r*1.6, paint{g: g})
}

// upscale : agrandit (ou réduit) src sur toute l'image dst, en lissant.
func upscale(dst, src *image.RGBA) {
	k := float64(dst.Rect.Dx()) / float64(src.Rect.Dx())
	if dst.Rect.Dx() == W && dst.Rect.Dy() == H {
		parallel(H, func(y0, y1 int) { sample(dst, src, k, 256, y0, y1) })
		return
	}
	draw.Draw(dst, dst.Rect, src, image.Point{}, draw.Src)
}

// pixels : calcule chaque point d'une image avec f (x, y en pixels de img), sur tous les cœurs disponibles.
func pixels(img *image.RGBA, f func(x, y float64) (float64, float64, float64)) {
	h := img.Rect.Dy()
	w := img.Rect.Dx()
	n := 8
	var wg sync.WaitGroup
	rows := make(chan int, h)
	for y := 0; y < h; y++ {
		rows <- y
	}
	close(rows)
	for range n {
		wg.Go(func() {
			for y := range rows {
				i := y * img.Stride
				for x := 0; x < w; x++ {
					r, g, b := f(float64(x)+0.5, float64(y)+0.5)
					img.Pix[i] = uint8(clampf(r, 0, 1)*255 + 0.5)
					img.Pix[i+1] = uint8(clampf(g, 0, 1)*255 + 0.5)
					img.Pix[i+2] = uint8(clampf(b, 0, 1)*255 + 0.5)
					img.Pix[i+3] = 255
					i += 4
				}
			}
		})
	}
	wg.Wait()
}
