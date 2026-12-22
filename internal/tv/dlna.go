package tv

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/netx"
)

// dlna est une télé qui reçoit des vidéos par DLNA (la plupart des télés). Mêmes façons de faire que l'appli du téléphone.
type dlna struct {
	location, name, udn    string
	av, avType, rc, rcType string
	conn, connType         string
	mu                     sync.Mutex // une commande à la fois : le serveur d'une télé sature vite
	asked                  int
	sinks                  []string
	want, checks, misses   int // vérification du volume (deafMu)
}

const ssdp = "239.255.255.250:1900"

// Ports et chemins habituels, pour les télés qui ne répondent jamais à la recherche (Philips Titan OS).
var (
	usualPorts = []int{49152, 49153, 49154, 49155, 9197, 2869, 8080}
	usualPaths = []string{"/description.xml", "/dmr.xml", "/DeviceDescription.xml", "/rootDesc.xml", "/dmr/description.xml",
		"/MediaRenderer/desc.xml", "/upnp/desc/aios_device/aios_device.xml", "/dd.xml"}
	locationLine = regexp.MustCompile(`(?im)^location:\s*(\S+)`)
	quick        = &http.Client{Timeout: 4 * time.Second}
)

// findDLNA cherche les télés. deep : interroge aussi chaque adresse du réseau de la maison. answered : cette adresse a
// répondu à la recherche en tant que récepteur (elle est allumée, voir awake.go).
func findDLNA(ctx context.Context, known []string, deep bool, answered func(host string), found func(*dlna)) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[string]bool{}
	first := func(k string) bool {
		mu.Lock()
		defer mu.Unlock()
		was := seen[k]
		seen[k] = true
		return !was
	}
	try := func(loc string) bool {
		if !first(loc) {
			return false
		}
		d, err := describe(ctx, loc)
		if err != nil {
			return false
		}
		if first("udn" + d.udn) {
			found(d)
		}
		return true
	}
	for _, loc := range known {
		wg.Go(func() { try(loc) })
	}
	_, ips := interfaces()
	for _, ip := range ips {
		wg.Go(func() {
			c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip.AsSlice()})
			if err != nil {
				return
			}
			defer c.Close()
			to, _ := net.ResolveUDPAddr("udp4", ssdp)
			buf := make([]byte, 8192)
			for round := 0; round < 3 && ctx.Err() == nil; round++ {
				for _, st := range []string{"urn:schemas-upnp-org:device:MediaRenderer:1", "urn:schemas-upnp-org:service:AVTransport:1"} {
					_, _ = c.WriteTo([]byte("M-SEARCH * HTTP/1.1\r\nHOST: "+ssdp+"\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: "+st+"\r\n\r\n"), to)
				}
				end := time.Now().Add(1300 * time.Millisecond)
				for ctx.Err() == nil {
					_ = c.SetReadDeadline(end)
					n, from, err := c.ReadFrom(buf)
					if err != nil {
						break
					}
					if a, ok := from.(*net.UDPAddr); ok && rendererMessage(buf[:n]) {
						answered(a.IP.String())
					}
					if m := locationLine.FindSubmatch(buf[:n]); m != nil && lan(string(m[1])) {
						wg.Go(func() { try(string(m[1])) })
					}
				}
			}
		})
	}
	if deep {
		slots := make(chan struct{}, 128)
		for _, ip := range ips {
			b := ip.As4()
			for i := 1; i < 255; i++ {
				b[3] = byte(i)
				host := netip.AddrFrom4(b)
				if host == ip {
					continue
				}
				for _, port := range usualPorts {
					wg.Go(func() {
						slots <- struct{}{}
						defer func() { <-slots }()
						at := net.JoinHostPort(host.String(), strconv.Itoa(port))
						c, err := (&net.Dialer{Timeout: 300 * time.Millisecond}).DialContext(ctx, "tcp4", at)
						if err != nil {
							return
						}
						c.Close()
						for _, p := range usualPaths {
							if try("http://" + at + p) {
								return
							}
						}
					})
				}
			}
		}
	}
	wg.Wait()
}

