package tv

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/libp2p/zeroconf/v2"

	"github.com/rollandostudio/tivicast-desktop/internal/netx"
)

// gcast est un appareil Google Cast (Chromecast, Google TV, télé avec Cast) : une liaison chiffrée, des messages JSON.
type gcast struct {
	id, name, address string

	mu        sync.Mutex
	link      net.Conn
	next      int
	wait      map[int]chan castMessage
	transport string // l'appli de lecture ouverte sur la télé
	session   string
	media     int
	last      Status
	at        time.Time
}

const (
	castPort   = 8009
	castPlayer = "CC1AD845" // le lecteur de Google, présent sur tous ces appareils
	nsLink     = "urn:x-cast:com.google.cast.tp.connection"
	nsBeat     = "urn:x-cast:com.google.cast.tp.heartbeat"
	nsMain     = "urn:x-cast:com.google.cast.receiver"
	nsMedia    = "urn:x-cast:com.google.cast.media"
)

type castMessage struct {
	Type      string          `json:"type"`
	RequestID int             `json:"requestId"`
	Status    json.RawMessage `json:"status"`
}

func findCast(ctx context.Context, found func(*gcast)) {
	ifs, _ := netx.Interfaces()
	if len(ifs) == 0 {
		return
	}
	list := make(chan *zeroconf.ServiceEntry, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for e := range list {
			if len(e.AddrIPv4) == 0 {
				continue
			}
			g := &gcast{id: e.Instance, name: e.Instance, address: net.JoinHostPort(e.AddrIPv4[0].String(), strconv.Itoa(e.Port))}
			for _, t := range e.Text {
				if len(t) > 3 && t[:3] == "fn=" {
					g.name = t[3:]
				} else if len(t) > 3 && t[:3] == "id=" {
					g.id = t[3:]
				}
			}
			found(g)
		}
	}()
	_ = zeroconf.Browse(ctx, "_googlecast._tcp", "local.", list, zeroconf.SelectIfaces(ifs), zeroconf.SelectIPTraffic(zeroconf.IPv4))
	<-done
}

func (g *gcast) host() string { h, _, _ := net.SplitHostPort(g.address); return h }

// frame : le format des messages (Protocol Buffers), réduit aux champs utiles.
func frame(to, ns, body string) []byte {
	b := []byte{0x08, 0, 0x28, 0} // version 0, contenu : du texte
	for _, f := range []struct {
		n byte
		s string
	}{{2, "tivicast"}, {3, to}, {4, ns}, {6, body}} {
		b = append(b, f.n<<3|2)
		b = binary.AppendUvarint(b, uint64(len(f.s)))
		b = append(b, f.s...)
	}
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...)
}

func readFrame(r io.Reader) (from, ns, body string, err error) {
	var size [4]byte
	if _, err = io.ReadFull(r, size[:]); err != nil {
		return
	}
	n := binary.BigEndian.Uint32(size[:])
	if n > 1<<20 {
		return "", "", "", errors.New("message trop long")
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(r, b); err != nil {
		return
	}
	bad := errors.New("message illisible")
	for len(b) > 0 {
		key, k := binary.Uvarint(b)
		if k <= 0 {
			return "", "", "", bad
		}
		b = b[k:]
		v, k := binary.Uvarint(b)
		if k <= 0 {
			return "", "", "", bad
		}
		b = b[k:]
		switch key & 7 {
		case 0:
		case 2:
			if v > uint64(len(b)) {
				return "", "", "", bad
			}
			s := string(b[:v])
			b = b[v:]
			switch key >> 3 {
			case 2:
				from = s
			case 4:
				ns = s
			case 6:
				body = s
			}
		default:
			return "", "", "", bad
		}
	}
	return
}

func (g *gcast) write(to, ns string, v any) error {
	b, _ := json.Marshal(v)
	if g.link == nil {
		return net.ErrClosed
	}
	_ = g.link.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := g.link.Write(frame(to, ns, string(b)))
	return err
}

func (g *gcast) connect(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.link != nil {
		return nil
	}
	// Ces appareils ont un certificat fait par eux-mêmes ; rien de secret ne leur est envoyé, à part un lien temporaire.
	c, err := (&tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: &tls.Config{InsecureSkipVerify: true}}).DialContext(ctx, "tcp", g.address)
	if err != nil {
		return err
	}
	g.link, g.wait, g.transport, g.media = c, map[int]chan castMessage{}, "", 0
	go g.listen(c)
	go func() {
		for {
			time.Sleep(5 * time.Second)
			g.mu.Lock()
			same := g.link == c
			if same {
				_ = g.write("receiver-0", nsBeat, map[string]string{"type": "PING"})
			}
			g.mu.Unlock()
			if !same {
				return
			}
		}
	}()
	return g.write("receiver-0", nsLink, map[string]string{"type": "CONNECT"})
}

