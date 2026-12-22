package control

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestNePlusAfficher(t *testing.T) {
	_, c, _ := start(t)
	for _, site := range []string{"exemple.test", "exemple.test", "Autre.test"} {
		if code, _ := send(t, c, "POST", "/api/browser/mute", `{"Site":"`+site+`"}`); code != 204 {
			t.Fatal(code)
		}
	}
	if code, _ := send(t, c, "POST", "/api/browser/mute", `{"Site":"a/b"}`); code != 400 {
		t.Error(code)
	}
	_, body := send(t, c, "GET", "/api/browser/home", "")
	var h struct{ Muted []string }
	_ = json.Unmarshal([]byte(body), &h)
	if strings.Join(h.Muted, " ") != "exemple.test autre.test" {
		t.Error(h.Muted)
	}
}

func TestSignalerCeSite(t *testing.T) {
	s, _, _ := start(t)
	on := true
	var q SiteReport
	_ = json.Unmarshal([]byte(`{"URL":"https://www.exemple.test/film/12","Blocked":{"pub.test":3,"pop.test":1},"DRM":true,
		"Found":[{"Host":"cdn.test","HLS":true,"Dur":1500},{"Host":"pub.test","Dur":15}]}`), &q)
	q.Popups = &on
	m, err := url.Parse(s.siteMail(q))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := url.ParseQuery(m.RawQuery)
	body := v.Get("body")
	for _, want := range []string{"Page : https://www.exemple.test/film/12", "Blocage des fenêtres de pub : actif",
		"Fenêtres de pub bloquées sur la page : 4 (pub.test ×3, pop.test ×1)", "Vidéo protégée (DRM) : oui",
		"Vidéos repérées : 2 (cdn.test HLS 1500 s, pub.test 15 s)"} {
		if !strings.Contains(body, want) {
			t.Error(want, "\n", body)
		}
	}
	if m.Opaque != "support@rollandostudio.com" || !strings.HasPrefix(v.Get("subject"), "[Site] exemple.test") {
		t.Error(m)
	}
}

// La liste fabriquée dans la page, de bout en bout : clé attendue, puis liste servie par le relais, clé comprise.
func TestListeDeLaPage(t *testing.T) {
	s, c, _ := start(t)
	key := []byte("0123456789abcdef")
	seg := encrypt(t, tsPackets(40), key, 0)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") == "" || r.Header.Get("Origin") == "" {
			w.WriteHeader(403)
			return
		}
		_, _ = w.Write(seg)
	}))
	defer site.Close()
	variant := "#EXTM3U\n#EXTINF:4,\nseg-0.html\n#EXT-X-ENDLIST\n"
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=640x360\ndata:application/vnd.apple.mpegurl;base64," +
		base64.StdEncoding.EncodeToString([]byte(variant)) + "\n"
	ask := func(k string) (int, string) {
		b, _ := json.Marshal(InlineList{Text: master, Frame: site.URL + "/embed/1", Key: k, UA: "essai"})
		return send(t, c, "POST", "/api/browser/inline", string(b))
	}
	if code, _ := ask(""); code != 409 {
		t.Fatal("sans clé :", code)
	}
	code, body := ask(hex.EncodeToString(key))
	var f InlineFound
	if code != 200 || json.Unmarshal([]byte(body), &f) != nil || !f.Key || f.Dur != 4 {
		t.Fatal(code, body)
	}
	if again, b2 := ask(hex.EncodeToString(key)); again != 200 || !strings.Contains(b2, f.URL) {
		t.Error("redemandée :", b2)
	}
	read := func(u string) string {
		res, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	m := read(f.URL)
	vu := strings.Split(strings.TrimSpace(m), "\n")[2]
	v := read(vu)
	if !strings.Contains(v, `#EXT-X-KEY:METHOD=AES-128,URI="`) || !strings.Contains(v, site.URL+"/embed/seg-0.html") {
		t.Fatal(v)
	}
	k := strings.Split(strings.Split(v, `URI="`)[1], `"`)[0]
	if read(k) != string(key) {
		t.Error("clé")
	}
	if h, ok := s.inline.headersOf(f.URL); !ok || h["Referer"] != site.URL+"/embed/1" || h["User-Agent"] != "essai" {
		t.Error(h)
	}
}
