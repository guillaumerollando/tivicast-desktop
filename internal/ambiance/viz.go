package ambiance

import (
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
)

// Les visualiseurs de musique (le thème « Visualiseur »), repris un à un du téléphone (Visualizer.kt, VizScenes.kt,
// VizShaders.kt) : même mouvement, mêmes couleurs, même façon de suivre le son. Le téléphone les dessine avec sa carte
// graphique ; ici le processeur les dessine en 1280 × 720 (les scènes calculées point par point, plus petit encore),
// agrandis ensuite en 1920 × 1080.

const (
	vizW = 1280
	vizH = 720
	fW   = float64(W)
	fH   = float64(H)
)

// snd : ce qu'une scène sait du son à l'instant de l'image.
type snd struct {
	t, bass, pulse, kick, level, hue float64
	beatAge                          float64
	soft                             [bands]float64
}

// hit : 1 au battement, puis retombe en un quart de seconde environ.
func (s *snd) hit() float64 { return math.Exp(-s.beatAge * 5) }

// band : spectre adouci à la position pos (0 = grave, 1 = aigu), interpolé entre deux bandes.
func (s *snd) band(pos float64) float64 {
	q := clampf(pos, 0, 1) * 0.85 * (bands - 1)
	i0 := min(int(q), bands-2)
	fr := q - float64(i0)
	return s.soft[i0]*(1-fr) + s.soft[i0+1]*fr
}

// scene : une scène de visualiseur (dessinée ou calculée point par point).
type scene interface {
	draw(v *visualizer, frame *image.RGBA, s *snd)
}

type visualizer struct {
	mu       sync.Mutex
	playlist []string
	index    int
	shownAt  float64 // secondes (horloge de la vidéo)
	accent   rgba
	autoMs   int64

	buf *image.RGBA // la toile 1280 × 720
	cv  *canvas

	smooth, peaks [bands]float64
	soft          [bands]float64
	bass, level   float64
	phase         float64
	bassAvg       float64
	pulse, kick   float64
	hue           float64
	hueReady      bool
	hueNow        float64
	centroidSm    float64
	colA, colB    rgba
	bgBass        float64
	t             float64 // secondes depuis le début
	snd           snd
	scenes        map[string]scene

	rnd       *rand.Rand
	stars     [][3]float64
	waveAmp   [6]float64
	ringV     [8]float64
	ringKick  float64
	lightsPos [6][4]float64
	mandalaT  float64
	path      Path

	tunnelS, tunSpeed, tunSpin, tunSpinSpeed, tunPrevKick, tunSparkAcc, tunNoRing float64
	tunSm                                                                         [bands]float64
	sparks                                                                        map[int64]float64
	litRings                                                                      map[int]float64
	tunRnd                                                                        *rand.Rand

	grooveZ, grooveT float64
	grooveBuf        *image.RGBA
}

func newVisualizer(accent uint32) *visualizer {
	v := &visualizer{playlist: []string{"BARS"}, accent: col(accent), autoMs: 60000, centroidSm: 0.4,
		scenes: map[string]scene{}, rnd: rand.New(rand.NewPCG(1, 2)), tunSpeed: 0.08, tunSpinSpeed: 0.005,
		sparks: map[int64]float64{}, litRings: map[int]float64{}, tunRnd: rand.New(rand.NewPCG(5, 5))}
	v.buf = image.NewRGBA(image.Rect(0, 0, vizW, vizH))
	v.cv = newCanvas(v.buf, fW)
	v.colA, v.colB = v.accent, v.accent
	for range 420 {
		v.stars = append(v.stars, [3]float64{v.rf(-1, 1), v.rf(-1, 1), v.rf(0.05, 1)})
	}
	for i := range v.lightsPos {
		v.lightsPos[i] = [4]float64{v.rf(0.15, 0.85), v.rf(0.2, 0.8), v.rf(0, 6.28), v.rf(0.05, 0.12)}
	}
	return v
}

func (v *visualizer) rf(a, b float64) float64 { return a + (b-a)*v.rnd.Float64() }

// setPlaylist : les visualiseurs choisis ; on repart du style affiché s'il y est encore.
func (v *visualizer) setPlaylist(list []string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(list) == 0 {
		list = []string{"BARS"}
	}
	cur := v.playlist[v.index%len(v.playlist)]
	v.index = max(0, slices.Index(list, cur))
	v.playlist = slices.Clone(list)
}