func (g *gcast) listen(c net.Conn) {
	for {
		_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
		from, ns, body, err := readFrame(c)
		g.mu.Lock()
		if err != nil {
			c.Close()
			if g.link == c {
				g.link = nil
				for _, w := range g.wait {
					close(w)
				}
				g.wait = nil
			}
			g.mu.Unlock()
			return
		}
		var m castMessage
		_ = json.Unmarshal([]byte(body), &m)
		if ns == nsBeat && m.Type == "PING" {
			_ = g.write(from, nsBeat, map[string]string{"type": "PONG"})
		}
		if ns == nsMedia && m.Type == "MEDIA_STATUS" {
			g.note(m.Status)
		}
		if ns == nsLink && m.Type == "CLOSE" && from == g.transport { // la lecture a été fermée depuis la télé
			g.transport, g.last.State = "", Stopped
		}
		if w := g.wait[m.RequestID]; w != nil && m.RequestID > 0 {
			delete(g.wait, m.RequestID)
			w <- m
		}
		g.mu.Unlock()
	}
}

func (g *gcast) note(raw json.RawMessage) {
	var l []struct {
		ID    int     `json:"mediaSessionId"`
		State string  `json:"playerState"`
		Idle  string  `json:"idleReason"`
		Pos   float64 `json:"currentTime"`
		Media *struct {
			Dur float64 `json:"duration"`
		} `json:"media"`
	}
	if json.Unmarshal(raw, &l) != nil || len(l) == 0 {
		return
	}
	s := l[0]
	g.media, g.last.Pos, g.at = s.ID, s.Pos, time.Now()
	if s.Media != nil && s.Media.Dur > 0 {
		g.last.Dur = s.Media.Dur
	}
	switch s.State {
	case "PLAYING":
		g.last.State = Playing
	case "PAUSED":
		g.last.State = Paused
	case "IDLE":
		g.last.State = Stopped
		g.last.Ended = s.Idle == "FINISHED"
	default:
		g.last.State = Loading
	}
}

// ask envoie une demande et attend sa réponse.
func (g *gcast) ask(ctx context.Context, to, ns string, wait time.Duration, v map[string]any) (castMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	g.mu.Lock()
	g.next++
	id, w := g.next, make(chan castMessage, 1)
	v["requestId"] = id
	err := g.write(to, ns, v)
	if err == nil {
		g.wait[id] = w
	}
	g.mu.Unlock()
	if err != nil {
		return castMessage{}, err
	}
	select {
	case m, ok := <-w:
		if !ok {
			return m, net.ErrClosed
		}
		return m, nil
	case <-ctx.Done():
		return castMessage{}, ctx.Err()
	}
}

type castStatus struct {
	Volume struct {
		Level float64 `json:"level"`
	} `json:"volume"`
	Apps []struct {
		App       string `json:"appId"`
		Session   string `json:"sessionId"`
		Transport string `json:"transportId"`
	} `json:"applications"`
}

