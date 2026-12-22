package ambiance

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// La photo de l'album est entière, centrée sur du noir ; le fondu passe de l'une à l'autre en 450 ms.
func TestAlbumDraw(t *testing.T) {
	tall := image.NewRGBA(image.Rect(0, 0, 500, 1000)) // portrait : bandes noires à gauche et à droite
	for i := range tall.Pix {
		tall.Pix[i] = 200
	}
	p := fit(tall)
	if p.Rect.Dx() != W || p.Rect.Dy() != H {
		t.Fatal("taille", p.Rect)
	}
	if c := p.RGBAAt(10, H/2); c != (color.RGBA{0, 0, 0, 255}) {
		t.Error("bord pas noir :", c)
	}
	if c := p.RGBAAt(W/2, 5); c.R < 190 {
		t.Error("photo coupée en haut :", c)
	}
	if c := p.RGBAAt(W/2-280, H/2); c.R != 0 { // 540 de large au centre (690 à 1230) : rien au-delà
		t.Error("photo trop large :", c)
	}
	black := &picture{img: fit(image.NewRGBA(image.Rect(0, 0, 16, 9)))}
	white := image.NewRGBA(image.Rect(0, 0, 16, 9))
	for i := range white.Pix {
		white.Pix[i] = 255
	}
	now := time.Now()
	black.at = now.Add(-time.Hour)
	cur := &picture{img: fit(white), at: now}
	dst := image.NewRGBA(image.Rect(0, 0, W, H))
	at := func(ms int) uint8 {
		drawAlbum(dst, black, cur, now.Add(time.Duration(ms)*time.Millisecond))
		return dst.RGBAAt(W/2, H/2).R
	}
	if v := at(0); v != 0 {
		t.Error("début du fondu :", v)
	}
	if v := at(225); v < 100 || v > 155 {
		t.Error("milieu du fondu :", v)
	}
	if v := at(450); v != 255 {
		t.Error("fin du fondu :", v)
	}
}

// AMB_E2E=1 : le diaporama fluide avec un vrai FFmpeg, vers une fausse télé DLNA : un seul envoi pour tout l'album, la
// seconde photo arrive dans le même flux.
func TestAlbumE2E(t *testing.T) {
	if os.Getenv("AMB_E2E") == "" {
		t.Skip("AMB_E2E=1 pour lancer FFmpeg")
	}
	dir := t.TempDir()
	out := os.Getenv("AMB_OUT")
	if out == "" {
		out = dir
	}
	photos := testPhotos(t, dir)
	tv := &fakeTV{dlna: true, out: filepath.Join(out, "album.ts"), dur: 7 * time.Second, got: make(chan struct{})}
	data := t.TempDir()
	s := New(Deps{DataDir: data, Version: "test", Link: tv})
	defer s.Close()
	ctx := context.Background()
	if err := s.ShowSlide(ctx, photos[0]); err != nil {
		t.Fatal(err)
	}
	if !s.SlidesOn() {
		t.Fatal("flux pas sur la télé")
	}
	time.Sleep(3 * time.Second)
	t0 := time.Now()
	if err := s.ShowSlide(ctx, photos[1]); err != nil || time.Since(t0) > 500*time.Millisecond {
		t.Fatal("seconde photo :", err, time.Since(t0))
	}
	<-tv.got
	tv.mu.Lock()
	sent := len(tv.sent)
	tv.mu.Unlock()
	if sent != 1 {
		t.Fatal("envois à la télé :", sent)
	}
	s.EndSlides()
	if s.SlidesOn() {
		t.Fatal("flux pas arrêté")
	}
	p := ffprobe(t, tv.out)
	ok := false
	for _, x := range p.Streams {
		if x.CodecType == "video" {
			ok = x.CodecName == "h264" && x.Width == 1920 && x.Height == 1080
		}
	}
	if !ok {
		t.Fatalf("flux : %+v", p)
	}
	red := func(at string) uint8 {
		f := filepath.Join(out, "album-"+at+"s.png")
		if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-ss", at, "-i", tv.out, "-frames:v", "1", f).CombinedOutput(); err != nil {
			t.Fatalf("image à %s s : %v %s", at, err, b)
		}
		r, _ := os.Open(f)
		defer r.Close()
		img, err := png.Decode(r)
		if err != nil {
			t.Fatal(err)
		}
		c := color.RGBAModel.Convert(img.At(960, 540)).(color.RGBA)
		return c.R
	}
	// Photo bleue (rouge au centre ≈ 20), puis orangée (≈ 100).
	if a, b := red("1"), red("5.5"); a > 50 || b < 70 {
		t.Fatalf("photos dans le flux : rouge %d puis %d", a, b)
	}
	j, _ := os.ReadFile(filepath.Join(data, "ambiance-journal.txt"))
	t.Logf("journal :\n%s", j)
}
