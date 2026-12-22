package ambiance

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeSound : un son inventé (basses qui battent deux fois par seconde, médiums qui ondulent).
func fakeSound(i int) *SpecFrame {
	f := &SpecFrame{Bands: make([]float32, bands), Wave: make([]float32, waveN)}
	t := float64(i) / 25
	beat := math.Exp(-math.Mod(t, 0.5) * 8)
	for b := range f.Bands {
		x := float64(b) / bands
		v := 0.55*beat*math.Exp(-x*6) + 0.35*(0.5+0.5*math.Sin(t*2+x*9))*(1-x*0.6)
		f.Bands[b] = float32(clampf(v, 0, 1))
	}
	for k := range f.Wave {
		f.Wave[k] = float32(math.Sin(float64(k) / 9))
	}
	f.Level = float32(0.3 + 0.3*beat)
	return f
}

// Chaque visualiseur se dessine, assez vite pour 25 images par seconde ; une image de chacun est gardée si
// AMB_OUT est donné.
func TestVisualizers(t *testing.T) {
	out := os.Getenv("AMB_OUT")
	frame := image.NewRGBA(image.Rect(0, 0, W, H))
	for _, st := range VizStyles {
		if only := os.Getenv("AMB_ONLY"); only != "" && only != st {
			continue
		}
		v := newVisualizer(Color)
		v.setPlaylist([]string{st})
		var worst, total time.Duration
		n := 60
		if raceOn {
			n = 8 // le détecteur de courses rend tout dix fois plus lent : on vérifie seulement que chacun se dessine
		}
		for i := range n {
			start := time.Now()
			v.draw(frame, fakeSound(i), float64(i)/25)
			d := time.Since(start)
			total += d
			if i > 5 {
				worst = max(worst, d)
			}
		}
		t.Logf("%-14s moyenne %5.1f ms, pire %5.1f ms", st, float64(total.Microseconds())/float64(n)/1000, float64(worst.Microseconds())/1000)
		// Pas de mesure sur les machines partagées de la CI (GitHub met CI=true) : elles sont deux fois plus lentes qu'un PC.
		if avg := total / time.Duration(n); avg > 40*time.Millisecond && !raceOn && os.Getenv("CI") == "" {
			t.Errorf("%s trop lent : %v par image", st, avg)
		}
		if out != "" {
			f, _ := os.Create(filepath.Join(out, st+".png"))
			_ = png.Encode(f, frame)
			f.Close()
		}
	}
}
