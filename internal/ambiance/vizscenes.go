package ambiance

import (
	"image"
	"math"
	"math/rand/v2"
	"sort"
)

// Les scènes dessinées (Synthwave, Boule disco, Memphis, Mer japonaise, Papiers découpés, Méduses), chacune dans les
// coordonnées de sa maquette (2560 × 1440), comme sur le téléphone.

const sceneW, sceneH = 2560.0, 1440.0

func makeScene(st string) scene {
	switch st {
	case "SYNTHWAVE":
		return newSynthwave()
	case "DISCO":
		return newDisco()
	case "MEMPHIS":
		return newMemphis()
	case "JAPAN_SEA":
		return newJapanSea()
	case "CUTOUTS":
		return newCutouts()
	case "JELLYFISH":
		return newJellyfish()
	}
	return makeShader(st)
}

// drawn : une scène dessinée ; l'image entière avance d'un rien au battement (une caméra qui encaisse le coup).
type drawn struct {
	beatZoom float64
	body     func(c *canvas, s *snd)
}

func (d *drawn) draw(v *visualizer, frame *image.RGBA, s *snd) {
	c := v.cv
	c.clip = nil
	c.zoomAbout(sceneW, 1+d.beatZoom*s.hit(), sceneW/2, sceneH/2)
	d.body(c, s)
	c.clip = nil
	upscale(frame, v.buf)
}

func seeded(n uint64) *rand.Rand { return rand.New(rand.NewPCG(n, n*7919+1)) }

func fillPoly(c *canvas, pts []float64, k rgba) { c.fill(poly(pts, true), solid(k)) }

func strokePoly(c *canvas, pts []float64, k rgba, closed bool, wd float64) {
	c.stroke(poly(pts, closed), wd, solid(k), true)
}

// ---------------------------------------------------------------- 1. Synthwave