func (v *visualizer) current() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.playlist[v.index%len(v.playlist)]
}

// next : passe tout de suite au visualiseur suivant de la liste.
func (v *visualizer) next() {
	v.mu.Lock()
	v.index = (v.index + 1) % len(v.playlist)
	v.shownAt = v.t
	v.mu.Unlock()
}

// pal : couleur de la palette du moment : t de 0 (teinte principale) à 1 (140° plus loin), vive et lumineuse.
func (v *visualizer) pal(t float64) rgba { return hsv(v.hueNow+t*140, 0.72, 1) }

// draw dessine l'image de l'instant t (secondes de la vidéo) dans frame (1920 × 1080).
func (v *visualizer) draw(frame *image.RGBA, f *SpecFrame, t float64) {
	v.t = t
	dt := 1.0 / 25
	n := bands
	band := func(i int) float64 {
		if f == nil {
			return 0
		}
		return float64(f.Bands[i])
	}
	for i := 0; i < n; i++ {
		x := band(i)
		if x > v.smooth[i] {
			v.smooth[i] += (x - v.smooth[i]) * 0.6
		} else {
			v.smooth[i] -= (v.smooth[i] - x) * 0.18
		}
		v.peaks[i] = max(v.smooth[i], v.peaks[i]-0.012)
	}
	b := (v.smooth[0] + v.smooth[1] + v.smooth[2] + v.smooth[3] + v.smooth[4]) / 5
	if b > v.bass {
		v.bass += (b - v.bass) * 0.5
	} else {
		v.bass -= (v.bass - b) * 0.12
	}
	lvl := 0.0
	if f != nil {
		lvl = float64(f.Level)
	}
	v.level += (lvl - v.level) * 0.2
	v.phase += dt * (0.4 + v.bass*2.5)
	// Battement (« kick ») : les basses passent nettement au-dessus de leur moyenne récente.
	raw := (band(0) + band(1) + band(2) + band(3) + band(4)) / 5
	v.bassAvg += (raw - v.bassAvg) * 0.04
	v.kick = max(v.kick*0.86, clampf((raw-v.bassAvg*1.18)*4, 0, 1))
	if v.kick > v.pulse {
		v.pulse += (v.kick - v.pulse) * 0.3
	} else {
		v.pulse += (v.kick - v.pulse) * 0.08
	}
	// Couleurs vivantes : la teinte de départ dérive doucement, saute un peu à chaque battement, et penche vers le
	// chaud (basses) ou le froid (aigus) selon où se trouve l'énergie du son.
	var num, den float64
	for i := 0; i < n; i++ {
		num += v.smooth[i] * float64(i)
		den += v.smooth[i]
	}
	centroid := 0.5
	if den > 0.01 {
		centroid = num / den / float64(n)
	}
	if !v.hueReady {
		v.hue, v.hueReady = hueOf(v.accent), true
	}
	v.hue = math.Mod(v.hue+dt*4+v.kick*1.2, 360)
	v.centroidSm += (centroid - v.centroidSm) * 0.05
	v.hueNow = v.hue + (v.centroidSm-0.4)*120
	v.colA, v.colB = v.pal(0), v.pal(1)
	second := v.colB
	v.mu.Lock()
	if len(v.playlist) > 1 && (t-v.shownAt)*1000 >= float64(max(10000, v.autoMs)) {
		v.index = (v.index + 1) % len(v.playlist)
		v.shownAt = t
	}
	st := v.playlist[v.index%len(v.playlist)]
	v.mu.Unlock()

	c := v.cv
	c.s, c.ox, c.oy, c.clip = float64(vizW)/fW, 0, 0, nil
	switch st {
	case "BARS", "CIRCLE", "WAVE", "HILLS", "STARS", "RINGS", "TUNNEL", "MANDALA", "LIGHTS":
		v.background(second)
		switch st {
		case "BARS":
			v.bars(second)
		case "CIRCLE":
			v.circle(second)
		case "WAVE":
			v.wave()
		case "HILLS":
			v.hills()
		case "STARS":
			v.starfield(second)
		case "RINGS":
			v.rings()
		case "TUNNEL":
			v.tunnel()
		case "MANDALA":
			v.mandala()
		case "LIGHTS":
			v.lights()
		}
		upscale(frame, v.buf)
	case "GROOVY":
		v.groovy(frame)
	default:
		v.softSpectrum()
		if v.kick > 0.5 && v.snd.kick <= 0.5 {
			v.snd.beatAge = 0
		} else {
			v.snd.beatAge += dt
		}
		v.snd.t, v.snd.bass, v.snd.pulse, v.snd.kick = t, v.bass, v.pulse, v.kick
		v.snd.level, v.snd.hue = v.level, math.Mod(math.Mod(v.hueNow, 360)+360, 360)
		v.snd.soft = v.soft
		sc, ok := v.scenes[st]
		if !ok {
			sc = makeScene(st)
			v.scenes[st] = sc
		}
		if sc == nil {
			v.background(second)
			v.lights()
			upscale(frame, v.buf)
			return
		}
		sc.draw(v, frame, &v.snd)
	}
}

