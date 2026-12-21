package ambiance

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Le flux servi aux télés, sur une adresse de ce PC seulement (127.0.0.1) : le serveur de vidéos de Tivicast le relaie
// aux télés de la maison (comme une chaîne). Deux formes, comme sur le téléphone :
//   - /live.ts : MPEG-TS continu pour les télés DLNA ; chaque télé qui se branche commence à la prochaine image clé ;
//   - /hls/live.m3u8 : HLS en direct (morceaux de 2 s) pour Google Cast.

// fanout distribue le MPEG-TS sortant de l'encodeur aux télés branchées.
type fanout struct {
	mu      sync.Mutex
	subs    map[*sub]bool
	pat     []byte // dernières tables (PAT, PMT), données d'abord à une télé qui se branche
	pmt     []byte
	pmtPID  int
	video   int // PID de l'image (lu dans la PMT)
	closed  bool
	catchUp atomic.Int32
	keySeen bool
	log     func(string)
}

type sub struct {
	ch      chan []byte
	waiting bool // attend une image clé pour commencer (ou reprendre après un retard)
}

func newFanout(log func(string)) *fanout {
	return &fanout{subs: map[*sub]bool{}, pmtPID: -1, video: -1, log: log}
}

// ready : le flux a ses tables et une première image clé (une télé peut commencer).
func (f *fanout) ready() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pat != nil && f.pmt != nil && f.keySeen
}

func (f *fanout) clients() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.subs)
}

func (f *fanout) subscribe() *sub {
	s := &sub{ch: make(chan []byte, 3000), waiting: true} // ~30 s de marge
	f.mu.Lock()
	if f.closed {
		close(s.ch)
	} else {
		f.subs[s] = true
	}
	f.mu.Unlock()
	f.log("télé branchée sur le flux")
	return s
}

func (f *fanout) unsubscribe(s *sub) {
	f.mu.Lock()
	_, ok := f.subs[s]
	delete(f.subs, s)
	f.mu.Unlock()
	if ok {
		f.log(fmt.Sprintf("télé débranchée du flux (%d paquets en attente, %d rattrapage(s))", len(s.ch), f.catchUp.Load()))
	}
}

func (f *fanout) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	f.closed = true
	for s := range f.subs {
		close(s.ch)
	}
	f.subs = map[*sub]bool{}
}

// run lit la sortie de l'encodeur par paquets de 188 octets et la distribue, jusqu'à sa fin.
func (f *fanout) run(r io.Reader) {
	defer f.close()
	buf := make([]byte, 188*64)
	for {
		n, err := io.ReadFull(r, buf)
		if n >= 188 {
			f.packets(buf[:n-n%188])
		}
		if err != nil {
			return
		}
	}
}

// packets : un lot de paquets ; coupé à chaque image clé pour qu'une télé en attente commence pile dessus.
func (f *fanout) packets(b []byte) {
	start := 0
	for i := 0; i+188 <= len(b); i += 188 {
		p := b[i : i+188]
		if p[0] != 0x47 {
			continue
		}
		pid := int(p[1]&0x1F)<<8 | int(p[2])
		pusi := p[1]&0x40 != 0
		switch {
		case pid == 0 && pusi:
			f.table(p, true)
		case pid == f.pmtPID && pusi:
			f.table(p, false)
		case pid == f.video && pusi && keyframe(p):
			if i > start {
				f.send(b[start:i], false)
			}
			start = i
		}
	}
	f.send(b[start:], start < len(b) && f.isKey(b[start:]))
}

func (f *fanout) isKey(b []byte) bool {
	p := b[:188]
	pid := int(p[1]&0x1F)<<8 | int(p[2])
	return pid == f.video && p[1]&0x40 != 0 && keyframe(p)
}

// table garde la PAT ou la PMT (et y lit où sont l'image et la PMT).
func (f *fanout) table(p []byte, pat bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	off := 4
	if p[3]&0x20 != 0 {
		off += 1 + int(p[4])
	}
	if off >= 188 {
		return
	}
	off += 1 + int(p[off]) // pointeur
	if off+12 > 188 {
		return
	}
	s := p[off:]
	length := int(s[1]&0x0F)<<8 | int(s[2])
	if 3+length > len(s) {
		return
	}
	if pat {
		f.pat = bytes.Clone(p)
		for i := 8; i+4 <= 3+length-4; i += 4 {
			if prog := int(s[i])<<8 | int(s[i+1]); prog != 0 {
				f.pmtPID = int(s[i+2]&0x1F)<<8 | int(s[i+3])
				break
			}
		}
		return
	}
	f.pmt = bytes.Clone(p)
	info := int(s[10]&0x0F)<<8 | int(s[11])
	for i := 12 + info; i+5 <= 3+length-4; {
		typ, pid := s[i], int(s[i+1]&0x1F)<<8|int(s[i+2])
		if typ == 0x1B {
			f.video = pid
		}
		i += 5 + (int(s[i+3]&0x0F)<<8 | int(s[i+4]))
	}
}

