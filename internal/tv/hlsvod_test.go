package tv

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// tsPacket : un paquet MPEG-TS (PID 0x100) marqué du numéro de son morceau.
func tsPacket(n byte) []byte {
	p := make([]byte, 188)
	p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x10
	p[4] = n
	return p
}

// Une vidéo HLS d'un site (liste finie) : sa durée se lit, et le flux continu commence au morceau de la place demandée.
func TestHLSVideoFrom(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	mux := http.NewServeMux()
	mux.HandleFunc("/m.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2\nv.m3u8\n")
	})
	mux.HandleFunc("/v.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:4,\n0.ts\n#EXTINF:4,\n1.ts\n#EXTINF:4,\n2.ts\n#EXTINF:3.5,\n3.ts\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		var n byte
		fmt.Sscanf(r.URL.Path, "/%d.ts", &n)
		w.Write(tsPacket(n))
	})
	up := httptest.NewServer(mux)
	defer up.Close()
	s := &Streams{}
	info, err := s.Probe(context.Background(), up.URL+"/m.m3u8", nil)
	if err != nil || !info.VOD || info.Dur != 15.5 {
		t.Fatal("liste mal lue :", info, err)
	}
	for from, want := range map[float64]float64{0: 0, 3.9: 0, 4: 4, 9: 8, 14: 12, 99: 12} {
		if got := info.At(from); got != want {
			t.Errorf("début du flux pour %v s : %v, attendu %v", from, got, want)
		}
	}
	srv := httptest.NewServer(s)
	defer srv.Close()
	res, err := http.Get(srv.URL + s.OpenFrom(up.URL+"/m.m3u8", nil, "video.ts", 9))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if len(b) != 2*188 || b[4] != 2 || b[188+4] != 3 {
		t.Fatalf("flux servi : %d octets, premier morceau %d", len(b), b[4])
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(asked, []string{"/2.ts", "/3.ts"}) {
		t.Fatal("morceaux demandés au site :", asked)
	}
	// Un direct n'a pas de fin : pas une vidéo à reprendre.
	mux2 := http.NewServeMux()
	mux2.HandleFunc("/d.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:9\n#EXTINF:4,\n9.ts\n")
	})
	live := httptest.NewServer(mux2)
	defer live.Close()
	if info, err := s.Probe(context.Background(), live.URL+"/d.m3u8", nil); err != nil || info.VOD {
		t.Fatal("un direct pris pour une vidéo :", info, err)
	}
}

// Sur une télé DLNA, le flux continu part de la place reprise : la télé compte depuis 0, la place montrée et retenue
// est la vraie ; s'y déplacer renvoie le flux à partir de la nouvelle place (pas de « Seek » dans un flux continu).
func TestContinuousDLNA(t *testing.T) {
	f := &fakeTV{state: "NO_MEDIA_PRESENT", volume: "20"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	m, saved := manager(t)
	m.Known(Device{ID: "tv", Name: "Salon", Location: srv.URL + "/d.xml"})
	var restarts []float64
	var media Media
	media = Media{Key: "page", Title: "Vidéo", Mime: "video/mp2t", HLS: "/h/k/index.m3u8", Continuous: true, Dur: 3000,
		Restart: func(at float64) Media {
			restarts = append(restarts, at)
			x := media
			x.Start, x.Offset, x.Path = at, at-at/100, fmt.Sprintf("/s/%d/video.ts", int(at))
			return x
		}}
	if err := m.Play(context.Background(), "tv", media.Restart(1200)); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	if f.uri != "http://127.0.0.1:1/s/1200/video.ts" || !strings.Contains(f.meta, "DLNA.ORG_OP=00") {
		t.Fatal("envoyé :", f.uri, f.meta)
	}
	f.pos = 30 // la télé compte depuis le début du flux (1188 s)
	f.mu.Unlock()
	until(t, "lecture", func() bool {
		n := m.Now()
		return n != nil && n.State == Playing && n.Pos == 1218 && n.Dur == 3000 && !n.Live
	})
	if err := m.Order(context.Background(), "seek", 2000); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	if f.uri != "http://127.0.0.1:1/s/2000/video.ts" || slices.Contains(f.log, "Seek") {
		t.Fatal("déplacement :", f.uri, f.log)
	}
	f.pos = 5
	f.mu.Unlock()
	until(t, "nouvelle place", func() bool { n := m.Now(); return n != nil && n.State == Playing && n.Pos == 1985 })
	_ = m.Order(context.Background(), "stop", 0)
	until(t, "place retenue", func() bool { v, _ := saved.Load("page"); return fmt.Sprint(v) == "[1985 3000 false]" })
	if !slices.Equal(restarts, []float64{1200, 2000}) {
		t.Fatal(restarts)
	}
}
