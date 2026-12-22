package ambiance

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// FFmpeg fabrique la vidéo envoyée à la télé. Sous Windows et macOS, un FFmpeg réduit (environ 4 Mo, LGPL, construit par
// scripts/ffmpeg-min) est livré à côté du programme et encode avec l'encodeur H.264 du système (Media Foundation,
// VideoToolbox). Sous Linux, il vient du système (dépendance du paquet). Le téléchargement ne reste qu'en dernier
// recours : un Windows « N » (sans Media Foundation, donc sans encodeur H.264) ou un Linux sans ffmpeg reçoit, après
// accord de l'utilisateur, un build officiel et stable, vérifié par son empreinte SHA-256 inscrite ici, rangé dans le
// dossier de données. FFmpeg ne tourne que pendant l'ambiance.

// build : une version téléchargeable de FFmpeg pour un système.
type build struct {
	URL  string
	SHA  string
	Size int64
}

// builds : FFmpeg-Builds (BtbN, LGPL, branche stable 8.1, build de fin de mois gardé durablement), qui encode avec
// OpenH264 sans l'aide du système. Rien pour macOS : VideoToolbox y est toujours là, le FFmpeg livré suffit.
var builds = map[string]build{
	"windows/amd64": {"https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/ffmpeg-n8.1.3-1018-g945159fc5b-win64-lgpl-shared-8.1.zip",
		"ee25bbe9f737686b2184ff119cada3f3db3371e73d9a5839c63feaee84537d4e", 81589449},
	"windows/arm64": {"https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/ffmpeg-n8.1.3-1018-g945159fc5b-winarm64-lgpl-shared-8.1.zip",
		"dde12c5d3b03a9c1d6aa1084fd792f3071da7009b4b518e51c34e5cddaaee503", 56967528},
	"linux/amd64": {"https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/ffmpeg-n8.1.3-1018-g945159fc5b-linux64-lgpl-8.1.tar.xz",
		"254dbd9798cfd2248168239121a3385f06c6d41919051ebe11a5317c2ac2af5e", 56481012},
	"linux/arm64": {"https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/ffmpeg-n8.1.3-1018-g945159fc5b-linuxarm64-lgpl-8.1.tar.xz",
		"7bb6b61d7b6883f65ad77a674872e2884cbac6de4537bea9d7c99c99642c207c", 48715608},
}

// Download : où en est le téléchargement de FFmpeg (pour la fenêtre).
type Download struct {
	State string `json:"state"` // "", "downloading", "failed"
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Error string `json:"error,omitempty"`
}

type tool struct {
	dir    string // dossier de données/ffmpeg
	beside string // le FFmpeg livré, à côté du programme
	system bool   // chercher aussi celui du système
	mu     sync.Mutex
	path   string
	enc    map[string]bool
	dl     Download
	cancel context.CancelFunc
	// osArch : « linux/amd64 » ; changé par les essais.
	osArch string
}

func newTool(dataDir string) *tool {
	return &tool{dir: filepath.Join(dataDir, "ffmpeg"), beside: besideProgram(), system: true, osArch: runtime.GOOS + "/" + runtime.GOARCH}
}

// besideProgram : ffmpeg(.exe) dans le dossier du programme (installeur Windows, Contents/MacOS de l'appli Mac).
func besideProgram() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Join(filepath.Dir(p), exe("ffmpeg"))
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// find : FFmpeg prêt à servir (celui livré avec Tivicast, sinon celui du système, sinon celui téléchargé), ou "".
func (t *tool) find() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.path != "" {
		if _, err := os.Stat(t.path); err == nil {
			return t.path
		}
		t.path, t.enc = "", nil
	}
	var cands []string
	if t.beside != "" {
		cands = append(cands, t.beside)
	}
	if t.system {
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			cands = append(cands, p)
		}
		if runtime.GOOS == "darwin" { // Homebrew, hors du PATH d'une appli lancée par le Finder
			cands = append(cands, "/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg")
		}
	}
	cands = append(cands, filepath.Join(t.dir, exe("ffmpeg")))
	for _, p := range cands {
		if enc := encoders(p); enc != nil && pickEncoder(enc) != "" && canEncode(p, pickEncoder(enc)) {
			t.path, t.enc = p, enc
			return p
		}
	}
	return ""
}

func (t *tool) encoders() map[string]bool {
	t.find()
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.enc
}

// encoders : les encodeurs que connaît ce FFmpeg ; nil s'il ne démarre pas.
func encoders(path string) map[string]bool {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, path, "-hide_banner", "-encoders")
	lowPriority(c)
	out, err := c.Output()
	if err != nil {
		return nil
	}
	m := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && len(f[0]) == 6 {
			m[f[1]] = true
		}
	}
	if !m["aac"] {
		return nil
	}
	return m
}

// pickEncoder : l'encodeur H.264 à prendre ; x264 d'abord (le meilleur), puis OpenH264 (builds LGPL), puis celui du
// système (macOS, Windows).
func pickEncoder(enc map[string]bool) string {
	for _, e := range []string{"libx264", "libopenh264", "h264_videotoolbox", "h264_mf"} {
		if enc[e] {
			return e
		}
	}
	return ""
}