// lan : une adresse du réseau de la maison ; une réponse reçue ne doit pas nous envoyer ailleurs.
func lan(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" {
		return false
	}
	a, err := netip.ParseAddr(u.Hostname())
	return err == nil && netx.Local(a)
}

type upnpDevice struct {
	Name     string `xml:"friendlyName"`
	UDN      string `xml:"UDN"`
	Services []struct {
		Type    string `xml:"serviceType"`
		Control string `xml:"controlURL"`
	} `xml:"serviceList>service"`
	Devices []upnpDevice `xml:"deviceList>device"`
}

func describe(ctx context.Context, location string) (*dlna, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, err
	}
	res, err := quick.Do(q)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var root struct {
		Base   string     `xml:"URLBase"`
		Device upnpDevice `xml:"device"`
	}
	d := xml.NewDecoder(io.LimitReader(res.Body, 1<<20))
	d.Strict = false
	if err := d.Decode(&root); err != nil {
		return nil, err
	}
	base := res.Request.URL
	if b, err := url.Parse(strings.TrimSpace(root.Base)); err == nil && b.Host != "" {
		base = b
	}
	host := res.Request.URL.Hostname()
	out := &dlna{location: location, udn: strings.TrimSpace(root.Device.UDN),
		name: strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(root.Device.Name), "("+host+")"))}
	var walk func(upnpDevice)
	walk = func(x upnpDevice) {
		for _, s := range x.Services {
			u, err := base.Parse(strings.TrimSpace(s.Control))
			if err != nil {
				continue
			}
			switch t := strings.TrimSpace(s.Type); {
			case strings.Contains(t, ":AVTransport:") && out.av == "":
				out.av, out.avType = u.String(), t
			case strings.Contains(t, ":RenderingControl:") && out.rc == "":
				out.rc, out.rcType = u.String(), t
			case strings.Contains(t, ":ConnectionManager:") && out.conn == "":
				out.conn, out.connType = u.String(), t
			}
		}
		for _, c := range x.Devices {
			walk(c)
		}
	}
	walk(root.Device)
	if out.av == "" || !lan(out.av) {
		return nil, errors.New("ce n'est pas une télé")
	}
	if out.name == "" {
		out.name = host
	}
	if out.udn == "" {
		out.udn = location
	}
	return out, nil
}

func (d *dlna) host() string {
	u, err := url.Parse(d.location)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

var xmlSafe = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

func soap(ctx context.Context, address, kind, action string, wait time.Duration, args ...string) (string, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` + action + ` xmlns:u="` + kind + `">`)
	for i := 0; i+1 < len(args); i += 2 {
		b.WriteString("<" + args[i] + ">" + xmlSafe.Replace(args[i+1]) + "</" + args[i] + ">")
	}
	b.WriteString("</u:" + action + "></s:Body></s:Envelope>")
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(b.String()))
	if err != nil {
		return "", err
	}
	q.Close = true // des télés coupent la liaison sans prévenir : jamais la même deux fois
	q.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	q.Header["SOAPACTION"] = []string{`"` + kind + "#" + action + `"`}
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if res.StatusCode >= 400 {
		return "", fmt.Errorf("la télé refuse %s : %d %s %s", action, res.StatusCode, tag(string(out), "errorCode"), tag(string(out), "errorDescription"))
	}
	return string(out), nil
}

func tag(s, name string) string {
	m := regexp.MustCompile(`(?s)<(?:\w+:)?` + name + `(?:\s[^>]*)?>(.*?)</(?:\w+:)?` + name + `>`).FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(m[1]))
}

