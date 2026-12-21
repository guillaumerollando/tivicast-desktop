package ambiance

import (
	"image"
	"math"
	"math/rand/v2"
	"time"
)

// Les scènes calculées point par point (sur le téléphone par sa carte graphique, en AGSL) : vitrail, kaléidoscope,
// lampe à lave, flammes magiques, aurore (« Nébuleuse »), cœur lumineux, lumières dansantes. Mêmes formules, ici sur
// tous les cœurs du processeur, dans une image plus petite (sa taille s'adapte à la vitesse du PC) agrandie en lissant.

func hash2(x, y float64) float64 {
	x, y = fract(x*123.34), fract(y*456.21)
	d := x*(x+45.32) + y*(y+45.32)
	x, y = x+d, y+d
	return fract(x * y)
}

func mod289(v float64) float64 { return v - 289*math.Floor(v/289) }

func vnoise(px, py float64) float64 {
	ix, iy := math.Floor(px), math.Floor(py)
	fx, fy := px-ix, py-iy
	ux, uy := fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	x0, y0 := mod289(ix), mod289(iy)
	x1, y1 := mod289(ix+1), mod289(iy+1)
	a, b, c, d := hash2(x0, y0), hash2(x1, y0), hash2(x0, y1), hash2(x1, y1)
	return (a+(b-a)*ux)*(1-uy) + (c+(d-c)*ux)*uy
}

func fbm(px, py float64) float64 {
	s, a := 0.0, 0.5
	for range 4 {
		s += a * vnoise(px, py)
		px, py = px*1.6+py*1.2+3.1, -px*1.2+py*1.6+1.7
		a *= 0.5
	}
	return s
}

// hsv3 : la teinte h de 0 à 1 (comme le hsv des scènes du téléphone).
func hsv3(h, s, v float64) (float64, float64, float64) {
	f := func(o float64) float64 {
		p := math.Abs(fract(h+o)*6 - 3)
		return v * (1 + (clampf(p-1, 0, 1)-1)*s)
	}
	return f(1), f(2.0 / 3), f(1.0 / 3)
}

func h2(a, b float64) float64 { return hash2(a*7.13+0.5, b*3.71+0.25) }

type c3 struct{ r, g, b float64 }