// canEncode : l'encodeur du système répond vraiment (deux images d'essai). FFmpeg liste h264_mf même sur un Windows
// « N », où Media Foundation manque : l'ambiance échouerait au départ. Les encodeurs logiciels ne sont pas essayés.
func canEncode(path, enc string) bool {
	if enc != "h264_mf" && enc != "h264_videotoolbox" {
		return true
	}
	return tryEncode(path, enc)
}

// tryEncode : ce FFmpeg encode deux petites images avec enc et les réglages de l'ambiance.
func tryEncode(path, enc string) bool {
	const w, h = 320, 180
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-f", "rawvideo", "-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", w, h), "-framerate", "25", "-i", "pipe:0"}
	args = append(args, encodeArgs(enc, true)...)
	args = append(args, "-an", "-f", "mpegts", "pipe:1")
	c := exec.CommandContext(ctx, path, args...)
	lowPriority(c)
	c.Stdin = strings.NewReader(strings.Repeat("\x80", 2*w*h*4))
	n := &sink{}
	c.Stdout = n
	err := c.Run()
	return err == nil && n.n > 0
}

type sink struct{ n int }

func (s *sink) Write(b []byte) (int, error) { s.n += len(b); return len(b), nil }

// available : un FFmpeg peut être téléchargé pour ce système, et sa taille.
func (t *tool) available() (build, bool) {
	b, ok := builds[t.osArch]
	return b, ok
}

func (t *tool) status() Download {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.dl
}

// download télécharge FFmpeg en arrière-plan (progression dans status) ; done est appelé à la fin.
func (t *tool) download(done func(error)) {
	t.mu.Lock()
	if t.dl.State == "downloading" {
		t.mu.Unlock()
		return
	}
	b, ok := builds[t.osArch]
	if !ok {
		t.dl = Download{State: "failed", Error: "unsupported"}
		t.mu.Unlock()
		done(errors.New("pas de FFmpeg à télécharger pour " + t.osArch))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	t.dl = Download{State: "downloading", Total: b.Size}
	t.mu.Unlock()
	go func() {
		err := t.fetch(ctx, b)
		t.mu.Lock()
		if err != nil {
			t.dl = Download{State: "failed", Total: b.Size, Error: err.Error()}
		} else {
			t.dl = Download{}
			t.path = ""
		}
		t.cancel = nil
		t.mu.Unlock()
		if err == nil && t.find() == "" {
			err = errors.New("FFmpeg téléchargé mais inutilisable")
			t.mu.Lock()
			t.dl = Download{State: "failed", Total: b.Size, Error: err.Error()}
			t.mu.Unlock()
		}
		done(err)
	}()
}

func (t *tool) stopDownload() {
	t.mu.Lock()
	if t.cancel != nil {
		t.cancel()
	}
	t.mu.Unlock()
}

type counter struct {
	t *tool
	n int64
}

func (c *counter) Write(b []byte) (int, error) {
	c.n += int64(len(b))
	c.t.mu.Lock()
	c.t.dl.Done = c.n
	c.t.mu.Unlock()
	return len(b), nil
}

func (t *tool) fetch(ctx context.Context, b build) error {
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return err
	}
	part := filepath.Join(t.dir, "telechargement.part")
	defer os.Remove(part)
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, b.URL, nil)
	if err != nil {
		return err
	}
	q.Header.Set("User-Agent", "Tivicast")
	res, err := (&http.Client{Timeout: 30 * time.Minute}).Do(q)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("téléchargement : " + res.Status)
	}
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h, &counter{t: t}), io.LimitReader(res.Body, b.Size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != b.SHA {
		return fmt.Errorf("empreinte inattendue (%s) : fichier refusé", got[:12])
	}
	if strings.HasSuffix(b.URL, ".tar.xz") {
		return untarFFmpeg(ctx, part, t.dir)
	}
	return unzipFFmpeg(part, t.dir)
}

// unzipFFmpeg ne garde que ffmpeg(.exe) et, pour Windows, les bibliothèques qui vont avec.
func unzipFFmpeg(file, dir string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	found := false
	for _, e := range z.File {
		name := filepath.Base(e.Name)
		low := strings.ToLower(name)
		if e.FileInfo().IsDir() || low != exe("ffmpeg") && !strings.HasSuffix(low, ".dll") {
			continue
		}
		if err := extract(e, filepath.Join(dir, name)); err != nil {
			return err
		}
		found = found || low == exe("ffmpeg")
	}
	if !found {
		return errors.New("FFmpeg absent de l'archive")
	}
	return nil
}

func extract(e *zip.File, dest string) error {
	r, err := e.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := dest + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(r, 512<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dest)
}

// untarFFmpeg : les archives Linux sont en .tar.xz, que lit l'outil tar du système.
func untarFFmpeg(ctx context.Context, file, dir string) error {
	tmp, err := os.MkdirTemp(dir, "extraction")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	c := exec.CommandContext(ctx, "tar", "-xJf", file, "-C", tmp, "--wildcards", "*/bin/ffmpeg")
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("extraction : %v %s", err, strings.TrimSpace(string(out)))
	}
	var src string
	_ = filepath.WalkDir(tmp, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "ffmpeg" {
			src = p
		}
		return nil
	})
	if src == "" {
		return errors.New("FFmpeg absent de l'archive")
	}
	if err := os.Chmod(src, 0o755); err != nil {
		return err
	}
	return os.Rename(src, filepath.Join(dir, "ffmpeg"))
}
