package relay

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Retour du 22/12 : aucun film libre (MP4 d'Internet Archive) ne se lisait dans le VLC de snap. Le relais servait le fichier
// sous « chaine.m3u8 » : VLC le prenait pour une liste M3U et refusait de l'ouvrir. Un fichier vidéo garde son extension ;
// la redirection d'Internet Archive est suivie, et les plages (reprise, saut dans le film) passent.
func TestFichierVideo(t *testing.T) {
	film := bytes.Repeat([]byte("0123456789"), 1000)
	copy(film, "\x00\x00\x00\x20ftypisom")
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/download/film_libre/Film%20libre.mp4", "/download/film_libre/Film libre.mp4":
			http.Redirect(w, q, "/0/items/film_libre/Film%20libre.mp4", http.StatusFound)
		case "/0/items/film_libre/Film libre.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			http.ServeContent(w, q, "", time.Unix(1, 0), bytes.NewReader(film))
		default:
			w.WriteHeader(404)
		}
	}))
	defer far.Close()
	r := &Relay{}
	local, err := r.Open(far.URL+"/download/film_libre/Film%20libre.mp4", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(local, "/video.mp4") || strings.Contains(local, "Film") {
		t.Fatal(local)
	}
	if code, b := get(t, local, nil); code != 200 || b != string(film) {
		t.Fatal(code, len(b))
	}
	q, _ := http.NewRequest("GET", local, nil)
	q.Header.Set("Range", "bytes=9000-")
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || res.Header.Get("Content-Range") != "bytes 9000-9999/10000" || string(b) != string(film[9000:]) {
		t.Fatal(res.StatusCode, res.Header, len(b))
	}
}

// Le nom de l'adresse locale : l'extension d'un fichier vidéo, sinon (liste HLS, adresse sans extension) « chaine.m3u8 ».
func TestNomLocal(t *testing.T) {
	r := &Relay{}
	for address, want := range map[string]string{
		"https://archive.org/download/x/film.MP4":    "/video.mp4",
		"http://serveur.test/movie/u/p/12.mkv":       "/video.mkv",
		"http://serveur.test/live/u/p/12.ts":         "/video.ts",
		"https://cdn.test/live/index.m3u8?jeton=a":   first,
		"http://serveur.test/live/u/p/12":            first,
		"https://cdn.test/hls/master.m3u8/suite.mp4": "/video.mp4",
	} {
		if got, _ := r.Open(address, nil, false); !strings.HasSuffix(got, want) {
			t.Errorf("%s → %s", address, got)
		}
	}
}

// Un saut dans un film libre ne repasse pas par la redirection d'Internet Archive : le fichier est redemandé là où elle
// menait. Si ce serveur ne le rend plus, on repasse par l'adresse d'origine.
func TestRedirectionGardee(t *testing.T) {
	film := bytes.Repeat([]byte("0123456789"), 1000)
	redirects, gone := 0, false
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/download/film/film.mp4":
			redirects++
			to := "/1/items/film/film.mp4"
			if gone {
				to = "/2/items/film/film.mp4"
			}
			http.Redirect(w, q, to, http.StatusFound)
		case "/1/items/film/film.mp4", "/2/items/film/film.mp4":
			if gone && strings.HasPrefix(q.URL.Path, "/1/") {
				w.WriteHeader(404)
				return
			}
			http.ServeContent(w, q, "", time.Unix(1, 0), bytes.NewReader(film))
		default:
			w.WriteHeader(404)
		}
	}))
	defer far.Close()
	r := &Relay{}
	local, _ := r.Open(far.URL+"/download/film/film.mp4", nil, false)
	for _, at := range []string{"bytes=0-", "bytes=5000-", "bytes=9000-"} {
		if code, b := get(t, local, map[string]string{"Range": at}); code != 206 || len(b) == 0 {
			t.Fatal(at, code, len(b))
		}
	}
	if redirects != 1 {
		t.Fatalf("%d redirections pour 3 demandes", redirects)
	}
	gone = true
	if code, b := get(t, local, map[string]string{"Range": "bytes=9990-"}); code != 206 || b != "0123456789" {
		t.Fatal(code, b)
	}
	if redirects != 2 {
		t.Fatal(redirects)
	}
}