func (a c3) add(b c3) c3      { return c3{a.r + b.r, a.g + b.g, a.b + b.b} }
func (a c3) mul(k float64) c3 { return c3{a.r * k, a.g * k, a.b * k} }
func (a c3) mix(b c3, t float64) c3 {
	return c3{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}
func c255(r, g, b float64) c3 { return c3{r / 255, g / 255, b / 255} }

// uniforms : ce que reçoit le calcul à chaque image.
type uniforms struct {
	resX, resY                                   float64
	t, ft, bass, pulse, kick, hue, beat, env, hi float64
	spec                                         [bands]float64
}

// band : le spectre lu comme la petite image 48 × 1 du téléphone (lissée entre deux points).
func (u *uniforms) band(p float64) float64 {
	x := clampf(p, 0, 1)*0.85*47 + 0.5 - 0.5
	i := int(math.Floor(x))
	f := x - float64(i)
	i0, i1 := min(max(i, 0), bands-1), min(max(i+1, 0), bands-1)
	return u.spec[i0]*(1-f) + u.spec[i1]*f
}

type shaderFn func(u *uniforms, x, y float64) c3

type gpu struct {
	body    shaderFn
	embers  *embers
	flow    float64
	ft, spd float64
	env, hi float64
	sizes   int // indice de la taille de calcul dans shaderSizes
	buf     *image.RGBA
	u       uniforms
	cv      *canvas
}

// shaderSizes : de la plus fine à la plus grossière ; on descend si le PC n'arrive pas à suivre.
var shaderSizes = [][2]int{{960, 540}, {768, 432}, {640, 360}, {512, 288}, {426, 240}, {384, 216}, {320, 180}}

func makeShader(st string) scene {
	switch st {
	case "STAINED_GLASS":
		return &gpu{body: glassShader, flow: 1, sizes: 2}
	case "KALEIDO":
		return &gpu{body: kaleidoShader, flow: 1, sizes: 2}
	case "LAVA":
		return &gpu{body: lavaShader, flow: 1, sizes: 3}
	case "MAGIC_FIRE":
		return &gpu{body: magicFireShader, embers: &embers{rnd: seeded(9)}, flow: 1, sizes: 3}
	case "NEBULA":
		return &gpu{body: auroraShader, flow: 1, sizes: 4}
	case "LIGHT_HEART":
		return &gpu{body: heartShader, flow: 1.2, sizes: 4}
	case "LIGHT_DANCE":
		return &gpu{body: danceShader, flow: 1.5, sizes: 5}
	}
	return nil
}

func (g *gpu) draw(v *visualizer, frame *image.RGBA, s *snd) {
	// Temps du « fluide » : le courant avance plus vite sur les basses ; sa vitesse change en douceur.
	target0 := (0.25 + s.bass*1.1 + s.pulse*0.4) * g.flow
	g.spd += (target0 - g.spd) * 0.04
	g.ft += g.spd / 25
	target := clampf(s.kick*0.8+s.pulse*0.4, 0, 1)
	if target > g.env {
		g.env += (target - g.env) * 0.16
	} else {
		g.env += (target - g.env) * 0.027
	}
	g.hi += ((s.soft[33]+s.soft[40])*0.5 - g.hi) * 0.06
	u := &g.u
	u.resX, u.resY = W, H
	u.t, u.ft, u.bass, u.pulse, u.kick, u.hue = math.Mod(s.t, 7200), g.ft, s.bass, s.pulse, s.kick, s.hue
	u.beat, u.env, u.hi = min(9, s.beatAge), g.env, g.hi
	for i := range u.spec {
		u.spec[i] = math.Trunc(clampf(s.soft[i], 0, 1)*255) / 255
	}
	sz := shaderSizes[g.sizes]
	if g.buf == nil || g.buf.Rect.Dx() != sz[0] {
		g.buf = image.NewRGBA(image.Rect(0, 0, sz[0], sz[1]))
	}
	kx, ky := W/float64(sz[0]), H/float64(sz[1])
	start := time.Now()
	body := g.body
	pixels(g.buf, func(x, y float64) (float64, float64, float64) {
		c := body(u, x*kx, y*ky)
		return c.r, c.g, c.b
	})
	// Taille de calcul adaptée : la vidéo doit garder ses 25 images par seconde.
	if d := time.Since(start); d > 22*time.Millisecond && g.sizes < len(shaderSizes)-1 {
		g.sizes++
	} else if d < 7*time.Millisecond && g.sizes > 0 {
		g.sizes--
	}
	upscale(frame, g.buf)
	if g.embers != nil {
		if g.cv == nil {
			g.cv = newCanvas(frame, 1280)
		}
		g.cv.img, g.cv.s, g.cv.ox, g.cv.oy, g.cv.clip = frame, W/1280, 0, 0, nil
		g.embers.draw(g.cv, s)
	}
}

// embers : étincelles des flammes magiques (coordonnées 1280 × 720).
type embers struct {
	rnd *rand.Rand
	p   [][5]float64
}

func (e *embers) draw(c *canvas, s *snd) {
	w, h := 1280.0, 720.0
	n := int(2 + s.bass*6 + s.kick*10)
	for range n {
		e.p = append(e.p, [5]float64{e.rnd.Float64() * w, h, (e.rnd.Float64() - 0.5) * 40, -160 - e.rnd.Float64()*160, 0.8 + e.rnd.Float64()})
	}
	out := e.p[:0]
	for _, p := range e.p {
		p[0] += p[2]/25 + math.Sin(s.t*3+p[1]*0.05)*0.8
		p[1] += p[3] / 25
		p[4] -= 1.0 / 25
		if p[4] <= 0 || p[1] < -10 {
			continue
		}
		c.circle(p[0], p[1], 2.5, solid(rgbac(200, 160, 255, math.Trunc(230*min(1, p[4])))))
		out = append(out, p)
	}
	e.p = out
}

// ---------------------------------------------------------------- vitrail

func ringCol(ri, par float64) c3 {
	switch {
	case ri < 0.5:
		return c255(240, 200, 80)
	case ri < 1.5:
		if par < 0.5 {
			return c255(196, 22, 52)
		}
		return c255(236, 156, 24)
	case ri < 2.5:
		if par < 0.5 {
			return c255(24, 64, 178)
		}
		return c255(22, 156, 176)
	case ri < 3.5:
		if par < 0.5 {
			return c255(12, 136, 84)
		}
		return c255(126, 40, 158)
	case ri < 4.5:
		if par < 0.5 {
			return c255(210, 70, 20)
		}
		return c255(24, 64, 178)
	}
	if par < 0.5 {
		return c255(126, 40, 158)
	}
	return c255(236, 156, 24)
}

func gmod(a, b float64) float64 { return a - b*math.Floor(a/b) }

func glassRing(u *uniforms, px, py, r, cnt, sp, off, ri float64, d1, d2, id *float64) {
	if cnt < 1.5 {
		dd := math.Hypot(px, py)
		if dd < *d1 {
			*d2, *d1, *id = *d1, dd, ri*1000
		} else if dd < *d2 {
			*d2 = dd
		}
		return
	}
	ang := math.Atan2(py, px)
	j0 := math.Floor((ang-u.ft*sp*3)/(2*math.Pi)*cnt - off + 0.5)
	for k := -1.0; k <= 1; k++ {
		j := j0 + k
		a := (j+off)*2*math.Pi/cnt + u.ft*sp*3
		dd := math.Hypot(px-r*math.Cos(a), py-r*math.Sin(a))
		if dd < *d1 {
			*d2, *d1, *id = *d1, dd, ri*1000+gmod(j, cnt)
		} else if dd < *d2 {
			*d2 = dd
		}
	}
}

func ringLight(u *uniforms, ang, cnt, sp, off, ri float64) c3 {
	x := (ang-u.ft*sp*3)/(2*math.Pi)*cnt - off + 0.5
	j := gmod(math.Floor(x), cnt)
	gap := smoothstep(0.5, 0.38, math.Abs(fract(x)-0.5))
	lum := 0.3 + 2.2*u.band(ri/5*0.9+gmod(j, 4)*0.03)
	return ringCol(ri, gmod(j, 2)).mul(lum * gap)
}

func glassAt(u *uniforms, px, py, flash float64) c3 {
	r := math.Hypot(px, py)
	if r > 0.965 {
		return c3{}
	}
	if r > 0.93 {
		return c255(22, 18, 26)
	}
	d1, d2, id := 9.0, 9.0, 0.0
	glassRing(u, px, py, 0, 1, 0, 0, 0, &d1, &d2, &id)
	glassRing(u, px, py, 0.17, 8, 0.05, 0, 1, &d1, &d2, &id)
	glassRing(u, px, py, 0.33, 8, -0.04, 0.5, 2, &d1, &d2, &id)
	glassRing(u, px, py, 0.47, 16, 0.03, 0, 3, &d1, &d2, &id)
	glassRing(u, px, py, 0.63, 16, -0.025, 0.5, 4, &d1, &d2, &id)
	glassRing(u, px, py, 0.80, 24, 0.02, 0, 5, &d1, &d2, &id)
	edge := d2 - d1
	if edge < 0.018 {
		lead := 1 - edge/0.018
		return c255(20+30*(1-lead), 18+26*(1-lead), 24+30*(1-lead))
	}
	ri := math.Floor(id / 1000)
	jj := id - ri*1000
	lum := 0.35 + 2*u.band(ri/5*0.9+gmod(jj, 4)*0.03)
	lum += u.env * (0.5 + 0.5*math.Sin(r*10-u.ft*4))
	k := lum * flash * (1.05 - 0.45*min(1, d1/0.16))
	qx, qy := px*300, py*300
	k *= 0.85 + 0.15*math.Sin(qx*0.21+qy*0.17)*math.Sin(qy*0.13-qx*0.07)
	g := ringCol(ri, gmod(jj, 2))
	return g.mul(k * 1.15).add(c3{0.18, 0.18, 0.18}.mul(max(0, k-1))).add(g.mul(0.08)).mul(1.15)
}

func glassShader(u *uniforms, fx, fy float64) c3 {
	px, py := (fx-u.resX*0.5)/(u.resY*0.5), (fy-u.resY*0.5)/(u.resY*0.5)
	r := math.Hypot(px, py)
	flash := 0.85 + u.env*0.6 + u.bass*0.25
	const Wr = 0.62
	if r < Wr*0.965 {
		return glassAt(u, px/Wr, py/Wr, flash)
	}
	ang := math.Atan2(py, px)
	L := c255(240, 200, 80).mul(0.6)
	L = L.add(ringLight(u, ang, 8, 0.05, 0, 1))
	L = L.add(ringLight(u, ang, 8, -0.04, 0.5, 2))
	L = L.add(ringLight(u, ang, 16, 0.03, 0, 3))
	L = L.add(ringLight(u, ang, 16, -0.025, 0.5, 4))
	L = L.add(ringLight(u, ang, 24, 0.02, 0, 5).mul(1.3))
	L = L.mul(1.0 / 5)
	m := 0.25 + 0.75*math.Pow(0.5+0.5*math.Sin(ang*5+u.ft*0.6), 2) + 0.5*math.Pow(max(0, math.Sin(ang*9-u.ft)), 4)*(0.4+u.hi*2)
	gain := 0.3 + u.bass*0.9 + 1.3*u.env
	d := r - Wr
	fall := math.Exp(-d*1.1) * (Wr / r)
	haze := 0.65 + 0.7*fbm(px*2.2+u.ft*0.05, py*2.2-u.ft*0.03)
	c := c255(10, 8, 16).add(L.mul(m * gain * fall * haze * 1.5))
	c = c.add(L.mul(math.Exp(-d*9) * 0.55 * flash))
	gx, gy := px*90, py*90+u.t*3
	gix, giy := math.Floor(gx), math.Floor(gy)
	h := hash2(mod289(gix), mod289(giy))
	if h > 0.985 {
		ox, oy := hash2(mod289(gix+7), mod289(giy+7)), hash2(mod289(gix+13), mod289(giy+13))
		dd := math.Hypot(fract(gx)-ox, fract(gy)-oy)
		tw := 0.5 + 0.5*math.Sin(u.t*3+h*60)
		lm := L.mul(m * gain * fall)
		c = c.add(c3{1, 0.95, 0.85}.mul(smoothstep(0.18, 0, dd) * tw * min(1, (lm.r+lm.g+lm.b)*0.8)))
	}
	if r < Wr {
		c = c255(22, 18, 26)
	}
	return c
}

// ---------------------------------------------------------------- kaléidoscope

var col8s = []c3{c255(255, 90, 120), c255(255, 200, 60), c255(70, 190, 255), c255(140, 255, 170), c255(190, 110, 255), {1, 1, 1},
	c255(255, 140, 60), c255(80, 255, 230)}

func kaleidoShader(u *uniforms, fx, fy float64) c3 {
	wedge := math.Pi / 8
	px, py := (fx-u.resX*0.5)/(u.resY*0.5), (fy-u.resY*0.5)/(u.resY*0.5)
	r := math.Hypot(px, py) * (1 - u.bass*0.08 - u.pulse*0.05 - 0.06*math.Exp(-u.beat*6))
	a := gmod(math.Atan2(py, px)+u.t*0.12, 2*wedge)
	if a > wedge {
		a = 2*wedge - a
	}
	uu, vv := r*math.Cos(a), r*math.Sin(a)
	c := c255(18+30*r, 10+12*r, 40+40*r)
	for i := 0; i < 22; i++ {
		fi := float64(i)
		orb := 0.08 + 1.67*h2(fi, 1)
		sp := -0.35 + 0.7*h2(fi, 2)
		ph := 6.28 * h2(fi, 3)
		br := (0.06 + 0.14*h2(fi, 4)) * (1 + u.band(h2(fi, 5))*0.6)
		aa := ph + u.t*sp
		bx := orb + 0.22*math.Sin(aa*0.7)
		by := (0.5 + 0.5*math.Sin(aa)) * wedge * orb
		dd := math.Hypot(uu-bx, vv-by)
		if dd < br+0.012 {
			edge := clampf((br-dd)/0.012, 0, 1)
			k := 0.65 + 0.45*math.Sqrt(max(0, 1-dd/br))
			hl := max(0, 1-math.Hypot(uu-bx+br*0.35, vv-by+br*0.35)/(br*0.35)) * 0.6
			rim := 0.0
			if dd > br*0.88 {
				rim = 1
			}
			g := col8s[i%8].mul(k * (1 - 0.6*rim)).add(c3{hl, hl, hl})
			c = c.mix(g, edge*0.62)
		}
	}
	return c.add(c3{1, 0.95, 0.9}.mul(math.Exp(-math.Pow((r-u.beat*1.6)/0.05, 2)) * math.Exp(-u.beat*1.5) * 0.35))
}

// ---------------------------------------------------------------- lampe à lave

func lavaShader(u *uniforms, fx, fy float64) c3 {
	ux, uy := fx/u.resY, fy/u.resY
	y := uy
	Wd := u.resX / u.resY
	f := math.Pow(0.045/max(0.012, 1.02-y), 2)
	for i := 0; i < 8; i++ {
		fi := float64(i)
		bx := (0.1 + 0.8*h2(fi, 1)) * Wd
		ax := (0.03 + 0.05*h2(fi, 2)) * Wd
		sp := 0.07 + 0.08*h2(fi, 3)
		ph := 6.28 * h2(fi, 4)
		r := (0.10 + 0.09*h2(fi, 5)) * 0.62 * (1 + u.band(h2(fi, 6))*0.35 + u.pulse*0.08)
		cx, cy := bx+ax*math.Sin(u.t*0.7+ph*1.3), 0.5-0.46*math.Sin(u.t*sp*3.77+ph)
		dx, dy := ux-cx, uy-cy
		f += r * r / (dx*dx + dy*dy + 0.0001)
	}
	bgt := math.Pow(y, 1.6)
	bg := c255(40+120*bgt, 12+20*bgt, 70-10*bgt)
	g := math.Pow(clampf((f-0.55)/0.45, 0, 1), 2) * 0.35
	base := bg.add(c255(120, 30, 10).mul(g))
	a := clampf((f-0.93)/0.14, 0, 1)
	k := math.Pow(max(0, 1-1/max(f, 1)), 0.8)*0.75 + y*0.25
	wax := c255(228+27*k, 62+118*k, 48+22*k)
	c := base.mix(wax, a)
	vx := math.Abs(fx/u.resX-0.5) * 2
	return c.mul(1 - 0.45*vx*vx*vx)
}

// ---------------------------------------------------------------- flammes magiques

func magicRamp(f float64) c3 {
	f = clampf(f, 0, 1)
	switch {
	case f < 0.12:
		return c3{}.mix(c255(50, 0, 110), f/0.12)
	case f < 0.35:
		return c255(50, 0, 110).mix(c255(150, 30, 220), (f-0.12)/0.23)
	case f < 0.6:
		return c255(150, 30, 220).mix(c255(240, 80, 210), (f-0.35)/0.25)
	case f < 0.82:
		return c255(240, 80, 210).mix(c255(120, 220, 255), (f-0.6)/0.22)
	}
	return c255(120, 220, 255).mix(c255(240, 250, 255), (f-0.82)/0.18)
}

func magicFireShader(u *uniforms, fx, fy float64) c3 {
	x := fx / u.resX
	v := (u.resY - fy) / u.resY
	h := 0.16 + 0.6*u.band(x) + u.pulse*0.06 + 0.1*math.Exp(-u.beat*4)
	bg := c255(8+10*v, 4, 18+20*(1-v))
	if v > h*1.6 {
		return bg
	}
	n := fbm(x*22, v*3.2-u.t*3)
	n2 := fbm(x*7+10, v*2-u.t*1.6)
	tongue := 0.5 + 0.5*math.Sin(x*70+(n2-0.5)*8)
	f := max(0, (1-v/(h*(0.75+0.5*tongue)))+(n-0.5)*0.8)
	col := magicRamp(f)
	sh := u.hue/360 - 0.75 + x*0.15
	r, g, b := hsv3(sh+f*0.3, 0.85*(1-math.Pow(clampf(f, 0, 1), 3)), min(1, f*1.7))
	wv := math.Pow(max(0, f-0.8), 2) * 3
	tinted := c3{r + wv, g + wv, b + wv}
	col = col.mix(tinted, 0.75)
	return bg.mix(col, min(1, f*4))
}

// ---------------------------------------------------------------- aurore (« Nébuleuse »)

func auroraShader(u *uniforms, fx, fy float64) c3 {
	X, Y := fx/u.resY, 1-fy/u.resY
	col := c3{0.02, 0.05, 0.10}.mix(c3{0, 0.01, 0.035}, Y)
	hs := hash2(math.Floor(fx/3), math.Floor(fy/3))
	if hs > 0.9975 {
		col = col.add(c3{0.55, 0.55, 0.55}.mul((0.5 + 0.5*math.Sin(u.t*1.5+hs*40)) * smoothstep(0.25, 0.6, Y)))
	}
	wave := u.env
	for i := 0; i < 3; i++ {
		fi := float64(i)
		wav := fbm(X*(0.8+fi*0.35)+u.ft*0.06*(1+fi*0.5)+fi*7, u.ft*0.07+fi*3)
		y0 := 0.36 + fi*0.11 + (wav-0.5)*0.34 + 0.035*math.Sin(X*3+u.ft*0.5+fi*2)
		d := Y - y0
		h := 0.16 + 0.22*u.band(0.08+fi*0.28) + u.bass*0.10
		var curtain float64
		if d < 0 {
			curtain = math.Exp(d * 70)
		} else {
			curtain = math.Exp(-d / h)
		}
		if curtain < 0.002 {
			continue
		}
		rays := math.Pow(0.35+0.65*fbm(X*26+wav*7+fi*11, u.ft*0.8+fi*5), 1.7)
		run := math.Exp(-math.Pow(fract(X*0.22-u.ft*0.12-fi*0.31)*5-2.5, 2) * 2)
		k := curtain * rays * (0.45 + u.pulse*0.55 + 0.25*u.band(0.5) + 0.9*wave*run)
		hh := 0.36 + (u.hue/360-0.5)*0.08 - fi*0.03
		r1, g1, b1 := hsv3(hh, 0.85, 1)
		r2, g2, b2 := hsv3(hh+0.42, 0.65, 1)
		c := c3{r1, g1, b1}.mix(c3{r2, g2, b2}, smoothstep(0, h*1.4, d))
		col = col.add(c.mul(k * 0.85))
	}
	m := 0.15 + 0.07*fbm(X*1.6, 3) + 0.025*fbm(X*7, 1)
	if Y < m {
		col = c3{0.008, 0.012, 0.025}.add(col.mul(0.06))
	}
	return col
}

// ---------------------------------------------------------------- cœur lumineux

func lightCol(u *uniforms, mixk, dens float64, bg c3) c3 {
	warm := (u.band(0.05) + u.band(0.15) + u.band(0.25)) / 3
	cool := (u.band(0.6) + u.band(0.75) + u.band(0.9)) / 3
	bright := 0.75 + u.pulse*0.5 + 0.35*math.Exp(-u.beat*5)
	r1, g1, b1 := hsv3((u.hue+(warm-cool)*40)/360, 0.85, 1)
	r2, g2, b2 := hsv3((u.hue+75+(cool-warm)*40)/360, 0.8, 1)
	c1, c2 := c3{r1, g1, b1}.mul(0.784), c3{r2, g2, b2}.mul(0.784)
	k := dens * bright * 1.45
	wht := max(0, k-1.1) * 0.35
	c := c1.mix(c2, mixk).mul(min(k, 1.3) + 0.25*math.Sqrt(max(0, dens)))
	return bg.add(c).add(c3{wht, wht, wht})
}

func heartShader(u *uniforms, fx, fy float64) c3 {
	x, y := (fx-u.resX*0.5)/u.resY, (fy-u.resY*0.5)/u.resY
	r := math.Hypot(x, y)
	a := math.Atan2(y, x)
	ca, sa := math.Cos(a+u.ft*0.25), math.Sin(a+u.ft*0.25)
	ft := u.ft
	qx := fbm(ca*1.4+r*2+ft*0.3, sa*1.4+r*3-ft*0.6)
	qy := fbm(ca*1.4-r*2+5.2, sa*1.4+r*3+1.3-ft*0.5)
	f := fbm(ca*1.2+qx*2.2+r*2-ft*0.7, sa*1.2+qy*2.2)
	core := math.Pow(max(0, 1-r/(0.12+u.bass*0.08+u.pulse*0.05)), 2)
	dens := max(0, f*1.8-0.45)*1.3*max(0, 1-r*1.25) + core*1.4
	return lightCol(u, clampf(r*2.2+qx*0.5, 0, 1), dens, c255(4, 4, 12))
}

// ---------------------------------------------------------------- lumières dansantes

func swirl(px, py, cx, cy, amt, rad float64) (float64, float64) {
	dx, dy := px-cx, py-cy
	k := amt * math.Exp(-(dx*dx+dy*dy)/rad)
	cs, sn := math.Cos(k), math.Sin(k)
	return cx + dx*cs - dy*sn, cy + dx*sn + dy*cs
}

func danceShader(u *uniforms, fx, fy float64) c3 {
	x, y := (fx-u.resX*0.5)/u.resY, (fy-u.resY*0.5)/u.resY
	t, ft := u.t, u.ft
	c1x, c1y := 0.6*math.Sin(t*0.13+1), 0.32*math.Sin(t*0.17+2)
	c2x, c2y := 0.55*math.Sin(t*0.11+4), 0.3*math.Cos(t*0.19)
	px, py := swirl(x, y, c1x, c1y, 2.4*u.env, 0.07)
	px, py = swirl(px, py, c2x, c2y, 1.2*u.hi+0.8*u.env, 0.10)
	sc := 1.3
	qx := fbm(px*sc+ft*0.12, py*sc-ft*0.08)
	qy := fbm(px*sc+5.2-ft*0.1, py*sc+1.3+ft*0.07)
	rx := fbm(px*sc+3.5*qx+1.7+ft*0.15, py*sc+3.5*qy+9.2)
	ry := fbm(px*sc+3.5*qx+8.3, py*sc+3.5*qy+2.8-ft*0.12)
	f := fbm(px*sc+3.5*rx, py*sc+3.5*ry)
	d1x, d1y := x-c1x, y-c1y
	local := 0.3 * u.env * math.Exp(-(d1x*d1x+d1y*d1y)/0.08)
	bright := 0.8 + 0.45*u.env + local
	k := smoothstep(0.18, 0.68, f)
	r, g, b := hsv3(u.hue/360+f*0.55+rx*0.3, 0.7, 0.22+0.9*math.Pow(k, 1.1)*bright)
	wv := math.Pow(max(0, k-0.7), 2) * 2 * bright
	return c3{r + wv, g + wv, b + wv}
}
