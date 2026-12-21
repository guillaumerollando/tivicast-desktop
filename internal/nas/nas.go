// Package nas lit les films d'un disque réseau (partage SMB : NAS, box, autre ordinateur) que le téléphone connaît déjà.
// Lecture seule. Les télés ne savent pas lire ces partages : ce PC leur sert le fichier.
package nas

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hirochachacha/go-smb2"
)

// Host est un ordinateur ou un NAS, et le compte à utiliser.
type Host struct {
	Host   string `json:"host"`
	Port   int    `json:"port,omitempty"`
	Name   string `json:"name"`
	User   string `json:"user,omitempty"`
	Pass   string `json:"pass,omitempty"`
	Domain string `json:"domain,omitempty"`
}

const idle = 2 * time.Minute // une liaison qui ne sert plus se ferme

type link struct {
	session *smb2.Session
	conn    net.Conn
	mounts  map[string]*smb2.Share
	used    int
	timer   *time.Timer
}

var (
	mu    sync.Mutex
	links = map[Host]*link{}
)

// File est un fichier ouvert.
type File struct {
	f    *smb2.File
	done func()
	size int64
	pos  int64
	buf  []byte // lu d'avance : le lecteur demande de petits morceaux, et chaque demande au NAS coûte un aller-retour
	at   int64  // place de buf dans le fichier
	mem  []byte
}

const ahead = 1 << 20

func (f *File) Read(p []byte) (int, error) {
	if f.pos >= f.size { // jamais au-delà de la fin : certains serveurs répondent n'importe quoi
		return 0, io.EOF
	}
	if f.pos < f.at || f.pos >= f.at+int64(len(f.buf)) {
		if f.mem == nil {
			f.mem = make([]byte, ahead)
		}
		n, err := f.f.ReadAt(f.mem[:min(ahead, f.size-f.pos)], f.pos)
		if n == 0 {
			if err == nil || errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF // fichier raccourci entre-temps
			}
			return 0, err
		}
		f.buf, f.at = f.mem[:n], f.pos
	}
	n := copy(p, f.buf[f.pos-f.at:])
	f.pos += int64(n)
	return n, nil
}

// Seek change de place, sans rien demander au NAS.
func (f *File) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += f.pos
	case io.SeekEnd:
		offset += f.size
	}
	if offset < 0 {
		return 0, errors.New("place refusée")
	}
	f.pos = offset
	return offset, nil
}

// Close ferme le fichier ; la liaison reste un moment.
func (f *File) Close() error {
	err := f.f.Close()
	f.done()
	return err
}

var _ io.ReadSeekCloser = (*File)(nil)

// Open ouvre « partage/dossier/film.mkv ».
func Open(ctx context.Context, h Host, path string) (*File, error) {
	share, rel, ok := strings.Cut(strings.Trim(path, "/"), "/")
	if !ok || rel == "" {
		return nil, errors.New("chemin incomplet")
	}
	for _, p := range strings.Split(rel, "/") {
		if p == ".." || p == "." || strings.Contains(p, `\`) {
			return nil, errors.New("chemin refusé")
		}
	}
	var err error
	for range 2 { // une liaison coupée entre-temps : on la refait une fois
		var l *link
		if l, err = get(ctx, h); err != nil {
			return nil, err
		}
		var f *smb2.File
		if f, err = l.open(share, strings.ReplaceAll(rel, "/", `\`)); err == nil {
			i, err := f.Stat()
			if err == nil && i.IsDir() {
				err = errors.New("c'est un dossier")
			}
			if err != nil {
				f.Close()
				l.release(h)
				return nil, err
			}
			return &File{f: f, size: i.Size(), done: sync.OnceFunc(func() { l.release(h) })}, nil
		}
		drop(h, l)
	}
	return nil, err
}

func (l *link) open(share, rel string) (*smb2.File, error) {
	mu.Lock()
	m := l.mounts[share]
	mu.Unlock()
	if m == nil {
		var err error
		if m, err = l.session.Mount(share); err != nil {
			return nil, err
		}
		mu.Lock()
		l.mounts[share] = m
		mu.Unlock()
	}
	return m.Open(rel)
}

func get(ctx context.Context, h Host) (*link, error) {
	mu.Lock()
	if l := links[h]; l != nil {
		l.used++
		l.timer.Stop()
		mu.Unlock()
		return l, nil
	}
	mu.Unlock()
	port := h.Port
	if port <= 0 {
		port = 445
	}
	c, err := (&net.Dialer{Timeout: 6 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(h.Host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	user := h.User
	if user == "" {
		user = "guest"
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	s, err := (&smb2.Dialer{Initiator: &smb2.NTLMInitiator{User: user, Password: h.Pass, Domain: h.Domain}}).DialContext(ctx, c)
	if err != nil {
		c.Close()
		return nil, err
	}
	l := &link{session: s.WithContext(context.Background()), conn: c, mounts: map[string]*smb2.Share{}, used: 1}
	l.timer = time.AfterFunc(time.Hour, func() { drop(h, l) })
	l.timer.Stop()
	mu.Lock()
	defer mu.Unlock()
	if links[h] == nil {
		links[h] = l
	}
	return l, nil
}

func (l *link) release(h Host) {
	mu.Lock()
	defer mu.Unlock()
	if l.used--; l.used <= 0 {
		l.timer.Reset(idle)
	}
}

func drop(h Host, l *link) {
	mu.Lock()
	if links[h] == l {
		delete(links, h)
	}
	l.timer.Stop()
	mu.Unlock()
	l.conn.Close()
}