func (d *dlna) do(ctx context.Context, action string, args ...string) (string, error) {
	wait := 6 * time.Second
	switch action { // la télé va voir la vidéo avant de répondre
	case "SetAVTransportURI", "Play", "Seek":
		wait = 25 * time.Second
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return soap(ctx, d.av, d.avType, action, wait, append([]string{"InstanceID", "0"}, args...)...)
}

// Noms équivalents d'un même format : on donne à la télé celui qu'elle déclare connaître.
var aliases = [][]string{
	{"video/mp2t", "video/mpeg", "video/x-mpegts", "video/vnd.dlna.mpeg-tts"},
	{"video/x-matroska", "video/x-mkv", "video/mkv"},
	{"video/x-msvideo", "video/avi", "video/x-avi"},
	{"application/vnd.apple.mpegurl", "application/x-mpegurl", "audio/mpegurl", "audio/x-mpegurl"},
}

func (d *dlna) mime(ctx context.Context, want string) string {
	if d.sinks == nil && d.conn != "" {
		if x, err := soap(ctx, d.conn, d.connType, "GetProtocolInfo", 5*time.Second); err == nil {
			d.sinks = []string{}
			for _, s := range strings.Split(tag(x, "Sink"), ",") {
				if p := strings.Split(s, ":"); len(p) > 2 {
					d.sinks = append(d.sinks, strings.ToLower(strings.TrimSpace(p[2])))
				}
			}
		}
	}
	has := func(m string) bool {
		for _, s := range d.sinks {
			if s == strings.ToLower(m) {
				return true
			}
		}
		return false
	}
	if len(d.sinks) == 0 || has(want) {
		return want
	}
	for _, g := range aliases {
		for _, a := range g {
			if a != want {
				continue
			}
			for _, b := range g {
				if has(b) {
					return b
				}
			}
		}
	}
	return want
}

func didl(m Media, address, mime, subtitle string) string {
	e, op := xmlSafe.Replace, "01"
	if m.Live || m.Continuous {
		op = "00"
	}
	class, info := "object.item.videoItem", "http-get:*:"+mime+":DLNA.ORG_OP="+op+";DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000"
	if m.photo() { // comme le téléphone : une grande photo JPEG, ni avance ni lecture continue
		class, info = "object.item.imageItem.photo", "http-get:*:image/jpeg:DLNA.ORG_PN=JPEG_LRG;DLNA.ORG_OP=00;DLNA.ORG_FLAGS=00900000000000000000000000000000"
	}
	var b strings.Builder
	b.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" xmlns:dlna="urn:schemas-dlna-org:metadata-1-0/" xmlns:sec="http://www.sec.co.kr/"><item id="tivicast" parentID="0" restricted="1">`)
	b.WriteString("<dc:title>" + e(m.Title) + "</dc:title><upnp:class>" + class + "</upnp:class><dc:creator>Tivicast</dc:creator>")
	b.WriteString(`<res protocolInfo="` + info + `">` + e(address) + "</res>")
	if subtitle != "" {
		s := e(subtitle)
		b.WriteString(`<res protocolInfo="http-get:*:text/srt:*">` + s + `</res><sec:CaptionInfoEx sec:type="srt">` + s + `</sec:CaptionInfoEx><sec:CaptionInfo sec:type="srt">` + s + `</sec:CaptionInfo>`)
	}
	b.WriteString("</item></DIDL-Lite>")
	return b.String()
}

func (d *dlna) play(ctx context.Context, m Media, base string) error {
	address, mime := base+m.Path, m.Mime
	subtitle := ""
	if m.Subtitle != "" {
		subtitle = base + m.Subtitle
	}
	if m.Caption != nil {
		m.Caption(subtitle) // aussi en en-tête de la vidéo (CaptionInfo.sec), comme le relais du téléphone ; vide : aucun
	}
	if mime = d.mime(ctx, mime); mime != m.Mime && m.Retype != nil {
		m.Retype(mime)
	}
	if err := d.replace(ctx, address, didl(m, address, mime, subtitle)); err != nil {
		return err
	}
	var err error
	for try := range 4 { // « Transition not available » : certaines télés préparent encore la vidéo
		if _, err = d.do(ctx, "Play", "Speed", "1"); err == nil || d.state(ctx) == "PLAYING" {
			return nil
		}
		if try == 3 || !pause(ctx, 700*time.Millisecond) {
			break
		}
		d.settle(ctx, 4*time.Second)
	}
	return err
}

func (d *dlna) state(ctx context.Context) string {
	x, err := d.do(ctx, "GetTransportInfo")
	if err != nil {
		return ""
	}
	return tag(x, "CurrentTransportState")
}

// settle attend que la télé ait fini de charger ou de se déplacer : elle refuse les ordres pendant ce temps.
func (d *dlna) settle(ctx context.Context, most time.Duration) {
	for end := time.Now().Add(most); time.Now().Before(end) && d.state(ctx) == "TRANSITIONING"; {
		if !pause(ctx, 250*time.Millisecond) {
			return
		}
	}
}

// replace change la vidéo sans « Stop » : sur les Philips Titan OS, Stop ferme le lecteur, renvoie sur la dernière source
// (HDMI…) et la commande suivante se perd. Une télé refuse un changement pendant la lecture, mais l'accepte en pause.
func (d *dlna) replace(ctx context.Context, address, meta string) error {
	if s := d.state(ctx); s == "PLAYING" || s == "TRANSITIONING" {
		d.settle(ctx, 3*time.Second)
		// Toujours en chargement : la télé est coincée sur un envoi qu'elle n'a jamais lu (vu sur une Philips) et ignore
		// les suivants. Seul un arrêt la débloque, comme le fait le téléphone.
		if d.state(ctx) == "TRANSITIONING" {
			_, _ = d.do(ctx, "Stop")
			pause(ctx, 1500*time.Millisecond)
		}
		_, _ = d.do(ctx, "Pause")
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
			if s = d.state(ctx); s != "PLAYING" && s != "TRANSITIONING" || !pause(ctx, 200*time.Millisecond) {
				break
			}
		}
	}
	set := func() error {
		_, err := d.do(ctx, "SetAVTransportURI", "CurrentURI", address, "CurrentURIMetaData", meta)
		return err
	}
	err := set()
	if err != nil && ctx.Err() == nil { // dernier recours : certaines télés exigent vraiment un arrêt
		_, _ = d.do(ctx, "Stop")
		pause(ctx, 500*time.Millisecond)
		err = set()
	}
	return err
}

