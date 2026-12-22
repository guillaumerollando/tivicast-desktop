package tv

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTV se comporte comme une télé DLNA.
type fakeTV struct {
	mu         sync.Mutex
	state, uri string
	meta       string
	pos        int
	volume     string
	log        []string
	udn        string // « uuid:1 » par défaut
	stuck      bool   // SetVolume répond oui sans rien changer (Philips Titan OS)
	noVolume   bool   // SetVolume et GetVolume refusés
}

func (f *fakeTV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodGet {
		udn := f.udn
		if udn == "" {
			udn = "uuid:1"
		}
		fmt.Fprint(w, `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device><friendlyName>Salon (127.0.0.1)</friendlyName><UDN>`+udn+`</UDN><serviceList>
<service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/av</controlURL></service>
<service><serviceType>urn:schemas-upnp-org:service:RenderingControl:1</serviceType><controlURL>/rc</controlURL></service>
<service><serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType><controlURL>/cm</controlURL></service></serviceList></device></root>`)
		return
	}
	b, _ := io.ReadAll(r.Body)
	if err := xml.Unmarshal(b, new(struct{ XMLName xml.Name })); err != nil {
		w.WriteHeader(500)
		return
	}
	_, action, _ := strings.Cut(strings.Trim(r.Header.Get("SOAPACTION"), `"`), "#")
	if f.noVolume && strings.HasSuffix(action, "Volume") {
		w.WriteHeader(500)
		fmt.Fprint(w, "<errorCode>401</errorCode><errorDescription>Invalid Action</errorDescription>")
		return
	}
	out := ""
	switch action {
	case "SetAVTransportURI":
		f.uri, f.meta = tag(string(b), "CurrentURI"), tag(string(b), "CurrentURIMetaData")
	case "Play":
		f.state = "PLAYING"
	case "Pause":
		f.state = "PAUSED_PLAYBACK"
	case "Stop":
		f.state = "STOPPED"
	case "Seek":
		f.pos = int(seconds(tag(string(b), "Target")))
	case "SetVolume":
		if !f.stuck {
			f.volume = tag(string(b), "DesiredVolume")
		}
	case "GetTransportInfo":
		out = "<CurrentTransportState>" + f.state + "</CurrentTransportState>"
	case "GetPositionInfo":
		out = "<TrackDuration>1:40:00</TrackDuration><RelTime>" + hms(float64(f.pos)) + "</RelTime>"
	case "GetVolume":
		out = "<CurrentVolume>" + f.volume + "</CurrentVolume>"
	case "GetProtocolInfo":
		out = "<Sink>http-get:*:video/x-mkv:*,http-get:*:video/mpeg:*</Sink>"
	}
	if !strings.HasPrefix(action, "Get") {
		f.log = append(f.log, action)
	}
	fmt.Fprintf(w, `<s:Envelope xmlns:s="x"><s:Body><u:%sResponse xmlns:u="y">%s</u:%sResponse></s:Body></s:Envelope>`, action, out, action)
}

