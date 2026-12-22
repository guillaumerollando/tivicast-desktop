package tv

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

// Rien ne part sur le réseau de la maison pendant les essais : ni recherche SSDP, ni mDNS.
func init() { interfaces = func() ([]net.Interface, []netip.Addr) { return nil, nil } }

// Relevés de la Philips 55OLED760 (téléphone, AwakeTest) : en veille, ses annonces d'autres services ne la font pas
// passer pour allumée.
func TestMessageDeRecepteur(t *testing.T) {
	for _, m := range []string{
		"NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nNT: urn:schemas-tpv-org:service:PhotoFrame:1\r\nNTS: ssdp:alive\r\nUSN: uuid:1234::urn:schemas-tpv-org:service:PhotoFrame:1\r\n",
		"NOTIFY * HTTP/1.1\r\nNT: upnp:rootdevice\r\nNTS: ssdp:alive\r\nUSN: uuid:1::upnp:rootdevice\r\n",
	} {
		if rendererMessage([]byte(m)) {
			t.Errorf("veille prise pour allumée : %q", m)
		}
	}
	for _, m := range []string{
		"HTTP/1.1 200 OK\r\nST: urn:schemas-upnp-org:device:MediaRenderer:1\r\nUSN: uuid:1::urn:schemas-upnp-org:device:MediaRenderer:1\r\n",
		"NOTIFY * HTTP/1.1\r\nNT: urn:schemas-upnp-org:service:AVTransport:1\r\nNTS: ssdp:alive\r\n",
	} {
		if !rendererMessage([]byte(m)) {
			t.Errorf("récepteur non reconnu : %q", m)
		}
	}
}

// sleepyTV : une télé DLNA comme la Philips, qu'on allume, met en veille (son récepteur répond, son service Google Cast
// est fermé) ou éteint (plus rien ne répond), toujours à la même adresse.
type sleepyTV struct {
	t                *testing.T
	dlnaAt, castAt   string
	mu               sync.Mutex
	state            string
	sent             int
	dlnaSrv, castSrv *http.Server
}