// Coucher de soleil néon des années 80 : montagnes = égaliseur, grille qui défile au rythme des basses.
func newSynthwave() scene {
	w, h := sceneW, sceneH
	hor := h * 0.60
	sunR := math.Trunc(h * 0.27)
	rnd := seeded(4)
	type star struct{ x, y, r, ph float64 }
	var stars []star
	for range 170 {
		stars = append(stars, star{rnd.Float64() * w, rnd.Float64() * hor * 0.85, 1 + rnd.Float64()*2.2, rnd.Float64() * 6.28})
	}
	var ridgeA, ridgeB [80]float64
	for i := range ridgeA {
		ridgeA[i] = rnd.Float64()
	}
	for i := range ridgeB {
		ridgeB[i] = rnd.Float64()
	}
	sky := paint{g: linear(0, 0, 0, hor, []float64{0, 0.55, 0.85, 1}, rgbc(14, 4, 34), rgbc(70, 16, 92), rgbc(170, 40, 120), rgbc(255, 110, 90))}
	floorG := paint{g: linear(0, hor, 0, h, []float64{0, 0.25, 1}, rgbc(60, 10, 70), rgbc(22, 4, 40), rgbc(8, 2, 18))}
	noise := func(arr *[80]float64, x float64) float64 {
		i := int(x) % len(arr)
		j := (i + 1) % len(arr)
		f := x - math.Trunc(x)
		f = f * f * (3 - 2*f)
		return arr[i]*(1-f) + arr[j]*f
	}
	phase := 0.0
	return &drawn{beatZoom: 0.014, body: func(c *canvas, s *snd) {
		c.rect(0, 0, w, hor, sky)
		c.rect(0, hor, w, h, floorG)
		for _, st := range stars {
			a := 90 + 120*(0.5+0.5*math.Sin(s.t*2.2+st.ph))*(0.6+s.level)
			c.circle(st.x, st.y, st.r, solid(rgbac(255, 230, 255, math.Trunc(min(255, a)))))
		}
		r := sunR * 0.9 * (1 + s.pulse*0.035 + s.bass*0.02)
		cx, cy := w/2, hor-sunR*0.9*0.62
		for k := 14; k >= 1; k-- {
			c.circle(cx, cy, r*(1+float64(k)*0.06), solid(rgbac(255, 80, 150, math.Trunc(6+s.bass*5))))
		}
		// Le soleil, découpé de bandes où l'on revoit le ciel.
		pcx, pcy := c.px(cx, cy)
		pr := r * c.s
		_, phor := c.px(0, hor)
		c.clip = func(px, py float64) float64 {
			d := math.Hypot(px-pcx, py-pcy)
			return clampf(pr-d+0.5, 0, 1) * clampf(phor-py+0.5, 0, 1)
		}
		c.rect(cx-sunR, cy-sunR, cx+sunR, cy+sunR, paint{g: linear(0, cy-sunR, 0, cy+sunR, []float64{0, 0.45, 1},
			rgbc(255, 236, 110), rgbc(255, 150, 80), rgbc(255, 40, 140))})
		sp := sunR * 0.13
		off := math.Mod(s.t*0.35, 1)
		for k := -3; k <= 8; k++ {
			yy := -sunR*0.25 + (float64(k)+off)*sp
			th := max(0, (yy+sunR*0.3)/(sunR*1.2)) * sp * 0.72
			if th > 1 {
				c.rect(0, cy+yy-th/2, w, cy+yy+th/2, sky)
			}
		}
		c.clip = nil
		// Montagnes : la crête suit le spectre (graves au centre, aigus sur les côtés).
		type layer struct {
			ridge  *[80]float64
			hs     [2]float64
			c0, c1 rgba
		}
		for li, ly := range []layer{{&ridgeA, [2]float64{0.10, 0.11}, rgbc(36, 8, 64), rgbc(90, 230, 255)},
			{&ridgeB, [2]float64{0.045, 0.07}, rgbc(20, 4, 40), rgbc(255, 70, 200)}} {
			pts := make([]float64, 65*2)
			for i := 0; i <= 64; i++ {
				x := float64(i) / 64 * w
				pos := math.Abs(x-w/2) / (w / 2)
				b := s.band(pos*0.9 + float64(li)*0.05)
				hg := h * (ly.hs[0]*(0.35+0.65*noise(ly.ridge, float64(i)*0.22+float64(li)*7)) + ly.hs[1]*b*(1-pos*0.3))
				pts[i*2], pts[i*2+1] = x, hor-hg
			}
			fillPoly(c, append(append([]float64{0, hor}, pts...), w, hor), ly.c0)
			strokePoly(c, pts, ly.c1.withA(60), false, 16)
			strokePoly(c, pts, ly.c1.withA(230), false, 4)
		}
		// Grille au sol.
		phase += (0.7 + s.bass*2.2 + s.pulse*0.8) / 25
		glow := 0.55 + s.kick*0.45
		lc := rgbc(255, 60, 210)
		for i := -24; i <= 24; i++ {
			fi := float64(i)
			x1 := w/2 + fi*w*0.09
			c.line(w/2+fi*6, hor, x1+(x1-w/2)*1.8, h, 12, solid(lc.withA(60*glow)), false)
			c.line(w/2+fi*6, hor, x1+(x1-w/2)*1.8, h, 3, solid(lc.withA(200*glow)), false)
		}
		f := math.Mod(phase, 1)
		for k := 1; k <= 25; k++ {
			z := float64(k) - f
			if z <= 0.05 {
				continue
			}
			y := hor + (h-hor)*(0.9/z)
			if y > h {
				continue
			}
			a := min(1, (y-hor)/(h*0.12))
			c.line(0, y, w, y, 14, solid(lc.withA(60*glow*a)), false)
			c.line(0, y, w, y, 3, solid(lc.withA(220*glow*a)), false)
		}
		c.line(0, hor, w, hor, 5, solid(rgbac(255, 180, 220, 200)), false)
	}}
}

// ---------------------------------------------------------------- 3. Boule disco