// background : noir bleuté, avec une lueur de la couleur de l'appli qui respire avec les basses (très lissées).
func (v *visualizer) background(second rgba) {
	c := v.cv
	c.clear(col(0xFF07080C))
	v.bgBass += (v.bass - v.bgBass) * 0.04
	g := radial(fW/2, fH*0.55, fW*(0.55+v.bgBass*0.25), []float64{0, 0.55, 1},
		v.colA.withA(40+70*v.bgBass), second.withA(18), rgba{})
	c.fillAll(paint{g: g})
}

// 1. Barres : le spectre en colonnes arrondies, dégradé, reflet au sol, crêtes.
func (v *visualizer) bars(second rgba) {
	c := v.cv
	floor := fH * 0.64
	gap := 10.0
	n := float64(bands)
	bw := (fW - 240 - gap*(n-1)) / n
	g := paint{g: linear(0, floor-fH*0.55, 0, floor, nil, second, v.colA)}
	for i := 0; i < bands; i++ {
		x := 120 + float64(i)*(bw+gap)
		h := 8 + v.smooth[i]*fH*0.55
		c.fill(poly(roundRect(x, floor-h, x+bw, floor, bw/2), true), g)
	}
	r := paint{g: linear(0, floor, 0, floor+fH*0.2, nil, v.colA.withA(90), rgba{})}
	for i := 0; i < bands; i++ {
		x := 120 + float64(i)*(bw+gap)
		h := (8 + v.smooth[i]*fH*0.55) * 0.35
		c.fill(poly(roundRect(x, floor+6, x+bw, floor+6+h, bw/2), true), r)
	}
	for i := 0; i < bands; i++ {
		x := 120 + float64(i)*(bw+gap)
		y := floor - 8 - v.peaks[i]*fH*0.55
		c.fill(poly(roundRect(x, y-14, x+bw, y-6, 4), true), solid(rgbc(255, 255, 255)))
	}
}

// 2. Cercle : les bandes en rayons autour d'un disque qui bat avec les basses.
func (v *visualizer) circle(second rgba) {
	c := v.cv
	cx, cy := fW/2, fH*0.46
	r := 150 + v.bass*70 + v.pulse*45
	c.glowDisc(cx, cy, r, v.colA.withA(150))
	c.circle(cx, cy, r*0.92, paint{g: radial(cx, cy, r, nil, second.withA(220), v.colA.withA(230))})
	rays := bands * 2
	for k := 0; k < rays; k++ {
		i := k
		if k >= bands {
			i = rays - 1 - k
		}
		a := float64(k)/float64(rays)*2*math.Pi - math.Pi/2 + v.phase*0.25
		l := 16 + math.Pow(v.smooth[i], 0.8)*360 + v.kick*50
		ca, sa := math.Cos(a), math.Sin(a)
		c.line(cx+ca*(r+18), cy+sa*(r+18), cx+ca*(r+18+l), cy+sa*(r+18+l), 13, solid(v.pal(float64(i)/bands)), true)
	}
}

