package nas

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hirochachacha/go-smb2"
)

// Ce que l'écran « Réseau » du PC fait, comme celui du téléphone (Smb.kt) : trouver les ordinateurs et NAS qui partagent
// des dossiers, s'y connecter, parcourir leurs dossiers, et faire l'inventaire des vidéos d'un dossier montré sur l'accueil.

// Échecs que l'écran explique : identifiant demandé ou refusé, accès refusé, appareil muet.
var (
	ErrLogin       = errors.New("identifiant demandé ou refusé")
	ErrDenied      = errors.New("accès refusé")
	ErrUnreachable = errors.New("appareil injoignable")
)

// Failure range une erreur de liaison dans l'une des trois, sinon la rend telle quelle.
func Failure(err error) error {
	var ne net.Error
	var oe *net.OpError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrLogin), errors.Is(err, ErrDenied), errors.Is(err, ErrUnreachable):
		return err
	case errors.As(err, &oe) && oe.Op == "dial", errors.As(err, &ne) && ne.Timeout():
		return ErrUnreachable
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "logon failure"), strings.Contains(s, "account"), strings.Contains(s, "password"), strings.Contains(s, "authentication"):
		return ErrLogin
	case strings.Contains(s, "access denied"), strings.Contains(s, "access is denied"), strings.Contains(s, "bad network name"):
		return ErrDenied
	}
	return err
}

// Entry est un dossier ou une vidéo d'un partage.
type Entry struct {
	Name   string `json:"name"`
	Folder bool   `json:"folder"`
}

// Video est une vidéo trouvée par l'inventaire, « partage/dossier/film.mkv ».
type Video struct {
	Path     string
	Size     int64
	Modified int64
}

var videoExt = map[string]bool{".mp4": true, ".m4v": true, ".mkv": true, ".avi": true, ".ts": true, ".webm": true, ".mov": true, ".mpg": true,
	".mpeg": true, ".ogv": true, ".wmv": true, ".flv": true, ".m2ts": true}

// IsVideo d'après le nom du fichier.
func IsVideo(name string) bool { return videoExt[strings.ToLower(path.Ext(name))] }