func newDisco() scene {
	w, h := sceneW, sceneH
	rnd := seeded(11)
	spotCols := []rgba{rgbc(255, 255, 255), rgbc(255, 200, 240), rgbc(180, 230, 255), rgbc(255, 230, 160)}
	type spot struct {
		y, a float64
		c    int
		k    float64
	}
	var spots []spot
	for range 260 {
		spots = append(spots, spot{-1.2 + rnd.Float64()*1.95, rnd.Float64() * 6.283, rnd.IntN(4), 0.6 + rnd.Float64()*0.8})
	}
	floorCols := []rgba{rgbc(255, 70, 170), rgbc(60, 200, 255), rgbc(255, 210, 60), rgbc(150, 90, 255), rgbc(60, 230, 150)}
	ballY, ballR := h*0.20, h*0.115
	rot, sweep := 0.0, 0.0
	return &drawn{beatZoom: 0.014, body: func(c *canvas, s *snd) {
		t := s.t
		rot += (0.35 + s.bass*0.4) / 25
		sweep += (0.5 + s.bass*2.2 + s.hit()*1.5) / 25
		c.clear(rgbc(14, 10, 28))
		for k := 10; k >= 1; k-- {
			rr := h * 0.9 * float64(k) / 10
			c.oval(w/2-rr*1.6, h*0.45-rr, w/2+rr*1.6, h*0.45+rr, solid(rgbac(60, 20, 90, 8)))
		}
		floorY := h * 0.70
		for _, sd := range []struct {
			side float64
			c    rgba
		}{{-1, rgbc(255, 60, 180)}, {1, rgbc(60, 180, 255)}} {
			sx := w/2 + sd.side*w*0.52
			tx := w/2 + math.Sin(sweep*1.0+sd.side*1.3)*w*0.2 + sd.side*-w*0.05
			spread := w * (0.07 + s.bass*0.04)
			a := math.Trunc(28 + s.kick*40)
			fillPoly(c, []float64{sx, h, tx - spread, -h * 0.1, tx + spread, -h * 0.1}, sd.c.withA(a))
			fillPoly(c, []float64{sx, h, tx - spread*0.4, -h * 0.1, tx + spread*0.4, -h * 0.1}, sd.c.withA(a))
		}
		flash := 0.55 + s.kick*0.6 + s.bass*0.2
		for _, sp := range spots {
			a := sp.a + rot
			cc := math.Cos(a)
			if cc < 0.05 {
				continue
			}
			x := w/2 + math.Sin(a)*w*0.62/(0.35+0.65*cc)
			y := ballY + (sp.y+0.6)*h*0.55
			if y > floorY || x < -50 || x > w+50 {
				continue
			}
			r := (8 + 14*(1-cc)) * sp.k * 2
			al := min(1, flash) * (0.35 + 0.65*cc)
			k := spotCols[sp.c]
			c.circle(x, y, r*2.4, solid(k.withA(40*al)))
			c.circle(x, y, r, solid(k.withA(235*al)))
		}
		c.rect(0, floorY, w, h, solid(rgbc(10, 8, 20)))
		rows, cols := 6, 10
		for i := 0; i < rows; i++ {
			z0, z1 := float64(i)/float64(rows), float64(i+1)/float64(rows)
			y0, y1 := floorY+(h-floorY)*math.Pow(z0, 1.5), floorY+(h-floorY)*math.Pow(z1, 1.5)
			w0, w1 := w*(0.55+0.9*math.Pow(z0, 1.5)), w*(0.55+0.9*math.Pow(z1, 1.5))
			for j := 0; j < cols; j++ {
				u0, u1 := float64(j)/float64(cols)-0.5, float64(j+1)/float64(cols)-0.5
				b := s.band(min(1, math.Abs(u0+0.05)*1.6+float64(rows-1-i)/float64(rows)*0.35))
				on := b > 0.18+0.28*float64((i*7+j*3+int(t*2))%5)/5 || (s.hit() > 0.5 && (i+j+int(sweep*3))%3 == 0)
				k := floorCols[(i+j+int(t*1.5))%len(floorCols)]
				kk := 0.16
				if on {
					kk = 0.45 + 0.55*b
				}
				q := []float64{w/2 + u0*w0, y0, w/2 + u1*w0, y0, w/2 + u1*w1, y1, w/2 + u0*w1, y1}
				fillPoly(c, q, k.scale(kk))
				strokePoly(c, q, rgbc(30, 20, 50), true, 4)
			}
		}
		c.line(w/2, 0, w/2, ballY-ballR, 4, solid(rgbc(120, 120, 140)), true)
		for k := 8; k >= 1; k-- {
			c.circle(w/2, ballY, ballR*(1+float64(k)*0.1), solid(rgbac(200, 200, 255, math.Trunc(6+s.kick*10))))
		}
		c.circle(w/2, ballY, ballR, solid(rgbc(40, 40, 60)))
		nl, no := 12, 24
		for i := 0; i < nl; i++ {
			th0 := -math.Pi/2 + float64(i)*math.Pi/float64(nl)
			th1 := th0 + math.Pi/float64(nl)
			for j := 0; j < no; j++ {
				ph0 := float64(j)*2*math.Pi/float64(no) + rot
				ph1 := ph0 + 2*math.Pi/float64(no)
				if math.Cos((ph0+ph1)/2) <= 0 {
					continue
				}
				q := make([]float64, 0, 8)
				for _, p := range [][2]float64{{th0, ph0}, {th0, ph1}, {th1, ph1}, {th1, ph0}} {
					q = append(q, w/2+ballR*math.Cos(p[0])*math.Sin(p[1]), ballY+ballR*math.Sin(p[0]))
				}
				thm, phm := (th0+th1)/2, (ph0+ph1)/2
				nx, ny, nz := math.Cos(thm)*math.Sin(phm), math.Sin(thm), math.Cos(thm)*math.Cos(phm)
				lit := max(0, -0.5*nx-0.6*ny+0.62*nz)
				sparkle := 0.0
				if (i*31+j*17+int(t*8))%23 == 0 && s.level > 0.2 {
					sparkle = 1
				}
				vv := math.Trunc(min(255, 70+160*lit+120*sparkle))
				fillPoly(c, q, rgbc(vv, vv, min(255, vv+15)))
				strokePoly(c, q, rgbc(30, 30, 45), true, 2)
			}
		}
	}}
}

