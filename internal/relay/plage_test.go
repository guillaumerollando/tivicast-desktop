package relay

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// Un film entier dans un seul fichier, découpé par des plages (#EXT-X-BYTERANGE, Flow sur Arte) : pour le VLC de « snap »,
// qui ne demande pas de plage, chaque morceau a sa propre adresse, et le relais ne demande au serveur que ce morceau. Avant,
// VLC lisait le fichier depuis le début jusqu'au morceau voulu : 240 Mo pour un saut de 10 minutes.
func TestMorceauxDecoupes(t *testing.T) {
	film := "IIIIaaaabbbbbbcccc"
	var asked []string
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/v.m3u8":
			w.Write([]byte("#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MAP:URI=\"film.mp4?j=1\",BYTERANGE=\"4@0\"\n" +
				"#EXTINF:6.000,\n#EXT-X-BYTERANGE:4@4\nfilm.mp4?j=1\n" +
				"#EXTINF:6.000,\n#EXT-X-BYTERANGE:6\nfilm.mp4?j=1\n" +
				"#EXTINF:6.000,\nautre.mp4\n" +
				"#EXTINF:6.000,\n#EXT-X-BYTERANGE:4\nfilm.mp4?j=1\n#EXT-X-ENDLIST\n"))
		case "/film.mp4":
			asked = append(asked, q.Header.Get("Range"))
			http.ServeContent(w, q, "film.mp4", far2, strings.NewReader(film))
		default:
			w.WriteHeader(404)
		}
	}))
	defer far.Close()
	r := &Relay{}
	start, _ := r.Open(far.URL+"/v.m3u8", nil, true)
	_, list := get(t, start, nil)
	if strings.Contains(list, "BYTERANGE") || strings.Contains(list, far.URL) {
		t.Fatalf("plages restées dans la liste :\n%s", list)
	}
	links := regexp.MustCompile(`(?m)^http\S+|URI="([^"]+)"`).FindAllStringSubmatch(list, -1)
	var urls []string
	for _, m := range links {
		urls = append(urls, m[0])
		if m[1] != "" {
			urls[len(urls)-1] = m[1]
		}
	}
	if len(urls) != 5 || !strings.HasSuffix(urls[3], "/autre.mp4") {
		t.Fatalf("adresses : %q", urls)
	}
	for i, want := range []string{"IIII", "aaaa", "bbbbbb", "", "cccc"} {
		if want == "" {
			continue
		}
		if code, b := get(t, urls[i], nil); code != 200 || b != want {
			t.Errorf("morceau %d : %d %q, attendu %q", i, code, b, want)
		}
	}
	if strings.Join(asked, " ") != "bytes=0-3 bytes=4-7 bytes=8-13 bytes=14-17" {
		t.Errorf("plages demandées au serveur : %q", asked)
	}
	// Le lecteur demande une partie du morceau (reprise) : la plage s'ajoute à celle du morceau.
	q, _ := http.NewRequest("GET", urls[2], nil)
	q.Header.Set("Range", "bytes=2-")
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 206 || res.Header.Get("Content-Range") != "bytes 2-5/6" || res.ContentLength != 4 {
		t.Errorf("reprise : %d %q %d", res.StatusCode, res.Header.Get("Content-Range"), res.ContentLength)
	}
	// Les autres lecteurs (télés) gardent la liste d'origine, qu'ils savent lire.
	other, _ := r.Open(far.URL+"/v.m3u8", nil, false)
	if _, l := get(t, other, nil); strings.Count(l, "BYTERANGE") != 4 {
		t.Errorf("liste d'une télé changée :\n%s", l)
	}
}