func manager(t *testing.T) (*Manager, *sync.Map) {
	saved := &sync.Map{}
	return &Manager{Log: slog.New(slog.DiscardHandler), OnChange: func() {}, Base: func(string) (string, error) { return "http://127.0.0.1:1", nil },
		OnProgress: func(key string, pos, dur float64, done bool) { saved.Store(key, []any{pos, dur, done}) }}, saved
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 100 {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("jamais arrivé : " + what)
}

func TestDLNA(t *testing.T) {
	f := &fakeTV{state: "NO_MEDIA_PRESENT", volume: "20"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	m, saved := manager(t)
	m.Known(Device{ID: "tv", Name: "Salon", Location: srv.URL + "/d.xml"})
	retyped := ""
	if err := m.Play(context.Background(), "tv", Media{Key: "a", Title: "Tom & <Jerry>", Path: "/m/x/f.mkv", Mime: "video/x-matroska", Subtitle: "/m/y/f.srt", Start: 600, Retype: func(m string) { retyped = m }}); err != nil {
		t.Fatal(err)
	}
	until(t, "reprise", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.pos == 600 })
	f.mu.Lock()
	if f.uri != "http://127.0.0.1:1/m/x/f.mkv" || !strings.Contains(f.meta, "Tom &amp; &lt;Jerry&gt;") || !strings.Contains(f.meta, "video/x-mkv") || !strings.Contains(f.meta, "f.srt") || f.pos != 600 {
		t.Fatalf("envoyé : %s %s %d", f.uri, f.meta, f.pos)
	}
	if retyped != "video/x-mkv" {
		t.Error("fichier pas servi sous le nom attendu par la télé :", retyped)
	}
	f.mu.Unlock()
	until(t, "lecture", func() bool { n := m.Now(); return n != nil && n.State == Playing && n.Dur == 6000 && n.Volume == 20 })
	since := m.Now().Since // la lecture se reconnaît d'un relevé à l'autre (bandeau « Rejoindre la lecture » du téléphone)
	if since == 0 {
		t.Fatal("pas de début de lecture")
	}
	ctx := context.Background()
	if err := m.Order(ctx, "toggle", 0); err != nil || m.Now().State != Paused {
		t.Fatal("pause", err)
	}
	_ = m.Order(ctx, "toggle", 0)
	_ = m.Order(ctx, "seek", 5990)
	_ = m.Order(ctx, "volume", 35)
	if n := m.Now(); n == nil || n.Since != since {
		t.Fatal("la même lecture a changé de début", since, n)
	}
	f.mu.Lock()
	if f.pos != 5990 || f.volume != "35" || f.state != "PLAYING" {
		t.Fatal(f.pos, f.volume, f.state)
	}
	f.mu.Unlock()
	time.Sleep(2500 * time.Millisecond)
	f.mu.Lock()
	f.state = "STOPPED" // fin du film
	f.mu.Unlock()
	until(t, "fin", func() bool { return m.Now() == nil })
	if v, _ := saved.Load("a"); fmt.Sprint(v) != "[5990 6000 true]" {
		t.Fatal("où en est la vidéo :", v)
	}
	if err := m.Play(ctx, "ailleurs", Media{Path: "/x"}); err != ErrGone {
		t.Fatal(err)
	}
}

// philips se comporte comme la vraie : le premier envoi se perd, et un déplacement est refusé tant qu'elle charge.
type philips struct {
	fakeTV
	sends int
	since time.Time
}

func (p *philips) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a := r.Header.Get("SOAPACTION")
	p.mu.Lock()
	if p.state == "TRANSITIONING" && p.sends > 1 && time.Since(p.since) > time.Second {
		p.state = "PLAYING"
	}
	refuse := strings.Contains(a, "#Seek") && p.state != "PLAYING"
	p.mu.Unlock()
	if refuse {
		w.WriteHeader(500)
		fmt.Fprint(w, "<errorCode>710</errorCode><errorDescription>Seek mode not supported</errorDescription>")
		return
	}
	p.fakeTV.ServeHTTP(w, r)
	if strings.Contains(a, "#Play") {
		p.mu.Lock()
		p.sends++
		p.since, p.state = time.Now(), "TRANSITIONING"
		if p.sends == 1 {
			p.state = "STOPPED"
		}
		p.mu.Unlock()
	}
}