// ---------------------------------------------------------------- 4. Memphis

func rotp(pts []float64, cx, cy, a float64) []float64 {
	cc, ss := math.Cos(a), math.Sin(a)
	o := make([]float64, len(pts))
	for i := 0; i+1 < len(pts); i += 2 {
		x, y := pts[i], pts[i+1]
		o[i], o[i+1] = cx+x*cc-y*ss, cy+x*ss+y*cc
	}
	return o
}

func newMemphis() scene {
	w, h := sceneW, sceneH
	mint, pink, yellow, blue := rgbc(172, 228, 212), rgbc(247, 150, 186), rgbc(255, 214, 74), rgbc(92, 140, 245)
	lilac, coral, ink := rgbc(190, 160, 245), rgbc(255, 128, 96), rgbc(22, 20, 28)
	fills := []rgba{pink, yellow, blue, lilac, coral, mint}
	kinds := []string{"zigzag", "triangle", "rond", "demi", "plus", "vague", "confetti", "rond"}
	type sh struct {
		kind                          string
		x, y, size, rot, spin, bp, ph float64
		col                           rgba
	}
	rnd := seeded(33)
	var shapes []sh
	for i := range 20 {
		x := 0.08 + float64(i%5)*0.21 + (rnd.Float64()-0.5)*0.1
		y := 0.14 + float64(i/5)*0.24 + (rnd.Float64()-0.5)*0.1
		size := 0.06 + rnd.Float64()*0.04
		ro := rnd.Float64() * 6.28
		spin := (rnd.Float64() - 0.5) * 0.5
		k := []rgba{pink, yellow, blue, coral, lilac}[(i*2+i/5)%5]
		shapes = append(shapes, sh{kinds[i%len(kinds)], x, y, size, ro, spin, rnd.Float64(), rnd.Float64() * 6.28, k})
	}
	lw := 9.0
	return &drawn{beatZoom: 0.014, body: func(c *canvas, s *snd) {
		t := s.t
		c.clear(mint)
		c.oval(w*0.58, -h*0.25, w*1.08, h*0.6, solid(pink))
		fillPoly(c, []float64{0, h * 0.78, w * 0.45, h * 0.62, w * 0.45, h * 0.72, 0, h * 0.9}, yellow)
		for gy := 0.0; gy < h*0.45; gy += 34 {
			for gx := 0.0; gx < w*0.32; gx += 34 {
				c.circle(gx+20, gy+20, 4, solid(ink))
			}
		}
		for _, sh := range shapes {
			b := s.band(sh.bp)
			pop := 1 + s.kick*0.22 + b*0.12
			sz := sh.size * h * pop
			cx := sh.x*w + math.Sin(t*0.5+sh.ph)*18
			cy := sh.y*h + math.Cos(t*0.6+sh.ph)*14 - s.kick*18
			a := sh.rot + sh.spin*t
			switch sh.kind {
			case "zigzag":
				amp := sz * (0.35 + b*0.5)
				pts := make([]float64, 14)
				for k := range pts {
					switch {
					case k%2 == 0:
						pts[k] = (float64(k/2)/6 - 0.5) * sz * 3
					case (k/2)%2 == 1:
						pts[k] = amp
					default:
						pts[k] = -amp
					}
				}
				strokePoly(c, rotp(pts, cx, cy, a), ink, false, lw+4)
			case "vague":
				amp := sz * (0.2 + b*0.45)
				pts := make([]float64, 82)
				for k := range pts {
					i := float64(k / 2)
					if k%2 == 0 {
						pts[k] = (i/40 - 0.5) * sz * 3.2
					} else {
						pts[k] = math.Sin(i/40*4*math.Pi+t*3) * amp
					}
				}
				strokePoly(c, rotp(pts, cx, cy, a), sh.col, false, lw*2)
			case "triangle":
				q := rotp([]float64{0, -sz, sz * 0.9, sz * 0.6, -sz * 0.9, sz * 0.6}, cx, cy, a)
				fillPoly(c, q, sh.col)
				strokePoly(c, q, ink, true, lw)
			case "rond":
				c.circle(cx, cy, sz*0.7, solid(sh.col))
				c.ring(cx, cy, sz*0.7, lw, solid(ink))
				c.circle(cx, cy, sz*0.18, solid(ink))
			case "demi":
				deg := a * 180 / math.Pi
				pts := ellipse(cx-sz, cy-sz, cx+sz, cy+sz, deg, 180, true)
				fillPoly(c, pts, sh.col)
				strokePoly(c, pts, ink, true, lw)
			case "plus":
				for _, ang := range []float64{a, a + math.Pi/2} {
					q := rotp([]float64{-sz * 0.8, -sz * 0.18, sz * 0.8, -sz * 0.18, sz * 0.8, sz * 0.18, -sz * 0.8, sz * 0.18}, cx, cy, ang)
					fillPoly(c, q, sh.col)
					strokePoly(c, q, ink, true, lw)
				}
			default:
				for j := 0; j < 5; j++ {
					fj := float64(j)
					ang := a + fj*1.3
					ox, oy := math.Cos(sh.ph+fj*2.1)*sz*1.4, math.Sin(sh.ph*1.3+fj*1.7)*sz
					q := rotp([]float64{-sz * 0.45, -sz * 0.12, sz * 0.45, -sz * 0.12, sz * 0.45, sz * 0.12, -sz * 0.45, sz * 0.12}, cx+ox, cy+oy, ang)
					fillPoly(c, q, fills[j%len(fills)])
					strokePoly(c, q, ink, true, 5)
				}
			}
		}
	}}
}