func (d *dlna) resume(ctx context.Context) error {
	_, err := d.do(ctx, "Play", "Speed", "1")
	return err
}
func (d *dlna) pause(ctx context.Context) error {
	_, err := d.do(ctx, "Pause")
	if err != nil {
		d.settle(ctx, 5*time.Second)
		_, err = d.do(ctx, "Pause")
	}
	return err
}
func (d *dlna) stop(ctx context.Context) error { _, err := d.do(ctx, "Stop"); return err }
func (d *dlna) seek(ctx context.Context, sec float64) error {
	var err error
	for range 3 { // un déplacement reçu pendant le précédent est refusé (erreur 710)
		d.settle(ctx, 4*time.Second)
		if _, err = d.do(ctx, "Seek", "Unit", "REL_TIME", "Target", hms(sec)); err == nil || !pause(ctx, time.Second) {
			break
		}
	}
	return err
}

func (d *dlna) volume(ctx context.Context, v int) error {
	if d.rc == "" || d.deaf() {
		return errors.New("volume non réglable")
	}
	_, err := soap(ctx, d.rc, d.rcType, "SetVolume", 5*time.Second, "InstanceID", "0", "Channel", "Master", "DesiredVolume", strconv.Itoa(v))
	if err != nil {
		if ctx.Err() == nil {
			d.setDeaf()
		}
		return err
	}
	deafMu.Lock()
	d.want, d.checks = v, 2 // les deux relevés suivants vérifient que la télé a bien pris ce volume
	deafMu.Unlock()
	return nil
}