func (g *gcast) play(ctx context.Context, m Media, base string) error {
	if err := g.connect(ctx); err != nil {
		return err
	}
	r, err := g.ask(ctx, "receiver-0", nsMain, 20*time.Second, map[string]any{"type": "LAUNCH", "appId": castPlayer})
	if err != nil {
		return err
	}
	var st castStatus
	_ = json.Unmarshal(r.Status, &st)
	transport := ""
	for _, a := range st.Apps {
		if a.App == castPlayer {
			transport = a.Transport
			g.mu.Lock()
			g.session = a.Session
			g.mu.Unlock()
		}
	}
	if transport == "" {
		return errors.New("le lecteur Cast ne s'ouvre pas : " + r.Type)
	}
	g.mu.Lock()
	g.transport, g.last = transport, Status{State: Loading, Volume: int(st.Volume.Level*100 + .5)}
	err = g.write(transport, nsLink, map[string]string{"type": "CONNECT"})
	g.mu.Unlock()
	if err != nil {
		return err
	}
	kind, metaType := "BUFFERED", 0
	switch {
	case m.Live:
		kind = "LIVE"
	case m.photo():
		kind, metaType = "NONE", 4 // photo : rien à faire défiler
	}
	meta := map[string]any{"metadataType": metaType, "title": m.Title}
	if m.Poster != "" {
		meta["images"] = []map[string]string{{"url": m.Poster}}
	}
	address, mime := base+m.Path, m.Mime
	if m.HLS != "" {
		address, mime = base+m.HLS, "application/vnd.apple.mpegurl"
	}
	media := map[string]any{"contentId": address, "contentType": mime, "streamType": kind, "metadata": meta}
	load := map[string]any{"type": "LOAD", "autoplay": true, "currentTime": m.Start, "media": media}
	if m.SubtitleVTT != "" && !m.photo() {
		// Les sous-titres en piste WebVTT, comme le téléphone : le lecteur Cast les affiche lui-même.
		track := map[string]any{"trackId": 1, "type": "TEXT", "subtype": "SUBTITLES", "trackContentId": base + m.SubtitleVTT,
			"trackContentType": "text/vtt", "name": m.SubtitleName}
		if m.SubtitleLang != "" {
			track["language"] = m.SubtitleLang
		}
		media["tracks"] = []map[string]any{track}
		load["activeTrackIds"] = []int{1}
	}
	if m.Live || m.photo() {
		delete(load, "currentTime")
	}
	r, err = g.ask(ctx, transport, nsMedia, 40*time.Second, load)
	if err != nil {
		return err
	}
	if r.Type != "MEDIA_STATUS" {
		return errors.New("le lecteur Cast refuse la vidéo : " + r.Type)
	}
	if m.photo() { // une photo ne « joue » pas : acceptée, elle est à l'écran
		return nil
	}
	// Un format refusé ne se voit parfois qu'après : la lecture retombe aussitôt à l'arrêt.
	for range 16 {
		g.mu.Lock()
		s := g.last.State
		g.mu.Unlock()
		if s == Playing || s == Paused {
			return nil
		}
		if s == Stopped {
			return errors.New("le lecteur Cast ne lit pas ce format")
		}
		if !pause(ctx, 500*time.Millisecond) {
			return ctx.Err()
		}
	}
	return nil
}

func (g *gcast) order(ctx context.Context, v map[string]any) error {
	g.mu.Lock()
	to := g.transport
	v["mediaSessionId"] = g.media
	g.mu.Unlock()
	if to == "" {
		return net.ErrClosed
	}
	_, err := g.ask(ctx, to, nsMedia, 8*time.Second, v)
	return err
}

func (g *gcast) resume(ctx context.Context) error {
	return g.order(ctx, map[string]any{"type": "PLAY"})
}
func (g *gcast) pause(ctx context.Context) error {
	return g.order(ctx, map[string]any{"type": "PAUSE"})
}
func (g *gcast) seek(ctx context.Context, sec float64) error {
	return g.order(ctx, map[string]any{"type": "SEEK", "currentTime": sec})
}

func (g *gcast) stop(ctx context.Context) error {
	g.mu.Lock()
	id := g.session
	g.mu.Unlock()
	_, err := g.ask(ctx, "receiver-0", nsMain, 5*time.Second, map[string]any{"type": "STOP", "sessionId": id})
	return err
}

func (g *gcast) volume(ctx context.Context, v int) error {
	_, err := g.ask(ctx, "receiver-0", nsMain, 5*time.Second, map[string]any{"type": "SET_VOLUME", "volume": map[string]float64{"level": float64(v) / 100}})
	return err
}

func (g *gcast) status(ctx context.Context) (Status, error) {
	r, err := g.ask(ctx, "receiver-0", nsMain, 5*time.Second, map[string]any{"type": "GET_STATUS"})
	if err != nil {
		return Status{}, err
	}
	var st castStatus
	_ = json.Unmarshal(r.Status, &st)
	g.mu.Lock()
	defer g.mu.Unlock()
	here := false
	for _, a := range st.Apps {
		here = here || a.Transport == g.transport
	}
	if !here {
		g.last.State = Stopped
	}
	g.last.Volume = int(st.Volume.Level*100 + .5)
	s := g.last
	if s.State == Playing {
		s.Pos += time.Since(g.at).Seconds()
	}
	return s, nil
}

func (g *gcast) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.link != nil {
		g.link.Close()
	}
}
