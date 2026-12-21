package ambiance

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// encoder : FFmpeg qui reçoit les images (brutes, 1920 × 1080) par son entrée et le son (PCM) par une liaison locale, et
// rend la vidéo en direct : MPEG-TS continu sur sa sortie (télés DLNA, 1080p) ou HLS dans un dossier (Google Cast,
// 720p : le lecteur des appareils Cast refuse plus grand si la télé ne lui confirme pas savoir l'afficher).
type encoder struct {
	cmd    *exec.Cmd
	video  chan *image.RGBA
	audio  chan []int16
	done   chan struct{}
	err    error
	stderr *tail
	free   chan *image.RGBA // images déjà envoyées, à redessiner
	hls    string
	once   sync.Once
}

// tail garde les dernières lignes de FFmpeg (pour le journal en cas d'échec).
type tail struct {
	mu    sync.Mutex
	lines []string
}

func (t *tail) add(s string) {
	t.mu.Lock()
	if t.lines = append(t.lines, s); len(t.lines) > 12 {
		t.lines = t.lines[1:]
	}
	t.mu.Unlock()
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.lines, " | ")
}

// encodeArgs : les réglages de l'image, ceux du téléphone et des chaînes de télé : H.264 profil High sans images B, une
// image clé par seconde, 6 Mb/s en 1080p (4 Mb/s en 720p) ; son AAC 48 kHz stéréo 192 kb/s.
func encodeArgs(enc string, hd720 bool) []string {
	br, lvl := "6M", "4.0"
	if hd720 {
		br, lvl = "4M", "3.1"
	}
	a := []string{"-c:v", enc}
	switch enc {
	case "libx264":
		a = append(a, "-preset", "veryfast", "-profile:v", "high", "-level:v", lvl, "-bf", "0", "-sc_threshold", "0",
			"-x264-params", "nal-hrd=vbr:force-cfr=1")
	case "libopenh264":
		a = append(a, "-profile:v", "high", "-rc_mode", "bitrate", "-allow_skip_frames", "0", "-coder", "cabac")
	case "h264_videotoolbox":
		a = append(a, "-profile:v", "high", "-realtime", "1", "-allow_sw", "1")
	case "h264_mf":
		a = append(a, "-rate_control", "cbr", "-scenario", "live_streaming", "-hw_encoding", "0")
	}
	a = append(a, "-b:v", br, "-maxrate", br, "-bufsize", br, "-g", "25", "-keyint_min", "25", "-r", "25",
		"-pix_fmt", "yuv420p", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
		"-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2")
	return a
}