// ---------------------------------------------------------------- 6. Mer japonaise

func newJapanSea() scene {
	w, h := sceneW, sceneH
	hor := math.Trunc(h * 0.42)
	paper, indigo, blue, skyBlue := rgbc(241, 232, 212), rgbc(28, 44, 96), rgbc(64, 112, 172), rgbc(120, 160, 205)
	gold, red, prussian := rgbc(214, 166, 64), rgbc(204, 52, 44), rgbc(36, 64, 120)
	rnd := seeded(7)
	var clouds [5][4]float64
	for i := range clouds {
		clouds[i] = [4]float64{rnd.Float64(), 0.08 + rnd.Float64()*0.22, 0.10 + rnd.Float64()*0.12, 0.004 + rnd.Float64()*0.008}
	}
	// Ciel « bokashi » des estampes : bleu de Prusse en haut, fondu dans le papier vers l'horizon.
	sky := paint{g: linear(0, 0, 0, hor*0.62, nil, prussian.withA(150), prussian.withA(0))}
	var fibers [260][4]float64
	for i := range fibers {
		fibers[i] = [4]float64{rnd.Float64(), rnd.Float64(), 6 + rnd.Float64()*22, rnd.Float64() * 6.28}
	}
	swell := 0.4
	return &drawn{beatZoom: 0.014, body: func(c *canvas, s *snd) {
		t := s.t
		c.clear(paper)
		c.rect(0, 0, w, hor, sky)
		fib := solid(rgbc(160, 140, 110).withA(26))
		for _, f := range fibers {
			x, y := f[0]*w, f[1]*h
			c.line(x, y, x+math.Cos(f[3])*f[2], y+math.Sin(f[3])*f[2], 1.6, fib, true)
		}
		target := 0.4 + s.bass*1.2 + s.pulse*0.4
		if target > swell {
			swell += (target - swell) * 0.1
		} else {
			swell += (target - swell) * 0.027
		}
		sx, sy := w*0.72, hor-h*0.15
		r := h * 0.12 * (1 + (swell-0.4)*0.04)
		for k := 6; k >= 1; k-- {
			c.circle(sx, sy, r*(1+float64(k)*0.08), solid(red.withA(10)))
		}
		c.circle(sx, sy, r, solid(red))
		// Mont Fuji au loin, à gauche : indigo, sommet enneigé aux pointes irrégulières.
		fx, fw, fh := w*0.2, w*0.17, h*0.16
		fillPoly(c, []float64{fx - fw, hor + 8, fx - fw*0.16, hor - fh, fx + fw*0.16, hor - fh, fx + fw, hor + 8}, indigo.withA(215))
		fillPoly(c, []float64{fx - fw*0.16, hor - fh, fx + fw*0.16, hor - fh, fx + fw*0.34, hor - fh*0.62, fx + fw*0.2, hor - fh*0.68,
			fx + fw*0.07, hor - fh*0.58, fx - fw*0.06, hor - fh*0.7, fx - fw*0.2, hor - fh*0.6, fx - fw*0.34, hor - fh*0.62}, paper)
		for _, cl := range clouds {
			cx := (math.Mod(cl[0]+t*cl[3], 1.3) - 0.15) * w
			for j := 0; j < 3; j++ {
				fj := float64(j)
				y := cl[1]*h + fj*22
				ww := cl[2] * w * (1 - fj*0.22)
				fillPoly(c, roundRect(cx-ww/2+fj*30, y-7, cx+ww/2+fj*30, y+7, 7), indigo.withA(200))
			}
		}
		c.rect(0, hor+6, w, h, solid(indigo))
		n := 17
		for k := 0; k <= n; k++ {
			fk := float64(k)
			z := (fk + 1) / float64(n+1)
			yb := hor + (h-hor)*math.Pow(z, 1.7)
			rk := 14 + 190*math.Pow(z, 1.7)
			off := 0.0
			if k%2 == 1 {
				off = rk
			}
			amp := (6 + 40*z) * swell
			for x := -2*rk + off - math.Mod(t*30*z, 2*rk); x < w+2*rk; x += 2 * rk {
				ph := x/w*6 - t*1.6 + fk*0.45
				y := yb + amp*math.Sin(ph)
				spark := s.band(0.2 + 0.7*(x/w))
				foam := skyBlue
				if spark > 0.42 {
					foam = gold
				}
				rings := []rgba{indigo, paper, blue, paper, foam, paper, indigo}
				for i, k := range rings {
					rr := rk * (1 - float64(i)/float64(len(rings)))
					below := 0.0
					if i == 0 { // le bas de la première vague bouche le trou jusqu'à la suivante
						below = rk * 0.12
					}
					c.halfDisc(x, y, rr, below, solid(k))
				}
			}
		}
		// Reflet du soleil, par-dessus les vagues : de petits traits rouges et dorés qui scintillent sous lui.
		for i := 0; i < 9; i++ {
			fi := float64(i)
			z := (fi + 1) / 10
			y := hor + 14 + (h-hor)*0.28*z
			half := r * (0.35 + 0.9*z) * (0.75 + 0.25*math.Sin(t*1.3+fi*1.7))
			k := gold
			if i%2 == 0 {
				k = red
			}
			c.line(sx-half, y, sx+half, y, 5+z*6, solid(k.withA(max(25, 120-fi*11))), true)
		}
	}}
}

