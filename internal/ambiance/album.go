package ambiance

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"time"

	xdraw "golang.org/x/image/draw"
)

// Le diaporama fluide de l'album (réglage « Diaporama fluide » du téléphone, SlideStream et Album.kt) : les photos
// partent à la télé comme une seule vidéo en direct, fabriquée par le même FFmpeg que l'Ambiance. La télé ouvre son
// lecteur une fois ; chaque photo arrive ensuite par un fondu rapide (450 ms), entière, centrée sur fond noir, sans
// l'écran noir que fait l'ouverture d'un nouveau fichier. Ni musique, ni heure, ni zoom : c'est l'album, pas l'Ambiance.
// Si le flux ne peut pas partir (pas de FFmpeg, télé qui le refuse), l'album revient aux photos une par une.

// albumFadeMs : le fondu entre deux photos de l'album (celui du téléphone ; l'Ambiance prend 1,8 s).
const albumFadeMs = 450

// ErrNoSlides : le diaporama fluide ne peut pas partir ; l'album montre les photos une par une.
var ErrNoSlides = errors.New("diaporama fluide impossible")

// fit met la photo entière, centrée, sur une image noire de la taille de la vidéo (rien n'est coupé).
func fit(src image.Image) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, W, H))
	fill(out, 0, H, color.RGBA{0, 0, 0, 255})
	b := src.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return out
	}
	k := min(float64(W)/float64(b.Dx()), float64(H)/float64(b.Dy()))
	w, h := max(1, int(float64(b.Dx())*k+0.5)), max(1, int(float64(b.Dy())*k+0.5))
	r := image.Rect((W-w)/2, (H-h)/2, (W-w)/2+w, (H-h)/2+h)
	xdraw.CatmullRom.Scale(out, r, src, b, xdraw.Src, nil)
	for i := 3; i < len(out.Pix); i += 4 {
		out.Pix[i] = 255
	}
	return out
}

// drawAlbum dessine la photo de l'album (et la précédente pendant le fondu). Les photos sont déjà à la taille de l'image.
func drawAlbum(dst *image.RGBA, prev, cur *picture, now time.Time) {
	t := 1.0
	if cur != nil {
		t = min(1, max(0, float64(now.Sub(cur.at))/float64(albumFadeMs*time.Millisecond)))
	}
	a := int32(ease(t) * 256)
	parallel(H, func(y0, y1 int) {
		switch {
		case cur == nil:
			fill(dst, y0, y1, color.RGBA{0, 0, 0, 255})
			return
		case prev == nil || t >= 1:
			copy(dst.Pix[y0*dst.Stride:y1*dst.Stride], cur.img.Pix[y0*cur.img.Stride:y1*cur.img.Stride])
			return
		}
		d, p, c := dst.Pix[y0*dst.Stride:y1*dst.Stride], prev.img.Pix[y0*prev.img.Stride:], cur.img.Pix[y0*cur.img.Stride:]
		for i := 0; i < len(d); i += 4 {
			for k := 0; k < 3; k++ {
				d[i+k] = uint8((int32(p[i+k])*(256-a) + int32(c[i+k])*a) >> 8)
			}
			d[i+3] = 255
		}
	})
}

// ShowSlide montre cette photo (un fichier JPEG, PNG… du PC) dans le diaporama fluide. La première fois, le flux est
// fabriqué puis envoyé à la télé choisie (rend quand elle l'a accepté) ; ensuite la photo y arrive par un fondu, tout de
// suite. ErrNoSlides : le flux ne peut pas partir, la photo est à envoyer seule.
func (s *Service) ShowSlide(ctx context.Context, file string) error {
	img := decodeFile(file)
	if img == nil {
		return ErrNoSlides
	}
	pic := &picture{img: fit(img)}
	s.slideMu.Lock()
	defer s.slideMu.Unlock()
	s.mu.Lock()
	r := s.run
	s.mu.Unlock()
	if r != nil && r.album && r.ctx.Err() == nil {
		r.show(pic)
		return nil
	}
	if err := s.launchSlides(ctx, pic, false); err != nil {
		s.jr.add("diaporama fluide impossible (" + err.Error() + ") : photos une par une")
		return ErrNoSlides
	}
	return nil
}