// 3. Onde : des rubans lumineux qui ondulent (un par partie du spectre), effilés sur les bords.
func (v *visualizer) wave() {
	c := v.cv
	mid := fH * 0.44
	R := len(v.waveAmp)
	for k := 0; k < R; k++ {
		i0, i1 := k*bands/R, (k+1)*bands/R
		x := 0.0
		for i := i0; i < i1; i++ {
			x += v.smooth[i]
		}
		x /= float64(i1 - i0)
		if x > v.waveAmp[k] {
			v.waveAmp[k] += (x - v.waveAmp[k]) * 0.45
		} else {
			v.waveAmp[k] += (x - v.waveAmp[k]) * 0.12
		}
	}
	t := v.t
	steps := 160
	for k := R - 1; k >= 0; k-- {
		fk := float64(k)
		freq := 1.2 + fk*0.7
		speed := 0.7 + fk*0.45
		amp := fH * (0.03 + math.Sqrt(v.waveAmp[k])*(0.40-fk*0.035) + v.kick*0.05)
		cl := v.pal(fk / float64(R-1))
		v.path.reset()
		for i := 0; i <= steps; i++ {
			u := float64(i) / float64(steps)
			x := fW*0.04 + fW*0.92*u
			env := math.Sin(math.Pi * u)
			y := mid + env*env*amp*math.Sin(u*freq*2*math.Pi+t*speed+v.phase*0.6+fk)
			v.path.lineTo(x, y)
		}
		c.stroke(&v.path, 18+v.waveAmp[k]*20, solid(cl.withA(70)), true)
		c.stroke(&v.path, 4+v.waveAmp[k]*4, solid(mixc(cl, rgbc(255, 255, 255), 0.35).withA(235)), true)
	}
}

// 4. Collines : trois crêtes de spectre lissées, superposées, qui ondulent doucement.
func (v *visualizer) hills() {
	c := v.cv
	for l := 2; l >= 0; l-- {
		fl := float64(l)
		v.path.reset()
		base := fH * (0.78 + fl*0.06)
		v.path.moveTo(0, fH)
		v.path.lineTo(0, base)
		px, py := 0.0, base
		for i := 0; i <= bands; i++ {
			x := fW * float64(i) / bands
			idx := min(bands-1, (i+l*5)%bands)
			val := math.Sqrt(v.smooth[idx]) * (1 - fl*0.2)
			y := base - val*fH*(0.45-fl*0.06) - math.Sin(v.phase+float64(i)*0.35+fl)*18
			v.path.quadTo(px, py, (px+x)/2, (py+y)/2)
			px, py = x, y
		}
		v.path.lineTo(fW, py)
		v.path.lineTo(fW, fH)
		v.path.close()
		g := linear(0, base-fH*0.45, 0, fH, nil, mixc(v.pal(fl/2), rgbc(255, 255, 255), 0.15).withA(255-fl*40),
			mixc(v.colA, col(0xFF07080C), 0.85))
		c.fill(&v.path, paint{g: g})
	}
}

// 5. Étoiles : un voyage dans les étoiles, plus vite sur les basses ; les aigus les font scintiller.
func (v *visualizer) starfield(second rgba) {
	c := v.cv
	cx, cy := fW/2, fH/2
	speed := 0.004 + v.bass*0.05
	treble := (v.smooth[bands-8] + v.smooth[bands-6] + v.smooth[bands-4]) / 3
	for i := range v.stars {
		s := &v.stars[i]
		z0 := s[2]
		s[2] -= speed
		if s[2] <= 0.02 {
			*s = [3]float64{v.rf(-1, 1), v.rf(-1, 1), 1}
			continue
		}
		k, k0 := 0.5/s[2], 0.5/z0
		x, y := cx+s[0]*fW*k, cy+s[1]*fH*k
		x0, y0 := cx+s[0]*fW*k0, cy+s[1]*fH*k0
		if x < 0 || x > fW || y < 0 || y > fH {
			continue
		}
		bright := clampf(0.25+(1-s[2])*(0.9+treble*0.6), 0, 1)
		other := v.colA
		if s[0] <= 0 {
			other = second
		}
		c.line(x0, y0, x, y, 2+(1-s[2])*6, solid(mixc(rgbc(255, 255, 255), other, 0.35).withA(bright*255)), true)
	}
	c.glowDisc(cx, cy, 60+v.bass*90, v.colA.withA(60+v.bass*120))
}