func newSleepyTV(t *testing.T) *sleepyTV {
	f := &sleepyTV{t: t, state: "STOPPED"}
	f.dlnaAt, f.castAt = freeAddr(t), freeAddr(t)
	_, castInfoPort, _ = net.SplitHostPort(f.castAt)
	t.Cleanup(func() { castInfoPort = "8008"; f.off() })
	return f
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func (f *sleepyTV) serve(at string, h http.HandlerFunc) *http.Server {
	var l net.Listener
	var err error
	for range 50 { // l'adresse vient d'être libérée
		if l, err = net.Listen("tcp4", at); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		f.t.Fatal(err)
	}
	s := &http.Server{Handler: h}
	go s.Serve(l)
	return s
}

func (f *sleepyTV) dlna(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodGet {
		fmt.Fprint(w, `<root><device><friendlyName>Salon</friendlyName><UDN>uuid:salon</UDN><serviceList><service>`+
			`<serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/av</controlURL></service></serviceList></device></root>`)
		return
	}
	if strings.Contains(r.Header.Get("SOAPACTION"), "#SetAVTransportURI") {
		f.sent++
	}
	fmt.Fprintf(w, "<x><CurrentTransportState>%s</CurrentTransportState></x>", f.state)
}

func (f *sleepyTV) on() {
	f.off()
	f.dlnaSrv = f.serve(f.dlnaAt, f.dlna)
	f.castSrv = f.serve(f.castAt, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"name":"Salon"}`) })
}

func (f *sleepyTV) standby() {
	f.off()
	f.dlnaSrv = f.serve(f.dlnaAt, f.dlna)
}

func (f *sleepyTV) off() {
	for _, s := range []*http.Server{f.dlnaSrv, f.castSrv} {
		if s != nil {
			s.Close()
		}
	}
	f.dlnaSrv, f.castSrv = nil, nil
}

// shown : la télé est proposée (liste de l'en-tête, sans télé choisie), et avec quel état quand elle est la télé choisie.
func shown(m *Manager, id string) (listed, chosenOnline, chosenListed bool) {
	all, _ := m.List("")
	listed = len(all) == 1 && all[0].ID == id && all[0].Online
	mine, _ := m.List(id)
	for _, d := range mine {
		if d.ID == id {
			chosenListed, chosenOnline = true, d.Online
		}
	}
	return
}

// Une télé allumée est proposée ; en veille ou éteinte, elle ne l'est plus (choisie, elle reste « éteinte ? ») ; rallumée,
// elle revient d'elle-même. Rien n'est envoyé à une télé en veille.
func TestAllumeeEteinteRallumee(t *testing.T) {
	f := newSleepyTV(t)
	changes := 0
	m := &Manager{OnChange: func() { changes++ }, Base: func(string) (string, error) { return "http://127.0.0.1:1", nil }}
	m.Known(Device{ID: "salon", Name: "Salon", Location: "http://" + f.dlnaAt + "/dmr.xml"})
	// Avant la première revue, la télé gardée reste la télé choisie (le temps de la vérifier).
	if !m.Awake("salon") {
		t.Fatal("télé gardée écartée avant d'avoir été vérifiée")
	}

	f.on()
	m.scan(false, false)
	if l, on, _ := shown(m, "salon"); !l || !on || !m.Awake("salon") {
		t.Fatal("télé allumée non proposée")
	}

	f.standby() // le récepteur répond encore, le service Google Cast est fermé
	m.scan(false, false)
	if l, on, cl := shown(m, "salon"); l || on || !cl || m.Awake("salon") {
		t.Fatalf("télé en veille proposée (liste %v, allumée %v, choisie montrée %v)", l, on, cl)
	}
	if err := m.Play(context.Background(), "salon", Media{Key: "k", Path: "/v", Mime: "video/mp4"}); !errors.Is(err, ErrGone) || f.sent != 0 {
		t.Fatalf("vidéo envoyée à une télé en veille : %v, %d envois", err, f.sent)
	}

	f.mu.Lock()
	f.state = "PLAYING" // une autre appli y lit une vidéo : elle est allumée
	f.mu.Unlock()
	m.scan(false, false)
	if !m.Awake("salon") {
		t.Fatal("télé qui lit une vidéo prise pour éteinte")
	}
	f.mu.Lock()
	f.state = "STOPPED"
	f.mu.Unlock()

	f.off() // plus rien ne répond
	m.scan(false, false)
	if l, on, cl := shown(m, "salon"); l || on || !cl || m.Awake("salon") {
		t.Fatal("télé éteinte proposée")
	}

	f.on() // rallumée : elle revient seule
	m.scan(false, false)
	if l, on, _ := shown(m, "salon"); !l || !on || !m.Awake("salon") {
		t.Fatal("télé rallumée non revenue")
	}
	if changes == 0 {
		t.Fatal("la fenêtre n'a pas été prévenue")
	}
}

// La revue tourne seule pendant que la fenêtre regarde les télés (Watch), et s'arrête sans elle.
func TestRevueAutomatique(t *testing.T) {
	f := newSleepyTV(t)
	watchEvery = 50 * time.Millisecond
	m := &Manager{OnChange: func() {}, Watch: true}
	m.Known(Device{ID: "salon", Name: "Salon", Location: "http://" + f.dlnaAt + "/dmr.xml"})
	f.on()
	wait := func(on bool) {
		t.Helper()
		for range 200 {
			if l, o, _ := shown(m, "salon"); l == on && o == on {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("la télé n'est pas passée à allumée=%v", on)
	}
	wait(true)
	f.off()
	wait(false)
	f.on()
	wait(true)
	// La fenêtre ne regarde plus : la revue s'arrête.
	m.mu.Lock()
	m.lookedAt = time.Time{}
	m.mu.Unlock()
	for range 200 {
		m.mu.Lock()
		w := m.watching
		m.mu.Unlock()
		if !w {
			watchEvery = 15 * time.Second
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("la revue continue sans la fenêtre")
}

// Ajoutée par adresse IP : gardée, avec le même état que les autres.
func TestAjoutParAdresseEnVeille(t *testing.T) {
	f := newSleepyTV(t)
	f.standby()
	m := &Manager{OnChange: func() {}}
	d, err := m.AddByIP(context.Background(), f.dlnaAt)
	if err != nil || d.ID == "" {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // la revue lancée par l'ajout
	m.scanMu.Lock()
	m.scanMu.Unlock()
	if d, ok := m.Find(d.ID); !ok || d.Online || m.Awake(d.ID) {
		t.Fatalf("télé en veille ajoutée comme allumée : %+v", d)
	}
	f.on()
	m.scan(false, false)
	if !m.Awake(d.ID) {
		t.Fatal("télé ajoutée par adresse non revenue")
	}
}

// Annonces : un lecteur qui s'annonce revient tout de suite, un départ l'éteint tout de suite ; les annonces d'autres
// services (la Philips en veille annonce « PhotoFrame ») ne comptent pas.
func TestAnnonces(t *testing.T) {
	m := &Manager{OnChange: func() {}}
	m.Known(Device{ID: "salon", Name: "Salon", Location: "http://127.0.0.50:9/dmr.xml"})
	m.devices["salon"].dlna = &dlna{location: "http://127.0.0.50:9/dmr.xml"}
	m.checked = true
	msg := func(nt, nts string) []byte {
		return []byte("NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nNT: " + nt + "\r\nNTS: ssdp:" + nts + "\r\nUSN: uuid:1::" + nt + "\r\n\r\n")
	}
	m.notify("127.0.0.50", msg("urn:schemas-tpv-org:service:PhotoFrame:1", "alive"))
	if m.Awake("salon") {
		t.Fatal("annonce d'un autre service prise pour la télé allumée")
	}
	m.notify("127.0.0.60", msg("urn:schemas-upnp-org:device:MediaRenderer:1", "alive"))
	if m.Awake("salon") {
		t.Fatal("annonce d'une autre adresse prise pour la télé")
	}
	m.notify("127.0.0.50", msg("urn:schemas-upnp-org:device:MediaRenderer:1", "alive"))
	if !m.Awake("salon") {
		t.Fatal("télé qui s'annonce non revenue")
	}
	m.notify("127.0.0.50", msg("urn:schemas-upnp-org:service:AVTransport:1", "byebye"))
	if m.Awake("salon") {
		t.Fatal("télé partie encore proposée")
	}
}