// SlidesOn : le diaporama fluide est sur la télé.
func (s *Service) SlidesOn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.run != nil && s.run.album && s.state.Phase == "playing"
}

// EndSlides arrête le flux du diaporama sans toucher à la télé (autre chose y part : une vidéo de l'album, une photo
// seule).
func (s *Service) EndSlides() {
	s.slideMu.Lock()
	defer s.slideMu.Unlock()
	s.mu.Lock()
	r := s.run
	if r == nil || !r.album {
		s.mu.Unlock()
		return
	}
	s.launchID++
	s.run, s.state = nil, State{}
	s.mu.Unlock()
	r.stop()
	s.jr.add("diaporama fluide arrêté")
}

// launchSlides fabrique le flux de l'album avec sa première photo et l'envoie à la télé. Comme l'Ambiance : MPEG-TS
// continu en 1080p pour une télé DLNA, HLS en 720p pour Google Cast (et pour une télé DLNA qui refuse le flux mais a
// aussi Google Cast).
func (s *Service) launchSlides(ctx context.Context, first *picture, hls bool) error {
	ffmpeg := s.tool.find()
	if ffmpeg == "" {
		return errors.New("FFmpeg absent")
	}
	enc := pickEncoder(s.tool.encoders())
	name, dlna, cast, ok := s.d.Link.Target()
	if !ok || !dlna && !cast {
		return errors.New("aucune télé")
	}
	if !dlna {
		hls = true
	}
	s.mu.Lock()
	s.launchID++
	id := s.launchID
	old := s.run
	s.run = nil
	s.state = State{Phase: "preparing", Theme: "ALBUM"}
	s.mu.Unlock()
	if old != nil {
		old.stop()
	}
	rctx, cancel := context.WithCancel(context.Background())
	r := &runner{s: s, ctx: rctx, cancel: cancel, theme: "ALBUM", mood: "NONE", hls: hls, ffmpeg: ffmpeg, done: make(chan struct{}),
		pcm: newPCM(), spec: newSpectrum(), id: id, album: true}
	r.show(first)
	srv, err := s.server()
	if err != nil {
		cancel()
		return err
	}
	if err := r.startEncoder(enc, srv); err != nil {
		cancel()
		return fmt.Errorf("FFmpeg ne démarre pas : %w", err)
	}
	s.mu.Lock()
	s.run = r
	s.state.TV = name
	s.mu.Unlock()
	go r.frames()
	if !r.waitReady() {
		s.jr.add("le flux de l'album ne démarre pas : " + r.enc.stderr.String())
		r.stop()
		s.clearRun(r)
		return errors.New("flux pas prêt")
	}
	ts, hl := "", ""
	if r.hls {
		hl = srv.base() + "/hls/live.m3u8"
	} else {
		ts = srv.base() + "/live.ts"
	}
	err = s.d.Link.Send(ctx, ts, hl, s.d.Title())
	if err != nil && !r.hls && cast && ctx.Err() == nil {
		s.jr.add("la télé refuse le flux de l'album en DLNA (" + err.Error() + ") : essai en Google Cast")
		r.stop()
		s.clearRun(r)
		return s.launchSlides(ctx, first, true)
	}
	if err != nil {
		r.stop()
		s.clearRun(r)
		return err
	}
	s.mu.Lock()
	if s.run == r {
		s.state.Phase = "playing"
	}
	s.mu.Unlock()
	s.jr.add(fmt.Sprintf("diaporama fluide sur %s : %s", name, map[bool]string{true: "Google Cast (HLS 720p)", false: "DLNA (MPEG-TS 1080p)"}[r.hls]))
	go r.watch()
	return nil
}