// 6. Anneaux : des cercles concentriques, chacun nourri par une partie du spectre, avec sa propre inertie.
func (v *visualizer) rings() {
	c := v.cv
	cx, cy := fW/2, fH/2
	groups := 8
	if v.kick > v.ringKick {
		v.ringKick += (v.kick - v.ringKick) * 0.3
	} else {
		v.ringKick += (v.kick - v.ringKick) * 0.07
	}
	for g := 0; g < groups; g++ {
		x := 0.0
		for i := g * bands / groups; i < (g+1)*bands/groups; i++ {
			x += v.smooth[i]
		}
		x /= float64(bands / groups)
		if x > v.ringV[g] {
			v.ringV[g] += (x - v.ringV[g]) * 0.22
		} else {
			v.ringV[g] += (x - v.ringV[g]) * 0.07
		}
		e := v.ringV[g]
		fg := float64(g)
		r := 50 + fg*60 + e*130 + v.ringKick*(50-fg*4) + math.Sin(v.phase*1.3+fg)*8
		c.ring(cx, cy, r, 5+e*36+v.ringKick*6, solid(v.pal(fg/float64(groups-1)).withA(90+e*165)))
	}
	c.glowDisc(cx, cy, 40+v.bass*40, rgbc(255, 255, 255).withA(40+v.bass*160))
}

// 7. Lumières : de grandes taches de lumière douces qui dérivent lentement ; chacune s'allume avec une partie du
// spectre. Le plus calme.
func (v *visualizer) lights() {
	c := v.cv
	t := v.t
	n := len(v.lightsPos)
	for k, l := range v.lightsPos {
		i0, i1 := k*bands/n, (k+1)*bands/n
		x := 0.0
		for i := i0; i < i1; i++ {
			x += v.smooth[i]
		}
		x /= float64(i1 - i0)
		px := fW * (l[0] + 0.12*math.Sin(t*l[3]+l[2]))
		py := fH * (l[1] + 0.10*math.Cos(t*l[3]*1.3+l[2]))
		r := fH * (0.28 + x*0.25)
		cl := v.pal(float64(k) / float64(n-1))
		g := radial(px, py, r, []float64{0, 0.5, 1}, cl.withA(50+x*150), cl.withA(20+x*50), rgba{})
		c.circle(px, py, r, paint{g: g})
	}
}

func tunnelX(s float64) float64 { return math.Sin(s*0.16)*1.5 + math.Sin(s*0.07)*0.9 }
func tunnelY(s float64) float64 { return math.Cos(s*0.12)*0.8 + math.Sin(s*0.05)*0.5 }

// softSpectrum : spectre adouci entre bandes voisines (des formes souples, pas hérissées par les aigus).
func (v *visualizer) softSpectrum() {
	for i := 0; i < bands; i++ {
		var sum, w float64
		for j := -3; j <= 3; j++ {
			if k := i + j; k >= 0 && k < bands {
				q := 4 - math.Abs(float64(j))
				sum += v.smooth[k] * q
				w += q
			}
		}
		v.soft[i] = sum / w
	}
}

