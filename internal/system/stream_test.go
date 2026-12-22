package system

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestChaineDansUnLecteur(t *testing.T) {
	h := map[string]string{"User-Agent": "X", "Referer": "https://a.test/"}
	for name, want := range map[string][]string{
		"VLC":      {"u", ":http-user-agent=X", ":http-referrer=https://a.test/"},
		"mpv":      {"u", "--user-agent=X", "--referrer=https://a.test/"},
		"Un autre": {"u"},
	} {
		if got := streamArgs(name, "u", h); !slices.Equal(got, want) {
			t.Error(name, got)
		}
	}
	list := []Player{{"wmp", "Windows Media Player"}, {"vlc", "VLC"}, {ID: SystemPlayer}}
	for id, want := range map[string]string{"": "vlc", "wmp": "wmp", SystemPlayer: "vlc", "parti": "vlc"} {
		if p, err := streamPlayer(list, id); err != nil || p.ID != want {
			t.Error(id, p, err)
		}
	}
	if _, err := streamPlayer(list[2:], ""); err != ErrNoPlayer {
		t.Error(err)
	}
}

func TestRelaisNecessaire(t *testing.T) {
	h := map[string]string{"Referer": "https://a.test/"}
	for _, c := range []struct {
		player, address string
		headers         map[string]string
		want            bool
	}{
		{"/snap/bin/vlc --started-from-file %U", "https://a.test/x", nil, true},
		{"/snap/bin/vlc %U", "udp://239.0.0.1:1234", nil, false},
		{"/usr/bin/vlc %U", "https://a.test/x", h, false},
		{"/usr/bin/totem %U", "https://a.test/x", nil, false},
		{"/usr/bin/totem %U", "https://a.test/x", h, true},
	} {
		if needsRelay(c.player, c.address, c.headers) != c.want {
			t.Error(c)
		}
	}
}

func TestVideoALaDemande(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/film.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,URI=\"a.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv/haut.m3u8\n")
		case "/v/haut.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXTINF:6,\na.mp4\n#EXT-X-ENDLIST\n")
		case "/direct.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv/direct.m3u8\n")
		case "/v/direct.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:9\n#EXTINF:6,\na.ts\n")
		case "/flux.ts":
			io.WriteString(w, "G@")
		default:
			w.WriteHeader(404)
		}
	}))
	defer far.Close()
	for path, want := range map[string]bool{"/film.m3u8": true, "/direct.m3u8": false, "/flux.ts": false, "/absent": false} {
		if got := onDemand(far.URL + path); got != want {
			t.Error(path, got)
		}
	}
	if a := snapArgs(true); a[0] != ":adaptive-use-access" || !slices.Contains(a, "--no-one-instance") {
		t.Error(a)
	}
	if a := snapArgs(false); a[0] != ":demux=avformat" {
		t.Error(a)
	}
}

// Un fichier vidéo arrive du relais en FTP (saut et pause) ; s'il arrive en HTTP (repli), par la lecture réseau de FFmpeg
// (avio), qui sait sauter dans le fichier. Une liste HLS reste en HTTP.
func TestAdresseSnap(t *testing.T) {
	for local, want := range map[string]string{
		"ftp://127.0.0.1:9/K/video.mp4":    "ftp://127.0.0.1:9/K/video.mp4",
		"http://127.0.0.1:9/K/video.mp4":   "avio://http://127.0.0.1:9/K/video.mp4",
		"http://127.0.0.1:9/K/video.mkv":   "avio://http://127.0.0.1:9/K/video.mkv",
		"http://127.0.0.1:9/K/chaine.m3u8": "http://127.0.0.1:9/K/chaine.m3u8",
	} {
		if got := snapAddress(local); got != want {
			t.Error(local, got)
		}
	}
}

// Un fichier vidéo (film libre en MP4) n'est pas une liste : seuls ses premiers octets sont lus, pas 8 Mo de film.
func TestPasUneListe(t *testing.T) {
	film := append([]byte("\x00\x00\x00\x20ftypisom"), make([]byte, 9<<20)...)
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(film) }))
	defer far.Close()
	b, _, err := fetchList(context.Background(), far.URL+"/video.mp4")
	if err != nil || len(b) > 10 {
		t.Fatal(err, len(b))
	}
	if onDemand(far.URL + "/video.mp4") {
		t.Fatal("un MP4 n'est pas une vidéo HLS")
	}
}
