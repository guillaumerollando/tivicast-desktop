package ambiance

import (
	"bufio"
	"context"
	"errors"
	"io"
	"math"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Le son de l'ambiance : la radio (ou « Ma musique ») est décodée par FFmpeg en PCM 48 kHz stéréo, gardé dans une
// petite réserve ; à chaque image de la vidéo, la boucle d'images en prend exactement 1/25 s (silence si la réserve est
// vide) et l'envoie à l'encodeur avec l'image. Image et son restent ainsi calés à l'échantillon près, et le visualiseur
// dessine le son de l'instant même où on l'entend.

const (
	rate       = 48000
	fps        = 25
	perFrame   = rate / fps // échantillons (par voie) par image
	reserveMax = rate * 2   // au plus 2 s d'avance : au-delà, le décodeur attend
	primeAt    = rate / 2   // après un manque, on attend 0,5 s de son avant de reprendre
)

// pcm : la réserve de son (échantillons stéréo entrelacés).
type pcm struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    []int16
	r, n   int // début et nombre d'échantillons (par voie × 2)
	primed bool
	closed bool
}

func newPCM() *pcm {
	p := &pcm{buf: make([]int16, reserveMax*2+perFrame*4)}
	p.cond = sync.NewCond(&p.mu)
	return p
}

// write range le son décodé ; attend tant que la réserve est pleine (le décodeur ralentit, la radio aussi).
func (p *pcm) write(ctx context.Context, s []int16) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(s) > 0 {
		for p.n >= reserveMax*2 && !p.closed && ctx.Err() == nil {
			p.cond.Wait()
		}
		if p.closed || ctx.Err() != nil {
			return context.Canceled
		}
		k := min(len(s), len(p.buf)-p.n)
		for i := 0; i < k; i++ {
			p.buf[(p.r+p.n+i)%len(p.buf)] = s[i]
		}
		p.n += k
		s = s[k:]
	}
	return nil
}

// read remplit out (une image de son) ; du silence quand la réserve est vide ou se remplit encore.
func (p *pcm) read(out []int16) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.primed && p.n >= primeAt*2 {
		p.primed = true
	}
	k := 0
	if p.primed {
		k = min(len(out), p.n)
		for i := 0; i < k; i++ {
			out[i] = p.buf[(p.r+i)%len(p.buf)]
		}
		p.r = (p.r + k) % len(p.buf)
		p.n -= k
		if p.n == 0 && k < len(out) {
			p.primed = false // manque : on attend un peu de réserve avant de reprendre
		}
	}
	clear(out[k:])
	p.cond.Broadcast()
}

// reset vide la réserve (autre radio choisie : pas de reste de l'ancienne).
func (p *pcm) reset() {
	p.mu.Lock()
	p.n, p.primed = 0, false
	p.cond.Broadcast()
	p.mu.Unlock()
}

func (p *pcm) close() {
	p.mu.Lock()
	p.closed = true
	p.cond.Broadcast()
	p.mu.Unlock()
}

// unblock réveille un décodeur en attente (pour qu'il voie son arrêt).
func (p *pcm) unblock() {
	p.mu.Lock()
	p.cond.Broadcast()
	p.mu.Unlock()
}

var metaLine = regexp.MustCompile(`^\s+(title|artist|TITLE|ARTIST)\s*:\s*(.+)$`)

// decode lance FFmpeg sur un son (feed écrit le flux de la radio sur son entrée ; nil pour un fichier nommé dans
// input) et range le PCM dans p jusqu'à la fin du son ou l'arrêt. tags reçoit le titre et l'artiste lus dans le fichier.
func decode(ctx context.Context, ffmpeg string, input []string, feed func(io.Writer) error, p *pcm, tags func(title, artist string)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, p.unblock)
	defer stop()
	args := append([]string{"-hide_banner", "-loglevel", "info", "-nostats"}, input...)
	args = append(args, "-vn", "-sn", "-dn", "-f", "s16le", "-ac", "2", "-ar", "48000", "pipe:1")
	c := exec.CommandContext(ctx, ffmpeg, args...)
	lowPriority(c)
	c.WaitDelay = 2 * time.Second
	var w io.WriteCloser
	if feed != nil {
		var err error
		if w, err = c.StdinPipe(); err != nil {
			return err
		}
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	errs, err := c.StderrPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	afterStart(c)
	go func() { // l'en-tête du fichier : titre et artiste
		sc := bufio.NewScanner(errs)
		title, artist, done := "", "", false
		for sc.Scan() {
			l := sc.Text()
			if !done {
				if m := metaLine.FindStringSubmatch(l); m != nil {
					switch strings.ToLower(m[1]) {
					case "title":
						if title == "" {
							title = strings.TrimSpace(m[2])
						}
					case "artist":
						if artist == "" {
							artist = strings.TrimSpace(m[2])
						}
					}
				}
				if strings.HasPrefix(l, "Output #0") || strings.HasPrefix(l, "Stream mapping") {
					done = true
					if tags != nil {
						tags(title, artist)
					}
				}
			}
		}
	}()
	feedErr := make(chan error, 1)
	if feed != nil {
		go func() {
			err := feed(&pipeWriter{w})
			w.Close()
			feedErr <- err
		}()
	}
	r := bufio.NewReaderSize(out, 64<<10)
	buf := make([]byte, 16<<10)
	s := make([]int16, len(buf)/2)
	odd := []byte{}
	for {
		n, err := r.Read(buf)
		if n > 0 {
			b := append(odd, buf[:n]...)
			k := len(b) / 2
			for i := 0; i < k; i++ {
				s[i] = int16(uint16(b[2*i]) | uint16(b[2*i+1])<<8)
			}
			odd = append(odd[:0], b[2*k:]...)
			if werr := p.write(ctx, s[:k]); werr != nil {
				break
			}
		}
		if err != nil {
			break
		}
	}
	cancel()
	_ = c.Wait()
	if feed != nil {
		select {
		case err := <-feedErr:
			var pe *pipeError
			if err != nil && !errors.As(err, &pe) {
				return err
			}
		default:
		}
	}
	return nil
}