func cleanPath(p string) (share, rel string, err error) {
	p = strings.Trim(p, "/")
	share, rel, _ = strings.Cut(p, "/")
	for _, s := range strings.Split(p, "/") {
		if s == ".." || s == "." || strings.Contains(s, `\`) {
			return "", "", errors.New("chemin refusé")
		}
	}
	if share == "" {
		return "", "", errors.New("chemin incomplet")
	}
	return share, rel, nil
}

// Login vérifie que l'appareil accepte ce compte (vide : invité), en lisant ses partages.
func Login(ctx context.Context, h Host) error {
	_, err := Shares(ctx, h)
	return err
}

// Shares rend les dossiers partagés, sans ceux réservés au système (C$, ADMIN$, IPC$).
func Shares(ctx context.Context, h Host) ([]string, error) {
	l, err := get(ctx, h)
	if err != nil {
		return nil, Failure(err)
	}
	defer l.release(h)
	names, err := l.session.ListSharenames()
	if err != nil {
		drop(h, l)
		return nil, Failure(err)
	}
	out := []string{}
	for _, n := range names {
		if !strings.HasSuffix(n, "$") {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out, nil
}

// List rend les dossiers et les vidéos de « partage/dossier » ; les dossiers d'abord.
func List(ctx context.Context, h Host, p string) ([]Entry, error) {
	if strings.Trim(p, "/") == "" {
		names, err := Shares(ctx, h)
		out := make([]Entry, 0, len(names))
		for _, n := range names {
			out = append(out, Entry{Name: n, Folder: true})
		}
		return out, err
	}
	share, rel, err := cleanPath(p)
	if err != nil {
		return nil, err
	}
	l, err := get(ctx, h)
	if err != nil {
		return nil, Failure(err)
	}
	defer l.release(h)
	m, err := l.mount(share)
	if err != nil {
		return nil, Failure(err)
	}
	infos, err := m.ReadDir(strings.ReplaceAll(rel, "/", `\`))
	if err != nil {
		return nil, Failure(err)
	}
	out := []Entry{}
	for _, i := range infos {
		if strings.HasPrefix(i.Name(), ".") || strings.HasPrefix(i.Name(), "@") || strings.HasPrefix(i.Name(), "#") {
			continue // dossiers cachés et ceux des NAS (@eaDir, #recycle)
		}
		if i.IsDir() || IsVideo(i.Name()) {
			out = append(out, Entry{Name: i.Name(), Folder: i.IsDir()})
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Folder != out[b].Folder {
			return out[a].Folder
		}
		return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name)
	})
	return out, nil
}

func (l *link) mount(share string) (*smb2.Share, error) {
	mu.Lock()
	m := l.mounts[share]
	mu.Unlock()
	if m != nil {
		return m, nil
	}
	m, err := l.session.Mount(share)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	l.mounts[share] = m
	mu.Unlock()
	return m, nil
}

// Scan fait l'inventaire des vidéos sous « partage/dossier » (vide : tous les partages), au plus max, sur 10 niveaux.
func Scan(ctx context.Context, h Host, p string, max int) ([]Video, error) {
	var out []Video
	roots := []string{strings.Trim(p, "/")}
	if roots[0] == "" {
		shares, err := Shares(ctx, h)
		if err != nil {
			return nil, err
		}
		roots = shares
	}
	l, err := get(ctx, h)
	if err != nil {
		return nil, Failure(err)
	}
	defer l.release(h)
	var walk func(m *smb2.Share, share, rel string, depth int) error
	walk = func(m *smb2.Share, share, rel string, depth int) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		infos, err := m.ReadDir(strings.ReplaceAll(rel, "/", `\`))
		if err != nil {
			return err
		}
		for _, i := range infos {
			n := i.Name()
			if len(out) >= max || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "@") || strings.HasPrefix(n, "#") {
				continue
			}
			child := strings.TrimPrefix(rel+"/"+n, "/")
			if i.IsDir() {
				if depth < 10 {
					_ = walk(m, share, child, depth+1) // un sous-dossier illisible n'arrête pas le reste
				}
			} else if IsVideo(n) && i.Size() > 0 {
				out = append(out, Video{Path: share + "/" + child, Size: i.Size(), Modified: i.ModTime().UnixMilli()})
			}
		}
		return nil
	}
	for _, r := range roots {
		share, rel, err := cleanPath(r)
		if err != nil {
			return nil, err
		}
		m, err := l.mount(share)
		if err != nil {
			if len(roots) == 1 {
				return nil, Failure(err)
			}
			continue
		}
		if err := walk(m, share, rel, 0); err != nil && len(roots) == 1 {
			return nil, Failure(err)
		}
	}
	return out, nil
}

// Discover cherche les appareils qui partagent des dossiers (port 445) sur les réseaux locaux de ce PC, comme le
// téléphone : 48 adresses à la fois, puis le nom que l'appareil donne (NetBIOS) ou celui du réseau.
func Discover(ctx context.Context, found func(host, name string)) {
	var ips []string
	addrs, _ := net.InterfaceAddrs()
	seen := map[string]bool{}
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
			continue
		}
		me := n.IP.To4()
		prefix := me.Mask(net.CIDRMask(24, 32))
		if seen[prefix.String()] {
			continue
		}
		seen[prefix.String()] = true
		for i := 1; i < 255; i++ {
			ip := net.IPv4(prefix[0], prefix[1], prefix[2], byte(i)).String()
			if ip != me.String() {
				ips = append(ips, ip)
			}
		}
	}
	slots := make(chan struct{}, 48)
	var wg sync.WaitGroup
	for _, ip := range ips {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			c, err := (&net.Dialer{Timeout: 400 * time.Millisecond}).DialContext(ctx, "tcp", net.JoinHostPort(ip, "445"))
			if err != nil {
				return
			}
			c.Close()
			found(ip, Name(ip))
		}()
	}
	wg.Wait()
}

// Name rend le nom d'un appareil : celui qu'il donne (NetBIOS, port 137), sinon celui du réseau, sinon son adresse.
func Name(ip string) string {
	if n := netbios(ip); n != "" {
		return n
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if names, err := net.DefaultResolver.LookupAddr(ctx, ip); err == nil && len(names) > 0 {
		if n, _, _ := strings.Cut(names[0], "."); n != "" {
			return n
		}
	}
	return ip
}

// netbios demande « l'état du nœud » : la réponse donne le nom de l'appareil.
func netbios(ip string) string {
	c, err := net.DialTimeout("udp", net.JoinHostPort(ip, "137"), 700*time.Millisecond)
	if err != nil {
		return ""
	}
	defer c.Close()
	q := make([]byte, 50)
	q[0], q[1], q[5], q[12] = 0x13, 0x37, 1, 0x20
	raw := make([]byte, 16)
	raw[0] = '*'
	for i := range 16 {
		q[13+2*i] = 'A' + raw[i]>>4
		q[14+2*i] = 'A' + raw[i]&0xF
	}
	q[47], q[49] = 0x21, 1
	_ = c.SetDeadline(time.Now().Add(700 * time.Millisecond))
	if _, err := c.Write(q); err != nil {
		return ""
	}
	b := make([]byte, 1024)
	n, err := c.Read(b)
	if err != nil {
		return ""
	}
	return nodeName(b[:n])
}

// nodeName lit le premier nom « unique » d'une réponse d'état du nœud.
func nodeName(b []byte) string {
	if len(b) < 57 {
		return ""
	}
	count := int(b[56])
	for i := range count {
		at := 57 + i*18
		if at+18 > len(b) {
			break
		}
		flags := binary.BigEndian.Uint16(b[at+16:])
		if b[at+15] == 0x00 && flags&0x8000 == 0 { // poste de travail, nom unique
			return strings.TrimSpace(string(b[at : at+15]))
		}
	}
	return ""
}

// Address : « hôte » ou « hôte:port », comme le téléphone l'écrit dans la clé commune d'une vidéo.
func (h Host) Address() string {
	if h.Port > 0 && h.Port != 445 {
		return h.Host + ":" + strconv.Itoa(h.Port)
	}
	return h.Host
}
