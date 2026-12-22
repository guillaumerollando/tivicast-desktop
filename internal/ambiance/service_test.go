package ambiance

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTV : une fausse télé DLNA (ou Google Cast) qui vient chercher le flux et l'enregistre.
type fakeTV struct {
	dlna, cast bool
	out        string
	dur        time.Duration
	mu         sync.Mutex
	sent       []string
	status     string
	got        chan struct{}
	once       sync.Once
}

func (f *fakeTV) Target() (string, bool, bool, bool) { return "Fausse télé", f.dlna, f.cast, true }
func (f *fakeTV) Status() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}
func (f *fakeTV) Stop(context.Context) {}
func (f *fakeTV) Send(ctx context.Context, ts, hls, title string) error {
	f.mu.Lock()
	f.sent = append(f.sent, ts+hls)
	f.status = "playing"
	f.mu.Unlock()
	go func() {
		defer f.once.Do(func() { close(f.got) })
		if ts != "" {
			c, cancel := context.WithTimeout(context.Background(), f.dur)
			defer cancel()
			q, _ := http.NewRequestWithContext(c, http.MethodGet, ts, nil)
			res, err := http.DefaultClient.Do(q)
			if err != nil {
				return
			}
			defer res.Body.Close()
			w, _ := os.Create(f.out)
			defer w.Close()
			_, _ = io.Copy(w, res.Body)
			return
		}
		// HLS : on laisse passer le temps, puis on lit la liste et on recolle les morceaux.
		time.Sleep(f.dur)
		base := strings.TrimSuffix(hls, "live.m3u8")
		res, err := http.Get(base + "media.m3u8")
		if err != nil {
			return
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		w, _ := os.Create(f.out)
		defer w.Close()
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasSuffix(l, ".ts") {
				if r, err := http.Get(base + l); err == nil {
					_, _ = io.Copy(w, r.Body)
					r.Body.Close()
				}
			}
		}
	}()
	return nil
}

func testPhotos(t *testing.T, dir string) []string {
	var out []string
	for i, c := range []color.RGBA{{40, 90, 160, 255}, {200, 120, 40, 255}} {
		img := image.NewRGBA(image.Rect(0, 0, 1600, 1000))
		for y := 0; y < 1000; y++ {
			for x := 0; x < 1600; x++ {
				img.Set(x, y, color.RGBA{uint8(int(c.R) * x / 1600), c.G, uint8(int(c.B) * y / 1000), 255})
			}
		}
		p := filepath.Join(dir, "photo"+string(rune('a'+i))+".jpg")
		f, _ := os.Create(p)
		_ = jpeg.Encode(f, img, nil)
		f.Close()
		out = append(out, p)
	}
	return out
}

type probe struct {
	Streams []struct {
		CodecName string `json:"codec_name"`
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Rate      string `json:"avg_frame_rate"`
		Profile   string `json:"profile"`
		Channels  int    `json:"channels"`
	} `json:"streams"`
}

func ffprobe(t *testing.T, file string) probe {
	out, err := exec.Command("ffprobe", "-v", "error", "-show_streams", "-of", "json", file).Output()
	if err != nil {
		t.Fatalf("ffprobe : %v", err)
	}
	var p probe
	_ = json.Unmarshal(out, &p)
	return p
}