// 8. Tunnel : on file dans un tunnel qui prend des virages, aux parois de points lumineux qui défilent ; étincelles
// au battement, anneau de lumière sur une basse forte, brouillard au loin.
func (v *visualizer) tunnel() {
	c := v.cv
	v.softSpectrum()
	n := bands
	for i := 0; i < n; i++ {
		x := v.soft[i]
		if x > v.tunSm[i] {
			v.tunSm[i] += (x - v.tunSm[i]) * 0.16
		} else {
			v.tunSm[i] += (x - v.tunSm[i]) * 0.04
		}
	}
	sc := fW / 1280
	target := 0.06 + v.bass*0.14 + v.pulse*0.05
	v.tunSpeed += (target - v.tunSpeed) * 0.05
	v.tunnelS += v.tunSpeed
	treble := 0.0
	for i := n * 2 / 3; i < n; i++ {
		treble += v.tunSm[i]
	}
	treble /= float64(n - n*2/3)
	v.tunSpinSpeed += ((0.004 + treble*0.02) - v.tunSpinSpeed) * 0.03
	v.tunSpin += v.tunSpinSpeed
	s0 := v.tunnelS
	x0, y0 := tunnelX(s0), tunnelY(s0)
	f := 620 * sc
	step := 0.5
	first := math.Ceil(s0/step) * step
	cols := 16
	margin := 60 * sc
	beat := v.kick > 0.5 && v.tunPrevKick <= 0.5
	v.tunPrevKick = v.kick
	firstIdx := int(math.Round(first / step))
	if beat {
		for range 18 {
			ring := firstIdx + 2 + v.tunRnd.IntN(22)
			v.sparks[int64(ring)*64+int64(v.tunRnd.IntN(cols))] = 1
		}
		if v.bass > 0.35 {
			v.litRings[firstIdx+26] = 1
		}
	}
	energy := 0.0
	for i := 0; i < n; i++ {
		energy += v.tunSm[i]
	}
	energy /= float64(n)
	v.tunSparkAcc += (4 + energy*22 + treble*14) / 25
	for v.tunSparkAcc >= 1 {
		v.tunSparkAcc--
		key := int64(firstIdx+2+v.tunRnd.IntN(24))*64 + int64(v.tunRnd.IntN(cols))
		v.sparks[key] = max(v.sparks[key], 0.55+v.tunRnd.Float64()*0.45)
	}
	v.tunNoRing += 1.0 / 25
	if len(v.litRings) == 0 && v.tunNoRing > 2.5 && energy > 0.2 {
		v.litRings[firstIdx+26] = 0.8
	}
	if len(v.litRings) > 0 {
		v.tunNoRing = 0
	}
	for k, x := range v.sparks {
		x *= 0.93
		if x < 0.04 || int(k/64) < firstIdx {
			delete(v.sparks, k)
		} else {
			v.sparks[k] = x
		}
	}
	for k, x := range v.litRings {
		x *= 0.985
		if x < 0.04 || k < firstIdx {
			delete(v.litRings, k)
		} else {
			v.litRings[k] = x
		}
	}
	white := rgbc(255, 244, 220)
	for k := 29; k >= 0; k-- {
		sw := first + float64(k)*step
		idx := firstIdx + k
		d := sw - s0 + 0.3
		fog := math.Pow(max(0, 1-d/15), 1.4)
		if fog < 0.02 {
			continue
		}
		x := fW/2 + (tunnelX(sw)-x0)*f/d
		y := fH*0.47 + (tunnelY(sw)-y0)*f/d
		r := f / d
		lit := v.litRings[idx]
		for j := 0; j < cols; j++ {
			th := float64(j)*2*math.Pi/float64(cols) + v.tunSpin
			u := math.Abs(float64(j)/float64(cols)*2 - 1)
			band := v.tunSm[min(n-1, max(0, int(u*0.85*float64(n-1))))]
			rr := r * (1 - band*0.08)
			px, py := x+math.Cos(th)*rr, y+math.Sin(th)*rr
			if px < -margin || px > fW+margin || py < -margin || py > fH+margin {
				continue
			}
			spark := v.sparks[int64(idx)*64+int64(j)]
			glow := max(spark, lit*0.8)
			sz := max(1.5, 9/d*(0.8+band*0.5+glow*1.6)) * sc
			cl := v.pal(u*0.6 + float64(idx%12)/12*0.5)
			al := fog * (0.55 + band*0.35)
			c.circle(px, py, sz*2.2, solid(cl.withA(al*60)))
			c.circle(px, py, sz, solid(cl.withA(al*235)))
			if glow > 0.05 {
				c.circle(px, py, sz*5, solid(cl.withA(fog*glow*90)))
				c.circle(px, py, sz*2.6, solid(mixc(rgbc(255, 255, 255), cl, 0.35).withA(fog*glow*150)))
				c.circle(px, py, sz*1.1, solid(white.withA(fog*glow*255)))
			}
		}
	}
}