// startEncoder lance FFmpeg. hlsDir vide : MPEG-TS sur out ; sinon des morceaux HLS dans ce dossier.
func startEncoder(ffmpeg, enc string, hlsDir string, out io.Writer, log func(string)) (*encoder, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	hd720 := hlsDir != ""
	vf := "scale=out_color_matrix=bt709:out_range=tv"
	if hd720 {
		vf = "scale=1280:720:flags=bicubic:out_color_matrix=bt709:out_range=tv"
	}
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostats",
		// Aucune analyse des entrées (leur format est connu) : sinon FFmpeg attendrait des secondes de son avant de
		// lire les images, que la boucle ne lui donne qu'avec le son (blocage).
		"-probesize", "32", "-analyzeduration", "0",
		"-thread_queue_size", "64", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", fmt.Sprintf("%dx%d", W, H), "-framerate", "25", "-i", "pipe:0",
		"-probesize", "32", "-analyzeduration", "0",
		"-thread_queue_size", "256", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", "tcp://" + l.Addr().String(),
		"-map", "0:v", "-map", "1:a", "-vf", vf, "-threads", "4"}
	args = append(args, encodeArgs(enc, hd720)...)
	if hd720 {
		args = append(args, "-f", "hls", "-hls_time", "2", "-hls_list_size", "12", "-hls_flags", "delete_segments+independent_segments+temp_file",
			"-hls_segment_type", "mpegts", "-hls_segment_filename", filepath.Join(hlsDir, "seg%d.ts"), filepath.Join(hlsDir, "media.m3u8"))
	} else {
		args = append(args, "-f", "mpegts", "-muxdelay", "0.7", "-mpegts_service_type", "digital_tv", "-pat_period", "0.1", "pipe:1")
	}
	c := exec.Command(ffmpeg, args...)
	lowPriority(c)
	in, err := c.StdinPipe()
	if err != nil {
		l.Close()
		return nil, err
	}
	if out != nil {
		c.Stdout = out
	}
	errs, err := c.StderrPipe()
	if err != nil {
		l.Close()
		return nil, err
	}
	e := &encoder{cmd: c, video: make(chan *image.RGBA, 2), audio: make(chan []int16, 50), done: make(chan struct{}),
		stderr: &tail{}, free: make(chan *image.RGBA, 4), hls: hlsDir}
	if err := c.Start(); err != nil {
		l.Close()
		return nil, err
	}
	afterStart(c)
	go func() {
		sc := bufio.NewScanner(errs)
		for sc.Scan() {
			e.stderr.add(sc.Text())
		}
	}()
	// Le son : FFmpeg se connecte à nous.
	conn := make(chan net.Conn, 1)
	go func() {
		_ = l.(*net.TCPListener).SetDeadline(time.Now().Add(20 * time.Second))
		cn, err := l.Accept()
		l.Close()
		if err != nil {
			close(conn)
			return
		}
		conn <- cn
	}()
	go func() { // images
		defer in.Close()
		for img := range e.video {
			if _, err := in.Write(img.Pix); err != nil {
				e.fail(err)
				drainImages(e.video)
				return
			}
			select {
			case e.free <- img:
			default:
			}
		}
	}()
	go func() { // son
		cn, ok := <-conn
		if !ok {
			e.fail(errors.New("FFmpeg ne prend pas le son"))
			drainAudio(e.audio)
			return
		}
		defer cn.Close()
		buf := make([]byte, perFrame*4)
		for s := range e.audio {
			for i, v := range s {
				buf[2*i], buf[2*i+1] = byte(v), byte(uint16(v)>>8)
			}
			if _, err := cn.Write(buf[:len(s)*2]); err != nil {
				e.fail(err)
				drainAudio(e.audio)
				return
			}
		}
	}()
	go func() {
		err := c.Wait()
		if err != nil {
			e.fail(fmt.Errorf("%v : %s", err, e.stderr))
		}
		close(e.done)
	}()
	log("FFmpeg démarré (" + enc + map[bool]string{true: ", HLS 720p", false: ", MPEG-TS 1080p"}[hd720] + ")")
	return e, nil
}

func drainImages(c chan *image.RGBA) {
	for range c {
	}
}

func drainAudio(c chan []int16) {
	for range c {
	}
}

func (e *encoder) fail(err error) {
	e.once.Do(func() { e.err = err })
}

// frame rend une image à dessiner (une déjà envoyée, ou une neuve).
func (e *encoder) frame() *image.RGBA {
	select {
	case img := <-e.free:
		return img
	default:
		return image.NewRGBA(image.Rect(0, 0, W, H))
	}
}

// push envoie une image et son son ; attend si FFmpeg prend du retard ; false s'il s'est arrêté.
func (e *encoder) push(ctx context.Context, img *image.RGBA, snd []int16) bool {
	select {
	case e.video <- img:
	case <-e.done:
		return false
	case <-ctx.Done():
		return false
	}
	select {
	case e.audio <- snd:
	case <-e.done:
		return false
	case <-ctx.Done():
		return false
	}
	return true
}

// stop termine FFmpeg proprement (fin des entrées), sinon de force.
func (e *encoder) stop() {
	defer func() { _ = recover() }() // canaux déjà fermés
	close(e.video)
	close(e.audio)
	select {
	case <-e.done:
	case <-time.After(3 * time.Second):
		_ = e.cmd.Process.Kill()
		<-e.done
	}
	if e.hls != "" {
		_ = os.RemoveAll(e.hls)
	}
}