func TestPhilips(t *testing.T) {
	f := &philips{fakeTV: fakeTV{state: "NO_MEDIA_PRESENT", volume: "20"}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	m, _ := manager(t)
	m.Known(Device{ID: "tv", Name: "Salon", Location: srv.URL + "/d.xml"})
	if err := m.Play(context.Background(), "tv", Media{Key: "a", Path: "/m/x/f.mkv", Mime: "video/x-matroska", Start: 600}); err != nil {
		t.Fatal(err)
	}
	until2 := time.Now().Add(20 * time.Second)
	for {
		f.mu.Lock()
		pos, log := f.pos, strings.Join(f.log, " ")
		f.mu.Unlock()
		if pos == 600 {
			if strings.Contains(log, "Stop") {
				t.Fatal("un « Stop » à vide ferme son lecteur : ", log)
			}
			break
		}
		if time.Now().After(until2) {
			t.Fatal("jamais reprise au bon endroit : ", log)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestCast(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	cert := srv.TLS.Certificates[0]
	srv.Close()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var mu sync.Mutex
	var loaded string
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		state := "PLAYING"
		for {
			_, ns, body, err := readFrame(c)
			if err != nil {
				return
			}
			var q map[string]any
			_ = json.Unmarshal([]byte(body), &q)
			say := func(kind string, status string) {
				_, _ = c.Write(frame("tivicast", ns, fmt.Sprintf(`{"type":%q,"requestId":%v,"status":%s}`, kind, q["requestId"], status)))
			}
			app := `{"volume":{"level":0.4},"applications":[{"appId":"CC1AD845","sessionId":"s","transportId":"t"}]}`
			switch q["type"] {
			case "LAUNCH", "GET_STATUS", "SET_VOLUME", "STOP":
				say("RECEIVER_STATUS", app)
			case "LOAD", "PAUSE", "PLAY", "SEEK":
				if q["type"] == "LOAD" {
					mu.Lock()
					loaded = body
					mu.Unlock()
				}
				if q["type"] == "PAUSE" {
					state = "PAUSED"
				}
				say("MEDIA_STATUS", `[{"mediaSessionId":3,"playerState":"`+state+`","currentTime":12,"media":{"duration":100}}]`)
			}
		}
	}()
	m, _ := manager(t)
	m.Known(Device{ID: "c", Name: "Chambre", Cast: l.Addr().String()})
	if err := m.Play(context.Background(), "c", Media{Key: "b", Title: "Direct", Path: "/s/k/d", HLS: "/h/k/chaine.m3u8", Mime: "video/mp2t", Live: true}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if !strings.Contains(loaded, "http://127.0.0.1:1/h/k/chaine.m3u8") || !strings.Contains(loaded, `"LIVE"`) {
		t.Fatal(loaded)
	}
	mu.Unlock()
	until(t, "lecture", func() bool { n := m.Now(); return n != nil && n.State == Playing && n.Volume == 40 })
	if err := m.Order(context.Background(), "toggle", 0); err != nil || m.Now().State != Paused {
		t.Fatal("pause", err)
	}
	if err := m.Order(context.Background(), "stop", 0); err != nil || m.Now() != nil {
		t.Fatal("arrêt", err)
	}
	if err := m.ShowImage(context.Background(), "c", Media{Title: "Plage", Path: "/m/x/plage.jpg", Mime: "image/jpeg"}); err != nil {
		t.Fatal("photo", err)
	}
	mu.Lock()
	if !strings.Contains(loaded, `"contentType":"image/jpeg"`) || !strings.Contains(loaded, `"streamType":"NONE"`) || strings.Contains(loaded, "currentTime") {
		t.Fatal(loaded)
	}
	mu.Unlock()
}

// pes fabrique un paquet qui porte une heure.
func pes(id int, t int64) []byte {
	p := bytes.Repeat([]byte{0xFF}, packet)
	copy(p, []byte{tsStart, 0x40 | byte(id>>8), byte(id), 0x10, 0, 0, 1, 0xE0, 0, 0, 0x80, 0x80, 5, 0x21, 0, 1, 0, 1})
	restamp(p[13:], t)
	return p
}

func TestLive(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/m.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=9,CODECS=\"hvc1\"\nx.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=2\nl.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=1\ny.m3u8\n")
	})
	mux.HandleFunc("/l.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:5\n#EXTINF:4,\n5.ts\n#EXT-X-DISCONTINUITY\n#EXTINF:4,\n6.ts\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/5.ts", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(append(pes(256, 900000), pes(256, 903600)...))
	})
	mux.HandleFunc("/6.ts", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(append(pes(256, 50), pes(256, 3650)...)) })
	up := httptest.NewServer(mux)
	defer up.Close()
	s := &Streams{}
	srv := httptest.NewServer(s)
	defer srv.Close()
	res, err := http.Get(srv.URL + s.Open(up.URL+"/m.m3u8", nil, true, "direct.ts"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	var got []int64
	for _, p := range packets(b) {
		got = append(got, pts(p))
	}
	if fmt.Sprint(got) != "[900000 903600 907200 910800]" || res.Header.Get("Content-Type") != "video/mp2t" {
		t.Fatal(got, res.Header)
	}
	if r, _ := http.Get(srv.URL + "/s/autre/x"); r.StatusCode != 404 {
		t.Fatal("une clé inconnue répond")
	}
}

func TestParse(t *testing.T) {
	base, _ := url.Parse("https://a.example/x/l.m3u8?k=1")
	p := parse([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:7\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\",IV=0x1\n#EXT-X-MAP:URI=\"i.mp4\"\n#EXT-X-BYTERANGE:10@5\n#EXTINF:6.0,\ns.mp4\n#EXT-X-BYTERANGE:10\n#EXTINF:6.0,\ns.mp4\n"), base)
	if len(p.list) != 2 || p.list[0].address != "https://a.example/x/s.mp4" || p.list[0].span != "bytes=5-14" || p.list[1].span != "bytes=15-24" ||
		p.list[1].seq != 8 || p.list[1].key != "https://a.example/x/k" || p.list[1].init != "https://a.example/x/i.mp4" {
		t.Fatalf("%+v", p)
	}
}

func TestLan(t *testing.T) {
	for a, want := range map[string]bool{"http://192.168.1.20:49152/d.xml": true, "http://example.com/d.xml": false, "https://192.168.1.2/": false, "http://8.8.8.8/": false} {
		if lan(a) != want {
			t.Error(a)
		}
	}
}

func TestShowImage(t *testing.T) {
	f := &fakeTV{state: "NO_MEDIA_PRESENT"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	m, _ := manager(t)
	m.Known(Device{ID: "tv", Name: "Salon", Location: srv.URL + "/d.xml"})
	if err := m.ShowImage(context.Background(), "tv", Media{Title: "Plage", Path: "/m/x/plage.jpg", Mime: "image/jpeg"}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.uri != "http://127.0.0.1:1/m/x/plage.jpg" || !strings.Contains(f.meta, "object.item.imageItem.photo") || !strings.Contains(f.meta, "image/jpeg:DLNA.ORG_PN=JPEG_LRG") || f.state != "PLAYING" {
		t.Fatalf("envoyé : %s %s %s", f.uri, f.meta, f.state)
	}
	if m.Now() != nil {
		t.Fatal("une photo n'a pas de barre de lecture")
	}
	if err := m.ShowImage(context.Background(), "ailleurs", Media{Path: "/x", Mime: "image/jpeg"}); err != ErrGone {
		t.Fatal(err)
	}
}

// « Ajouter une télé par adresse IP » : sa description est cherchée aux chemins habituels ; rien à l'adresse : ErrNotFound.
func TestAjoutParAdresse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dmr.xml" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<root><device><friendlyName>Salon</friendlyName><UDN>uuid:salon</UDN><serviceList><service>`+
			`<serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/av</controlURL></service></serviceList></device></root>`)
	}))
	defer srv.Close()
	m := &Manager{OnChange: func() {}}
	d, err := m.AddByIP(context.Background(), strings.TrimPrefix(srv.URL, "http://"))
	if err != nil || d.Name != "Salon" || !strings.HasSuffix(d.Location, "/dmr.xml") {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := m.AddByIP(context.Background(), "8.8.8.8"); err != ErrNotFound {
		t.Fatal("adresse hors de la maison acceptée")
	}
}