// Le volume d'une télé ne se montre que si elle le règle vraiment. Certaines (Philips Titan OS) ont RenderingControl,
// acceptent SetVolume ou répondent à GetVolume, mais ne bougent pas : la jauge ne servirait à rien. Retenu par télé
// (UDN, sinon adresse de sa description) tant que l'appli tourne : la description est relue à chaque revue des télés.
var (
	deafMu sync.Mutex
	deafTV = map[string]bool{}
)

func (d *dlna) deafKey() string {
	if d.udn != "" {
		return d.udn
	}
	return d.location
}

func (d *dlna) deaf() bool {
	deafMu.Lock()
	defer deafMu.Unlock()
	return deafTV[d.deafKey()]
}

func (d *dlna) setDeaf() {
	deafMu.Lock()
	deafTV[d.deafKey()] = true
	d.checks = 0
	deafMu.Unlock()
}

// heard : ce que GetVolume a donné (n < 0 : pas de réponse lisible, refused : la télé a dit non).
func (d *dlna) heard(n int, refused bool) {
	deafMu.Lock()
	defer deafMu.Unlock()
	key := d.deafKey()
	switch {
	case refused:
		deafTV[key] = true
	case n < 0:
		if d.misses++; d.misses >= 3 || d.checks > 0 {
			deafTV[key] = true
		}
	case d.checks > 0 && (n-d.want > 2 || d.want-n > 2):
		if d.checks--; d.checks == 0 {
			deafTV[key] = true
		}
	default:
		d.checks, d.misses = 0, 0
	}
}

func (d *dlna) status(ctx context.Context) (Status, error) {
	s := Status{Volume: -1}
	x, err := d.do(ctx, "GetTransportInfo")
	if err != nil {
		return s, err
	}
	switch tag(x, "CurrentTransportState") {
	case "PLAYING":
		s.State = Playing
	case "PAUSED_PLAYBACK":
		s.State = Paused
	case "TRANSITIONING":
		s.State = Loading
	default:
		s.State = Stopped
	}
	if s.State == Playing || s.State == Paused {
		if x, err = d.do(ctx, "GetPositionInfo"); err == nil {
			s.Pos, s.Dur, s.Track = seconds(tag(x, "RelTime")), seconds(tag(x, "TrackDuration")), tag(x, "TrackURI")
		}
	}
	deafMu.Lock()
	check := d.checks > 0
	deafMu.Unlock()
	// Le volume change rarement : une demande sur quatre, et juste après un réglage pour vérifier que la télé l'a pris.
	if d.asked++; d.rc != "" && !d.deaf() && (d.asked%4 == 1 || check) {
		x, err := soap(ctx, d.rc, d.rcType, "GetVolume", 4*time.Second, "InstanceID", "0", "Channel", "Master")
		n, bad := -1, err == nil
		if err == nil {
			if v, e := strconv.Atoi(strings.TrimSpace(tag(x, "CurrentVolume"))); e == nil && v >= 0 {
				n, bad = v, false
			}
		}
		if ctx.Err() == nil {
			d.heard(n, bad || err != nil && refused(err))
		}
		if n >= 0 && !d.deaf() {
			s.Volume = n
		}
	}
	s.NoVolume = d.rc == "" || d.deaf()
	return s, nil
}

func (d *dlna) close() {}

func hms(sec float64) string {
	s := max(0, int(sec))
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

func seconds(t string) float64 {
	p := strings.Split(strings.TrimSpace(t), ":")
	if len(p) != 3 {
		return 0
	}
	out := 0.0
	for _, x := range p {
		v, err := strconv.ParseFloat(x, 64)
		if err != nil || v < 0 {
			return 0
		}
		out = out*60 + v
	}
	return out
}

func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