// 9. Mandala : une rosace à huit branches dont chaque pétale suit une partie du spectre ; elle respire et ondule
// comme une fleur dans l'eau.
func (v *visualizer) mandala() {
	c := v.cv
	t := v.t
	v.softSpectrum()
	n := bands
	cx, cy := fW/2+math.Sin(t*0.21)*18, fH*0.46+math.Cos(t*0.17)*12
	sym := 8.0
	layers := 5
	v.mandalaT += (1.0 / 25) * (0.05 + v.bass*0.12)
	breath := 1 + math.Sin(t*0.6)*0.04 + v.pulse*0.06
	for l := layers - 1; l >= 0; l-- {
		fl := float64(l)
		base := (70 + fl*62) * breath
		dir := 1.0
		if l%2 != 0 {
			dir = -0.8
		}
		spin := v.mandalaT*dir*(1+fl*0.15) + math.Sin(t*0.25+fl)*0.12
		twist := math.Sin(t*0.33+fl*0.9) * 0.22
		v.path.reset()
		steps := 240
		for i := 0; i <= steps; i++ {
			th := float64(i) * 2 * math.Pi / float64(steps)
			u := math.Mod(th*sym/(2*math.Pi), 1)
			if u > 0.5 {
				u = 1 - u
			}
			u *= 2
			pos := clampf((u*0.8+fl*0.05)*float64(n-1), 0, float64(n-1))
			i0 := min(int(pos), n-2)
			fr := pos - float64(i0)
			band := v.soft[i0]*(1-fr) + v.soft[i0+1]*fr
			sway := math.Sin(th*sym+t*(0.7+fl*0.15)+fl) * (8 + band*14)
			ripple := math.Sin(th*sym*2-t*1.1+fl*1.7) * (3 + band*6)
			swell := math.Sin(th*3+t*0.4+fl*2.1) * (6 + fl*3)
			rr := base*(1+band*(0.5+fl*0.05)) + sway + ripple + swell
			a := th + spin + twist*(rr/300)
			v.path.lineTo(cx+math.Cos(a)*rr, cy+math.Sin(a)*rr)
		}
		v.path.close()
		cl := v.pal(fl/float64(layers-1) + math.Sin(t*0.2+fl)*0.1)
		c.fill(&v.path, solid(cl.withA(30+math.Trunc(v.bass*30))))
		c.stroke(&v.path, 3+v.bass*3, solid(mixc(cl, rgbc(255, 255, 255), 0.25).withA(200)), true)
	}
	c.glowDisc(cx, cy, 36+v.pulse*26+math.Sin(t*0.8)*6, rgbc(255, 255, 255).withA(80+v.bass*110))
}

// Couleurs de l'affiche groovy : rose, pervenche, turquoise, jaune, orange ; et l'encre des contours.
var (
	groovePal = [5][3]float64{{0.910, 0.478, 0.675}, {0.502, 0.580, 0.941}, {0.424, 0.745, 0.706}, {0.957, 0.745, 0.204}, {0.886, 0.518, 0.173}}
	grooveInk = [3]float64{0.141, 0.102, 0.180}
)

func smoothstep(e0, e1, x float64) float64 {
	t := clampf((x-e0)/(e1-e0), 0, 1)
	return t * t * (3 - 2*t)
}

func fract(x float64) float64 { return x - math.Floor(x) }

func mix3(a, b [3]float64, t float64) (float64, float64, float64) {
	return a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t
}

// 10. Groovy : un soleil années 70, langues de couleur cernées d'encre qui ondulent et s'écoulent vers soi pendant
// qu'on plonge dedans, sans fin (même formule que la carte graphique du téléphone, contours lissés).
func (v *visualizer) groovy(frame *image.RGBA) {
	tau := 2 * math.Pi
	v.grooveZ = math.Mod(v.grooveZ+(0.22+v.bass*0.55+v.pulse*0.2)/25, tau)
	v.grooveT = math.Mod(v.grooveT+1.0/25, 5*tau)
	amp := 0.32 + v.bass*0.25 + v.pulse*0.15
	sun := 0.10 + v.bass*0.025 + v.pulse*0.02
	z, t := v.grooveZ, v.grooveT
	if v.grooveBuf == nil {
		v.grooveBuf = image.NewRGBA(image.Rect(0, 0, 960, 540))
	}
	b := v.grooveBuf
	rw, rh := float64(b.Rect.Dx()), float64(b.Rect.Dy())
	pxw := 2 / rh
	pixels(b, func(x, y float64) (float64, float64, float64) {
		px, py := (x-rw*0.5)/(rh*0.5), (y-rh*0.47)/(rh*0.5)
		r := math.Hypot(px, py)
		if r < sun+pxw {
			e := smoothstep(sun-0.012-pxw, sun-0.012+pxw, r)
			return mix3(groovePal[4], grooveInk, e)
		}
		u := math.Log(r) - z
		th := math.Atan2(py, px)
		s := (th+amp*math.Sin(3*u-t*0.8)+0.18*math.Sin(7*u+2*th+t))*10/tau + 0.35*math.Sin(5*u+3*th)
		f := fract(s)
		w := 0.07 + 0.03*(1-min(1, r))
		e := 1.6 * 10 / tau * pxw / r
		edge := min(f, 1-f)
		ink := 1 - smoothstep(w-e, w+e, edge)
		k := int(math.Mod(math.Floor(s), 5))
		if k < 0 {
			k += 5
		}
		return mix3(groovePal[k], grooveInk, ink)
	})
	upscale(frame, b)
}