// AMB_E2E=1 : une vraie ambiance (FFmpeg) envoyée à une fausse télé ; AMB_OUT : où garder le flux et les images.
func TestAmbianceE2E(t *testing.T) {
	if os.Getenv("AMB_E2E") == "" {
		t.Skip("AMB_E2E=1 pour lancer FFmpeg")
	}
	dir := t.TempDir()
	out := os.Getenv("AMB_OUT")
	if out == "" {
		out = dir
	}
	Fonts = os.DirFS("../../frontend")
	photos := testPhotos(t, dir)
	// Un morceau pour « Ma musique » (une note qui monte et descend), avec ses balises.
	song := filepath.Join(dir, "morceau.mp3")
	if err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=30",
		"-af", "volume=0.5", "-metadata", "title=Chanson d'essai", "-metadata", "artist=Tivicast", song).Run(); err != nil {
		t.Fatal(err)
	}
	clock := Clock{Time: "HH:mm", Days: strings.Split("dimanche|lundi|mardi|mercredi|jeudi|vendredi|samedi", "|"),
		Months: strings.Split("janvier|février|mars|avril|mai|juin|juillet|août|septembre|octobre|novembre|décembre", "|")}
	cases := []struct {
		name string
		tv   *fakeTV
		set  func(*Settings)
		w, h int
	}{
		{"dlna-photos", &fakeTV{dlna: true}, func(s *Settings) {
			s.Theme, s.Mood, s.Clock, s.Seconds = "MINE", "NONE", true, 10
		}, 1920, 1080},
		{"dlna-visualiseur", &fakeTV{dlna: true}, func(s *Settings) {
			s.Theme, s.Mood, s.Clock, s.Viz = "VISUALIZER", "MY_MUSIC", true, []string{"SYNTHWAVE"}
			s.Music = []Track{{Path: song, Name: "morceau.mp3"}}
		}, 1920, 1080},
		{"cast-photos", &fakeTV{cast: true}, func(s *Settings) {
			s.Theme, s.Mood, s.Clock, s.Seconds = "MINE", "MY_MUSIC", true, 10
			s.Music = []Track{{Path: song, Name: "morceau.mp3"}}
		}, 1280, 720},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.tv.out = filepath.Join(out, c.name+".ts")
			c.tv.dur = 9 * time.Second
			if d, err := time.ParseDuration(os.Getenv("AMB_DUREE")); err == nil {
				c.tv.dur = d
			}
			c.tv.got = make(chan struct{})
			data := t.TempDir()
			s := New(Deps{DataDir: data, Version: "test", Link: c.tv, Clock: func() Clock { return clock }, Pack: func() bool { return true },
				Photos: func(context.Context) []string { return photos }})
			defer s.Close()
			s.Update(c.set)
			s.Start()
			select {
			case <-c.tv.got:
			case <-time.After(c.tv.dur + 60*time.Second):
				j, _ := os.ReadFile(filepath.Join(data, "ambiance-journal.txt"))
				t.Fatalf("la télé n'a rien reçu : %+v\n%s", s.Now(), j)
			}
			st := s.Now()
			if st.Phase != "playing" {
				t.Errorf("phase %q", st.Phase)
			}
			if strings.Contains(c.name, "visualiseur") || strings.Contains(c.name, "cast") {
				if st.Track != "Tivicast - Chanson d'essai" {
					t.Errorf("morceau %q", st.Track)
				}
			}
			if len(s.Preview()) == 0 {
				t.Error("pas d'aperçu")
			}
			s.Stop(context.Background())
			p := ffprobe(t, c.tv.out)
			var v, a bool
			for _, x := range p.Streams {
				if x.CodecType == "video" {
					v = x.CodecName == "h264" && x.Width == c.w && x.Height == c.h && x.Rate == "25/1"
					if !v {
						t.Errorf("vidéo : %+v", x)
					}
				}
				if x.CodecType == "audio" {
					a = x.CodecName == "aac" && x.Channels == 2
				}
			}
			if !v || !a {
				t.Fatalf("flux : %+v", p)
			}
			// Deux images à 4 s d'écart : l'heure (et le fondu) se voient dessus.
			for _, at := range []string{"1", "6"} {
				png := filepath.Join(out, c.name+"-"+at+"s.png")
				if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-ss", at, "-i", c.tv.out, "-frames:v", "1", png).CombinedOutput(); err != nil {
					t.Errorf("image à %s s : %v %s", at, err, b)
				}
			}
			j, _ := os.ReadFile(filepath.Join(data, "ambiance-journal.txt"))
			t.Logf("journal :\n%s", j)
		})
	}
}

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Artist - Song [48]":            "Artist - Song",
		"Artist - Song [feat. Someone]": "Artist - Song [feat. Someone]",
		`"Clair de lune" - Debussy -`:   "Debussy - Clair de lune",
		"SomaFM Groove Salad":           "",
		"Song {+info: x}":               "Song",
		"www.radio.com":                 "",
	} {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, attendu %q", in, got, want)
		}
	}
}

func TestClockFormat(t *testing.T) {
	c := Clock{Time: "HH:mm", Days: strings.Split("dimanche|lundi|mardi|mercredi|jeudi|vendredi|samedi", "|"),
		Months: strings.Split("janvier|février|mars|avril|mai|juin|juillet|août|septembre|octobre|novembre|décembre", "|")}
	at := time.Date(2026, 12, 22, 9, 5, 0, 0, time.Local)
	h, d := c.format(at)
	if h != "09:05" || d != "Mardi 22 décembre" {
		t.Errorf("%q %q", h, d)
	}
}
