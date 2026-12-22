package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var far2 = time.Unix(1, 0)

func get(t *testing.T, u string, h map[string]string) (int, string) {
	t.Helper()
	q, _ := http.NewRequest("GET", u, nil)
	for k, v := range h {
		q.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestRelais(t *testing.T) {
	var far *httptest.Server
	far = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get("User-Agent") != "TV" || q.Header.Get("Referer") != "https://a.test/" {
			w.WriteHeader(403)
			return
		}
		switch q.URL.Path {
		case "/depart":
			http.Redirect(w, q, "/ailleurs/liste.m3u8?jeton=a%2Fb", 302)
		case "/ailleurs/liste.m3u8":
			if q.URL.RawQuery != "jeton=a%2Fb" {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, "#EXTM3U\r\n#EXT-X-KEY:METHOD=AES-128,URI=\"/cle\",IV=0x1\r\n#EXTINF:4,\r\nmorceau%20un.ts?x=1\r\n"+far.URL+"/deux.ts\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"skd://x\"\n")
		case "/cle":
			io.WriteString(w, "clé")
		case "/ailleurs/morceau un.ts":
			http.ServeContent(w, q, "a.ts", far2, strings.NewReader("0123456789"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer far.Close()
	r := &Relay{}
	start, err := r.Open(far.URL+"/depart", map[string]string{"User-Agent": "TV", "Referer": "https://a.test/"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(start, "http://127.0.0.1:") {
		t.Fatal(start)
	}
	code, list := get(t, start, nil)
	if code != 200 || strings.Count(list, r.base+"/") != 3 || strings.Contains(list, "\n"+far.URL) || !strings.Contains(list, "skd://x") {
		t.Fatal(code, list)
	}
	lines := strings.Split(list, "\n")
	if code, b := get(t, attribute.FindStringSubmatch(lines[1])[1], nil); code != 200 || b != "clé" {
		t.Error(code, b)
	}
	if code, b := get(t, lines[3], map[string]string{"Range": "bytes=2-4"}); code != 206 || b != "234" {
		t.Error(code, b)
	}
	if code, _ := get(t, lines[4], nil); code != 404 { // la réponse du serveur est rendue telle quelle
		t.Error(code)
	}
	key := strings.Split(start, "/")[3]
	if code, _ := get(t, strings.Replace(start, key, "autre", 1), nil); code != 404 {
		t.Error("ouvert sans la clé")
	}
	for range kept {
		_, _ = r.Open(far.URL, nil, false)
	}
	if code, _ := get(t, start, nil); code != 404 {
		t.Error("une vieille chaîne reste ouverte")
	}
}

func TestMeilleureQualite(t *testing.T) {
	got := string(keepBest([]byte("#EXTM3U\r\n#EXT-X-MEDIA:TYPE=AUDIO,URI=\"a\"\r\n#EXT-X-STREAM-INF:BANDWIDTH=100,AVERAGE-BANDWIDTH=900\r\nbas\r\n#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=1,BANDWIDTH=500\r\nhaut\r\n#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=900,URI=\"i\"\r\n")))
	if want := "#EXTM3U\n#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=1,BANDWIDTH=500\nhaut\n#EXT-X-MEDIA:TYPE=AUDIO,URI=\"a\"\n"; got != want {
		t.Errorf("%q", got)
	}
	if s := "#EXTM3U\n#EXTINF:4,\na.ts\n"; string(keepBest([]byte(s))) != s {
		t.Error("liste de morceaux modifiée")
	}
}

// Listes fabriquées dans une page : servies telles quelles, gardées, adresse introuvable sans la bonne clé.
func TestListesGardees(t *testing.T) {
	var r Relay
	u, err := r.Put([]byte("#EXTM3U\n"), "application/vnd.apple.mpegurl", "master.m3u8")
	if err != nil || !strings.HasPrefix(u, "http://127.0.0.1:") || !strings.HasSuffix(u, "/master.m3u8") {
		t.Fatal(u, err)
	}
	if code, body := get(t, u, nil); code != 200 || body != "#EXTM3U\n" {
		t.Error(code, body)
	}
	if !r.IsInline(u) || r.IsInline(r.Base()+"/x/AUTRE/master.m3u8") || r.IsInline("https://a.test/x/1/m.m3u8") {
		t.Error("IsInline")
	}
	if code, _ := get(t, r.Base()+"/x/AUTRE/master.m3u8", nil); code != 404 {
		t.Error(code)
	}
	for i := 0; i < keptInline; i++ {
		_, _ = r.Put([]byte("k"), "application/octet-stream", "key.bin")
	}
	if code, _ := get(t, u, nil); code != 404 || r.IsInline(u) {
		t.Error("la plus ancienne reste", code)
	}
}
