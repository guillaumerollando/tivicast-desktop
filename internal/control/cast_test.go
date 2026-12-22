package control

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// fakeTV : une télé DLNA qui retient ce qu'on lui envoie. refuse : elle répond par une erreur à SetAVTransportURI.
type fakeTV struct {
	mu      sync.Mutex
	sent    []string // descriptions (DIDL) reçues
	state   string
	refuse  bool
	actions []string
	srv     *httptest.Server
}

func newFakeTV(t *testing.T) *fakeTV {
	f := &fakeTV{state: "STOPPED"}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		if r.Method == "GET" {
			fmt.Fprint(w, `<root><device><friendlyName>Salon</friendlyName><UDN>uuid:1</UDN><serviceList><service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/av</controlURL></service></serviceList></device></root>`)
			return
		}
		a := r.Header.Get("SOAPACTION")
		f.actions = append(f.actions, a[strings.Index(a, "#")+1:len(a)-1])
		switch {
		case strings.Contains(a, "#SetAV"):
			if f.refuse {
				w.WriteHeader(500)
				fmt.Fprint(w, `<s:Envelope><s:Body><s:Fault><detail><UPnPError><errorCode>714</errorCode><errorDescription>Illegal MIME-type</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
				return
			}
			f.sent = append(f.sent, html.UnescapeString(regexp.MustCompile(`(?s)<CurrentURIMetaData>(.*?)</CurrentURIMetaData>`).FindStringSubmatch(string(b))[1]))
			f.state = "STOPPED"
		case strings.Contains(a, "#Play"):
			f.state = "PLAYING"
		case strings.Contains(a, "#Pause"):
			f.state = "PAUSED_PLAYBACK"
		}
		fmt.Fprintf(w, `<x><CurrentTransportState>%s</CurrentTransportState><TrackDuration>0:45:00</TrackDuration><RelTime>0:00:30</RelTime></x>`, f.state)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTV) last() (string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) == 0 {
		return "", 0
	}
	return f.sent[len(f.sent)-1], len(f.sent)
}

func fixture(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "inside", "testdata", from))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func fetch(t *testing.T, address string) (string, http.Header) {
	t.Helper()
	r, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b), r.Header
}

// L'écran « En cours » a ce que le téléphone a : les voix du fichier, les sous-titres posés à côté (choisis dans la langue de
// la fenêtre, changés, décalés, ajoutés), l'épisode suivant ; et l'échec dit avec ses raisons.
func TestEnCours(t *testing.T) {
	fake := newFakeTV(t)
	s, c, _ := start(t)
	dir := t.TempDir()
	fixture(t, "mp4voix.mp4", filepath.Join(dir, "Serie.S01E01.mp4"))
	fixture(t, "mp4voix.mp4", filepath.Join(dir, "Serie.S01E02.mp4"))
	srt := "1\n00:00:01,000 --> 00:00:02,000\nBonjour\n"
	_ = os.WriteFile(filepath.Join(dir, "Serie.S01E01.fr.srt"), []byte(srt), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "Serie.S01E01.en.srt"), []byte(strings.ReplaceAll(srt, "Bonjour", "Hello")), 0o600)
	_ = s.Engine.Config.Update(func(d *config.Data) error { d.AutostartSet, d.Lang = true, "fr"; return nil })
	if err := s.Engine.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	id := ""
	for range 100 {
		for _, it := range s.Engine.Catalog.Since("", 0).Items {
			if strings.HasSuffix(it.Path, "E01.mp4") && len(it.Subtitles) == 2 {
				id = it.ID
			}
		}
		if id != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.tv.Known(tv.Device{ID: "tv", Name: "Salon", Location: fake.srv.URL})
	send(t, c, "POST", "/api/tv", `{"id":"tv"}`)
	if code, b := send(t, c, "POST", "/api/watch/"+id+"?restart", ""); code != 200 {
		t.Fatal(code, b)
	}
	didl, _ := fake.last()
	sub := regexp.MustCompile(`<sec:CaptionInfo sec:type="srt">(.*?)</sec:CaptionInfo>`).FindStringSubmatch(didl)
	video := regexp.MustCompile(`<res protocolInfo="http-get:\*:video[^"]*">(.*?)</res>`).FindStringSubmatch(didl)
	if sub == nil || video == nil {
		t.Fatal("pas de sous-titres annoncés", didl)
	}
	if b, h := fetch(t, sub[1]); !strings.Contains(b, "Bonjour") || h.Get("Content-Type") != "text/srt; charset=utf-8" {
		t.Fatal("français attendu (langue de la fenêtre)", b)
	}
	// Ceux que la télé cherche à côté de la vidéo, et l'en-tête des télés Samsung.
	if b, _ := fetch(t, strings.TrimSuffix(video[1], ".mp4")+".srt"); !strings.Contains(b, "Bonjour") {
		t.Fatal("media.srt", b)
	}
	if _, h := fetch(t, video[1]); h.Get("CaptionInfo.sec") != sub[1] {
		t.Fatal("CaptionInfo.sec", h)
	}
	// Télé DLNA et MP4 : les sous-titres sont aussi intégrés à la vidéo (piste de texte), comme le fait le téléphone.
	if b, _ := fetch(t, video[1]); !strings.Contains(b, "tx3g") || !strings.Contains(b, "Bonjour") {
		t.Fatal("sous-titres non intégrés au MP4", video[1])
	}
	st := get(t, c, "")
	since := st.Cast.Since // le début de la lecture : le même après les renvois (sous-titres), pour le téléphone relié
	if since == 0 {
		t.Fatal("pas de début de lecture")
	}
	m := st.CastMore
	if m == nil || len(m.Voices) != 2 || m.Voices[0].Lang != "fr" || len(m.Subs) != 2 || m.Subs[m.Sub].Lang != "fr" || m.Next == nil || !strings.Contains(m.Next.Title, "E02") {
		t.Fatalf("écran : %+v", m)
	}
	waitPlaying := func(n int) string {
		t.Helper()
		for range 100 {
			if d, k := fake.last(); k >= n {
				return d
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("vidéo pas renvoyée")
		return ""
	}
	// Aucun : la vidéo est renvoyée sans sous-titres.
	if code, b := send(t, c, "POST", "/api/cast/subtitle", `{"value":-1}`); code >= 300 {
		t.Fatal(code, b)
	}
	if d := waitPlaying(2); strings.Contains(d, "CaptionInfo") {
		t.Fatal("encore des sous-titres", d)
	}
	// L'anglais, puis décalé d'une seconde : un seul renvoi pour deux appuis rapprochés.
	en := 1 - m.Sub
	send(t, c, "POST", "/api/cast/subtitle", fmt.Sprintf(`{"value":%d}`, en))
	waitPlaying(3)
	send(t, c, "POST", "/api/cast/subtitle/delay", `{"value":0.5}`)
	send(t, c, "POST", "/api/cast/subtitle/delay", `{"value":0.5}`)
	if st := get(t, c, ""); st.CastMore.Delay != 1 {
		t.Fatal(st.CastMore.Delay)
	}
	d := waitPlaying(4)
	sub = regexp.MustCompile(`<sec:CaptionInfo sec:type="srt">(.*?)</sec:CaptionInfo>`).FindStringSubmatch(d)
	if b, _ := fetch(t, sub[1]); !strings.Contains(b, "00:00:02,000 --> 00:00:03,000\nHello") {
		t.Fatal("décalage", b)
	}
	if _, k := fake.last(); k != 4 {
		t.Fatal("renvois", k)
	}
	if st := get(t, c, ""); st.Cast == nil || st.Cast.Since != since {
		t.Fatal("renvoyée, la même lecture a changé de début", since, st.Cast)
	}
	// Un fichier ajouté, et un fichier illisible.
	added := filepath.Join(t.TempDir(), "Mes sous-titres.vtt")
	_ = os.WriteFile(added, []byte("WEBVTT\n\n00:05.000 --> 00:06.000\nAjouté\n"), 0o600)
	if code, b := send(t, c, "POST", "/api/cast/subtitle/file", fmt.Sprintf(`{"path":%q}`, added)); code >= 300 {
		t.Fatal(code, b)
	}
	if st := get(t, c, ""); len(st.CastMore.Subs) != 3 || st.CastMore.Sub != 2 || st.CastMore.Subs[2].Name != "Mes sous-titres.vtt" {
		t.Fatalf("%+v", st.CastMore)
	}
	_ = os.WriteFile(added, []byte("rien"), 0o600)
	if code, b := send(t, c, "POST", "/api/cast/subtitle/file", fmt.Sprintf(`{"path":%q}`, added)); code < 400 || !strings.Contains(b, "sous_titres_illisibles") {
		t.Fatal(code, b)
	}
	send(t, c, "POST", "/api/cast/subtitle/done", "")

	// La télé refuse : l'écran dit pourquoi, avec ce qu'elle a répondu ; la fenêtre ne le répète pas en bulle.
	fake.mu.Lock()
	fake.refuse = true
	fake.mu.Unlock()
	if code, b := send(t, c, "POST", "/api/watch/"+id+"?restart", ""); code < 400 || !strings.Contains(b, "tele_echec_montre") {
		t.Fatal(code, b)
	}
	if st := get(t, c, ""); st.Cast == nil || st.Cast.State != tv.Failed || st.Cast.Error != "tele_refuse_detail" || !strings.Contains(st.Cast.Detail, "714 Illegal MIME-type") {
		t.Fatalf("%+v", st.Cast)
	}
}

// Un MKV avec ses propres sous-titres et des chapitres : « Déjà dans la vidéo », et « Passer l'intro » d'après ses chapitres.
func TestEnCoursMKV(t *testing.T) {
	fake := newFakeTV(t)
	s, c, _ := start(t)
	dir := t.TempDir()
	fixture(t, "voix.mkv", filepath.Join(dir, "Film.2020.mkv"))
	_ = os.WriteFile(filepath.Join(dir, "Film.2020.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nX\n"), 0o600)
	_ = s.Engine.Config.Update(func(d *config.Data) error { d.AutostartSet = true; return nil })
	if err := s.Engine.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	id := ""
	for range 100 {
		if p := s.Engine.Catalog.Since("", 0); len(p.Items) == 1 && len(p.Items[0].Subtitles) == 1 {
			id = p.Items[0].ID
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.tv.Known(tv.Device{ID: "tv", Name: "Salon", Location: fake.srv.URL})
	send(t, c, "POST", "/api/tv", `{"id":"tv"}`)
	if code, b := send(t, c, "POST", "/api/watch/"+id, ""); code != 200 {
		t.Fatal(code, b)
	}
	if d, _ := fake.last(); strings.Contains(d, "CaptionInfo") {
		t.Fatal("la vidéo a ses sous-titres : rien d'autre par-dessus", d)
	}
	for range 100 {
		st := get(t, c, "")
		if m := st.CastMore; m != nil && len(m.Skips) == 2 {
			if len(m.InVideo) != 2 || m.InVideo[0] != "fr" || m.Sub != -1 || m.Skips[0].Kind != "intro" || m.Skips[0].End != 1 || m.Skips[1].Kind != "credits" {
				t.Fatalf("%+v", m)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("pas de passages trouvés", get(t, c, "").CastMore)
}