// pipeWriter marque les erreurs d'écriture vers le décodeur (voir pipeError).
type pipeWriter struct{ w io.Writer }

func (p *pipeWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	if err != nil {
		err = &pipeError{err}
	}
	return n, err
}

// ---------------------------------------------------------------- analyse du son (visualiseur)

const (
	bands = 48
	waveN = 256
	fftN  = 2048
)

// SpecFrame : ce que « voit » le visualiseur : le son découpé en bandes de fréquences (grave → aigu, échelle
// logarithmique), une courte forme d'onde et le niveau.
type SpecFrame struct {
	Bands []float32
	Wave  []float32
	Level float32
}

// spectrum : l'analyse des 2048 derniers échantillons, à chaque image ; mêmes réglages que le téléphone.
type spectrum struct {
	ring    [fftN]float32
	pos     int
	hann    [fftN]float32
	re, im  [fftN]float32
	peak    float32
	waveAmp float32
}

func newSpectrum() *spectrum {
	s := &spectrum{peak: 1e-3, waveAmp: 0.05}
	for i := range s.hann {
		s.hann[i] = float32(0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(fftN-1)))
	}
	return s
}

// push ajoute une image de son (stéréo entrelacé) et rend l'analyse à cet instant.
func (s *spectrum) push(chunk []int16) SpecFrame {
	for i := 0; i+1 < len(chunk); i += 2 {
		s.ring[s.pos] = (float32(chunk[i]) + float32(chunk[i+1])) / (2 * 32768)
		s.pos = (s.pos + 1) % fftN
	}
	var sum float32
	for i := 0; i < fftN; i++ {
		v := s.ring[(s.pos+i)%fftN]
		s.re[i], s.im[i] = v*s.hann[i], 0
		sum += v * v
	}
	level := float32(math.Sqrt(float64(sum / fftN)))
	fft(s.re[:], s.im[:])
	out := SpecFrame{Bands: make([]float32, bands), Wave: make([]float32, waveN)}
	lo, hi := math.Log(40), math.Log(min(16000, rate/2.0))
	var top float32
	for b := 0; b < bands; b++ {
		f0 := math.Exp(lo + (hi-lo)*float64(b)/bands)
		f1 := math.Exp(lo + (hi-lo)*float64(b+1)/bands)
		i0 := max(1, int(f0*fftN/rate))
		i1 := max(i0+1, int(f1*fftN/rate))
		var m float32
		for i := i0; i < min(i1, fftN/2); i++ {
			m = max(m, float32(math.Sqrt(float64(s.re[i]*s.re[i]+s.im[i]*s.im[i]))))
		}
		// Un peu plus de poids aux aigus (naturellement plus faibles), puis échelle « oreille » (racine).
		out.Bands[b] = float32(math.Sqrt(float64(m * (1 + 1.5*float32(b)/bands))))
		top = max(top, out.Bands[b])
	}
	s.peak = max(0.05, max(top, s.peak*0.995))
	for b := range out.Bands {
		out.Bands[b] = min(1, max(0, out.Bands[b]/s.peak))
	}
	// Forme d'onde : les 512 derniers échantillons (un point sur deux), recentrés, gain automatique (~80 % de la hauteur).
	raw := make([]float32, waveN)
	var mean float32
	for i := range raw {
		raw[i] = s.ring[(s.pos+fftN-waveN*2+i*2)%fftN]
		mean += raw[i]
	}
	mean /= waveN
	var amp float32
	for _, v := range raw {
		amp = max(amp, float32(math.Abs(float64(v-mean))))
	}
	s.waveAmp = max(0.02, max(amp, s.waveAmp*0.97))
	for i, v := range raw {
		out.Wave[i] = min(1, max(-1, (v-mean)*0.8/s.waveAmp))
	}
	out.Level = min(1, max(0, level*4))
	return out
}

// fft : FFT radix 2, en place.
func fft(x, y []float32) {
	n := len(x)
	j := 0
	for i := 1; i < n; i++ {
		bit := n >> 1
		for j&bit != 0 {
			j ^= bit
			bit >>= 1
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
			y[i], y[j] = y[j], y[i]
		}
	}
	for l := 2; l <= n; l <<= 1 {
		ang := -2 * math.Pi / float64(l)
		wr, wi := float32(math.Cos(ang)), float32(math.Sin(ang))
		for i := 0; i < n; i += l {
			cr, ci := float32(1), float32(0)
			for k := 0; k < l/2; k++ {
				a, b := i+k, i+k+l/2
				tr, ti := x[b]*cr-y[b]*ci, x[b]*ci+y[b]*cr
				x[b], y[b] = x[a]-tr, y[a]-ti
				x[a] += tr
				y[a] += ti
				cr, ci = cr*wr-ci*wi, cr*wi+ci*wr
			}
		}
	}
}