// ---------------------------------------------------------------- 7. Papiers découpés

func newCutouts() scene {
	w, h := sceneW, sceneH
	blue, coral, yellow, white := rgbc(34, 62, 166), rgbc(238, 108, 78), rgbc(250, 198, 56), rgbc(246, 240, 228)
	black, green, pink := rgbc(24, 22, 30), rgbc(36, 140, 96), rgbc(236, 150, 170)
	cols := []rgba{white, coral, yellow, black, green, pink}
	type sh struct {
		kind                                  int
		x, y, size, rot, spin, ph, dx, dy, bp float64
		col                                   rgba
		jit                                   [160]float64
		lobes                                 int
	}
	rnd := seeded(21)
	var shapes []*sh
	for i := range 15 {
		kind := (i*2 + i/5) % 3
		x := 0.1 + float64(i%5)*0.2 + (rnd.Float64()-0.5)*0.1
		y := 0.17 + float64(i/5)*0.33 + (rnd.Float64()-0.5)*0.12
		size := 0.1 + rnd.Float64()*0.05
		if kind == 0 {
			size = 0.15 + rnd.Float64()*0.05
		}
		s := &sh{kind: kind, x: x, y: y, size: size, rot: rnd.Float64() * 6.28, spin: (rnd.Float64() - 0.5) * 0.24, col: cols[i%len(cols)],
			ph: rnd.Float64() * 6.28, dx: (rnd.Float64() - 0.5) * 0.008, dy: (rnd.Float64() - 0.5) * 0.006, bp: rnd.Float64()}
		for k := range s.jit {
			s.jit[k] = rnd.Float64()*2 - 1
		}
		s.lobes = 5 + rnd.IntN(4)
		shapes = append(shapes, s)
	}
	wrap := func(v float64) float64 { return math.Mod(math.Mod(v, 1.1)+1.1, 1.1) - 0.05 }
	return &drawn{beatZoom: 0.014, body: func(c *canvas, s *snd) {
		t := s.t
		c.clear(blue)
		c.rect(w*(0.58+0.02*math.Sin(t*0.1)), 0, w, h*0.55, solid(coral))
		c.rect(0, h*(0.68+0.02*math.Sin(t*0.13)), w*0.36, h, solid(yellow))
		for _, sh := range shapes {
			b := s.band(sh.bp)
			size := sh.size * (1 + b*0.22 + s.pulse*0.05)
			cx := wrap(sh.x+sh.dx*t) * w
			cy := wrap(sh.y+sh.dy*t) * h
			rot := sh.rot + sh.spin*t + math.Sin(t*0.8+sh.ph)*0.15*(0.5+s.bass)
			cr, sr := math.Cos(rot), math.Sin(rot)
			var pts []float64
			if sh.kind == 0 { // feuille d'algue
				l := size * h * 2.2
				n := 40
				pts = make([]float64, (n+1)*4)
				for k := 0; k <= n; k++ {
					u := float64(k) / float64(n)
					sway := math.Sin(u*3+t*1.4+sh.ph) * u * l * (0.08 + s.bass*0.18)
					wd := size * h * 0.42 * math.Pow(max(0, math.Sin(math.Pi*min(1, u*1.05))), 0.7) *
						(0.55 + 0.45*math.Abs(math.Sin(u*float64(sh.lobes)*math.Pi)))
					wd *= 1 + 0.04*sh.jit[k]
					py := -u*l + l/2
					for _, e := range [][2]float64{{float64(k), sway - wd}, {float64(2*n + 1 - k), sway + wd}} {
						idx, px := int(e[0]), e[1]
						pts[idx*2], pts[idx*2+1] = cx+px*cr-py*sr, cy+px*sr+py*cr
					}
				}
			} else {
				n := 120
				pts = make([]float64, n*2)
				for k := 0; k < n; k++ {
					th := float64(k) * 2 * math.Pi / float64(n)
					var f, kk float64
					if sh.kind == 1 {
						f = 0.45 + 0.55*math.Pow(math.Abs(math.Cos(th*float64(sh.lobes)/2)), 1.6)
						kk = 0.8
					} else {
						f = 0.75 + 0.22*math.Sin(th*3+sh.ph) + 0.12*math.Sin(th*float64(sh.lobes)+t*0.6)
						kk = 0.75
					}
					r := size * h * kk * f * (1 + 0.025*sh.jit[k])
					pts[k*2], pts[k*2+1] = cx+math.Cos(th+rot)*r, cy+math.Sin(th+rot)*r
				}
			}
			fillPoly(c, pts, sh.col)
		}
	}}
}