// keyframe : début d'image avec « accès aléatoire » (mis par FFmpeg sur les images clés), ou une image IDR reconnue.
func keyframe(p []byte) bool {
	if p[3]&0x20 != 0 && p[4] > 0 && p[5]&0x40 != 0 {
		return true
	}
	off := 4
	if p[3]&0x20 != 0 {
		off += 1 + int(p[4])
	}
	if off+9 > 188 || p[off] != 0 || p[off+1] != 0 || p[off+2] != 1 {
		return false
	}
	off += 9 + int(p[off+8])
	for i := off; i+4 < 188; i++ {
		if p[i] == 0 && p[i+1] == 0 && p[i+2] == 1 {
			switch p[i+3] & 0x1F {
			case 5, 7:
				return true
			case 1:
				return false
			}
		}
	}
	return false
}

func (f *fanout) send(b []byte, key bool) {
	if len(b) == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	if key {
		f.keySeen = true
	}
	var head []byte
	for s := range f.subs {
		if s.waiting {
			if !key || f.pat == nil || f.pmt == nil {
				continue
			}
			s.waiting = false
			if head == nil {
				head = append(bytes.Clone(f.pat), f.pmt...)
			}
			s.ch <- head // la file est vide : il y a la place
		}
		// Télé en retard de plus de ~4 s (elle lit un peu moins vite que le temps réel) : on vide son retard et elle
		// reprend à cette image clé, d'un petit saut, avant qu'elle ne s'essouffle à courir après le direct.
		if key && len(s.ch) > 400 {
			drain(s.ch)
			f.catchUp.Add(1)
			f.log("télé en retard de ~4 s : petit saut au direct")
			s.ch <- append(bytes.Clone(f.pat), f.pmt...)
		}
		select {
		case s.ch <- bytes.Clone(b):
		default: // file pleine : elle rattrape le direct à la prochaine image clé
			drain(s.ch)
			s.waiting = true
			f.catchUp.Add(1)
			f.log("télé en retard (file pleine) : on rattrape le direct")
		}
	}
}

func drain(c chan []byte) {
	for {
		select {
		case <-c:
		default:
			return
		}
	}
}

// ---------------------------------------------------------------- serveur local

// server répond au relais de Tivicast (et à lui seul : 127.0.0.1, adresse tirée au hasard).
type server struct {
	l       net.Listener
	srv     *http.Server
	mu      sync.Mutex
	fan     *fanout
	hlsDir  string
	master  func() string
	waitFor func() bool // vrai tant que le flux tourne
}

func newServer() (*server, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &server{l: l}
	s.srv = &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.srv.Serve(l) }()
	return s, nil
}

func (s *server) base() string { return "http://" + s.l.Addr().String() }

func (s *server) close() { _ = s.srv.Close() }

// set : le flux en cours (fan pour le DLNA, dossier HLS pour Google Cast).
func (s *server) set(fan *fanout, hlsDir string, master func() string) {
	s.mu.Lock()
	s.fan, s.hlsDir, s.master = fan, hlsDir, master
	s.mu.Unlock()
}

var segName = regexp.MustCompile(`^seg\d+\.ts$`)

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	fan, dir, master := s.fan, s.hlsDir, s.master
	s.mu.Unlock()
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	switch p := r.URL.Path; {
	case p == "/live.ts" && fan != nil:
		h.Set("Content-Type", "video/mp2t")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		sub := fan.subscribe()
		defer fan.unsubscribe(sub)
		fl, _ := w.(http.Flusher)
		for {
			select {
			case b, ok := <-sub.ch:
				if !ok {
					return
				}
				if _, err := w.Write(b); err != nil {
					return
				}
				if len(sub.ch) == 0 && fl != nil {
					fl.Flush()
				}
			case <-r.Context().Done():
				return
			}
		}
	case dir != "" && p == "/hls/live.m3u8":
		h.Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, master())
	case dir != "" && p == "/hls/media.m3u8":
		b, err := os.ReadFile(filepath.Join(dir, "media.m3u8"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write(b)
	case dir != "" && strings.HasPrefix(p, "/hls/") && segName.MatchString(p[5:]):
		b, err := os.ReadFile(filepath.Join(dir, p[5:]))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", "video/mp2t")
		_, _ = w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

// segments : morceaux HLS déjà prêts.
func segments(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, "media.m3u8"))
	if err != nil {
		return 0
	}
	return strings.Count(string(b), "#EXTINF")
}

// avcCodec : le code « avc1.PPCCLL » lu dans le premier SPS d'un morceau (niveau plafonné à 4.0, lisible partout).
func avcCodec(b []byte, fallback string) string {
	for i := 0; i+7 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 && b[i+3]&0x1F == 7 {
			return fmt.Sprintf("avc1.%02X%02X%02X", b[i+4], b[i+5], min(b[i+6], 0x28))
		}
	}
	return fallback
}