// ---------------------------------------------------------------- 10. Méduses

func newJellyfish() scene {
	w, h := sceneW, sceneH
	rnd := seeded(41)
	jcols := []rgba{rgbc(255, 120, 220), rgbc(120, 220, 255), rgbc(190, 140, 255), rgbc(120, 255, 210)}
	type jelly struct {
		x, y, r           float64
		col               rgba
		ph, bp, sp, depth float64
	}
	var jellies []*jelly
	for range 20 {
		d := 0.35 + 0.65*rnd.Float64()
		j := &jelly{x: rnd.Float64(), y: rnd.Float64() * 1.3, r: (0.03 + rnd.Float64()*0.035) * d}
		j.col = jcols[rnd.IntN(4)]
		j.ph, j.bp = rnd.Float64()*6.28, rnd.Float64()*0.6
		j.sp, j.depth = (0.012+rnd.Float64()*0.018)*(0.5+0.5*d), d
		jellies = append(jellies, j)
	}
	sort.SliceStable(jellies, func(a, b int) bool { return jellies[a].depth < jellies[b].depth })
	var plank [120][3]float64
	for i := range plank {
		plank[i] = [3]float64{rnd.Float64(), rnd.Float64(), rnd.Float64() * 6.28}
	}
	sea := paint{g: linear(0, 0, 0, h, nil, rgbc(10, 60, 110), rgbc(2, 8, 26))}
	return &drawn{beatZoom: 0.014, body: func(c *canvas, s *snd) {
		t := s.t
		c.rect(0, 0, w, h, sea)
		for k := 0; k < 6; k++ {
			fk := float64(k)
			x0 := w*(0.1+fk*0.17) + math.Sin(t*0.2+fk)*w*0.04
			ww := w * 0.03
			fillPoly(c, []float64{x0 - ww, 0, x0 + ww, 0, x0 + ww*4 + w*0.1, h, x0 - ww*2 + w*0.1, h}, rgbac(150, 220, 255, 10))
		}
		for _, pl := range plank {
			a := 60 + 120*max(0, math.Sin(t*1.5+pl[2]*7))*(0.5+s.level)
			y := math.Mod(math.Mod(pl[1]-t*0.01, 1)+1, 1) * h
			c.circle((pl[0]+0.01*math.Sin(t*0.3+pl[2]))*w, y, 3, solid(rgbac(200, 255, 240, math.Trunc(min(255, a)))))
		}
		for _, j := range jellies {
			b := s.band(j.bp)
			beat := 0.5 + 0.5*math.Sin(t*2.4+j.ph)
			squeeze := beat*0.18 + s.kick*0.15 + b*0.12
			j.y -= (j.sp * (0.4 + squeeze*3)) / 25
			if j.y < -0.2 {
				j.y += 1.4
			}
			cx, cy := (j.x+0.03*math.Sin(t*0.4+j.ph))*w, j.y*h
			r := j.r * h
			rw, rh := r*(1-squeeze*0.35), r*(0.75+squeeze*0.25)
			glow := (0.55 + b*0.6 + s.pulse*0.2) * (0.45 + 0.55*j.depth)
			for k := 0; k < 7; k++ {
				fk := float64(k)
				ox := (fk/6 - 0.5) * rw * 1.5
				pts := make([]float64, 32)
				for i := range pts {
					u := float64(i/2) / 15
					if i%2 == 0 {
						pts[i] = cx + ox + math.Sin(u*5+t*2.2+fk+j.ph)*r*0.18*u
					} else {
						pts[i] = cy + rh*0.2 + u*r*(2.2+0.4*math.Sin(t+fk))
					}
				}
				strokePoly(c, pts, j.col.withA(110*min(1, glow)), false, 2+2*j.depth)
			}
			for k := 6; k >= 1; k-- {
				rr := 1 + float64(k)*0.22
				c.oval(cx-rw*rr, cy-rh*rr, cx+rw*rr, cy+rh*0.35*rr, solid(j.col.withA(8*glow)))
			}
			dome := ellipse(cx-rw, cy-rh, cx+rw, cy+rh, 180, 180, false)
			fillPoly(c, dome, j.col.withA(90*min(1, glow)))
			rim := rgbac(min(255, j.col.R+60), min(255, j.col.G+60), min(255, j.col.B+60), math.Trunc(230*(0.5+0.5*j.depth)))
			strokePoly(c, dome, rim, false, 2+4*j.depth)
			c.oval(cx-rw*0.35, cy-rh*0.55, cx+rw*0.35, cy-rh*0.1, solid(rgbac(255, 255, 255, math.Trunc(70*min(1, glow)))))
		}
		for k := 0; k < 18; k++ {
			fk := float64(k)
			bx := math.Mod(fk*0.137+0.02*math.Sin(t+fk), 1) * w
			by := h - math.Mod(t*(0.05+float64(k%4)*0.02)+fk*0.31, 1.1)*h
			c.ring(bx, by, 5+float64(k%3)*4, 3, solid(rgbac(200, 240, 255, 150)))
		}
	}}
}
