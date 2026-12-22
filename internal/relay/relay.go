// Package relay sert une chaîne au lecteur vidéo de ce PC par une adresse locale. Deux besoins : VLC installé par « snap »
// (l'installation courante d'Ubuntu) ne peut ouvrir presque aucune chaîne, le système refuse sa façon de se connecter ; et
// certains lecteurs ne savent pas envoyer ce que le serveur d'une chaîne attend (User-Agent, Referer).
package relay

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	first       = "/chaine.m3u8"
	maxPlaylist = 8 << 20
	kept        = 8 // chaînes ouvertes gardées ; au-delà, la plus ancienne est oubliée
	tries       = 2 // essais pour un morceau dont le serveur ne répond plus
)

// stall : au-delà, sans rien recevoir du serveur, la connexion est tenue pour morte. Sans cette limite, un morceau qui
// n'arrive plus figeait VLC pour de bon (image arrêtée, VLC qui ne se ferme même plus) : il attend sans fin.
var stall = 8 * time.Second

// Relay écoute seulement sur ce PC, à partir de la première chaîne. Sans la clé tirée au hasard, il ne répond rien.
type Relay struct {
	mu    sync.Mutex
	base  string
	ftp   string // le serveur FTP, pour le VLC de « snap » (voir ftp.go)
	order []string
	open  map[string]session
	// Listes et clés fabriquées dans une page (inline.go) : elles n'ont pas d'adresse sur le réseau, le relais les sert.
	inline map[string]stored
	kept   []string
}

type session struct {
	base    string
	address *url.URL
	// best : le VLC de « snap ». Il ne garde que la meilleure qualité (il ne sait pas choisir), et chaque morceau d'un grand
	// fichier unique reçoit sa propre adresse (cut) : il ne demande pas de plage.
	best    bool
	client  *http.Client
	headers map[string]string
	entry   string // le nom de l'adresse locale (voir entry)
	moved   *moved // où mène la redirection d'un fichier vidéo (voir fetchFile)
}

// moved : l'adresse où le serveur a renvoyé le fichier vidéo la dernière fois.
type moved struct {
	mu sync.Mutex
	to string
}

func (m *moved) get() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.to
}

func (m *moved) set(to string) {
	m.mu.Lock()
	m.to = to
	m.mu.Unlock()
}

// Open rend l'adresse locale d'une chaîne, ou d'un fichier vidéo (voir entry). Elle ne montre pas l'adresse d'origine, qui peut contenir un mot de passe.
// best : pour le VLC de « snap » ; un fichier vidéo lui est alors donné en FTP (« ftp://127.0.0.1:… », voir ftp.go), une
// liste HLS en HTTP.
func (r *Relay) Open(address string, headers map[string]string, best bool) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	base, err := r.listen()
	if err != nil {
		return "", err
	}
	p := r.add(base, u, headers, best)
	if best && entry(u) != first {
		if ftp, err := r.listenFTP(); err == nil {
			return ftp + p, nil
		}
	}
	return base + p, nil
}

// listen ouvre le relais sur ce PC seulement (127.0.0.1), une fois, et rend son adresse.
func (r *Relay) listen() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.base == "" {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		r.base = "http://" + l.Addr().String()
		s := &http.Server{Handler: r, ReadHeaderTimeout: 10 * time.Second, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0)}
		go func() { _ = s.Serve(l) }()
	}
	return r.base, nil
}

// OpenAt prépare une chaîne pour un appareil de la maison et rend son chemin. base : l'adresse, chez nous, où ce relais répond ;
// vide, les adresses des listes sont données sans elle.
func (r *Relay) OpenAt(base, address string, headers map[string]string) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	return base + r.add(base, u, headers, false), nil
}

func (r *Relay) add(base string, u *url.URL, headers map[string]string, best bool) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.open == nil {
		r.open = map[string]session{}
	}
	key := rand.Text()
	jar, _ := cookiejar.New(nil)
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 20 * time.Second
	// Une connexion HTTP/2 coupée sans prévenir (box, Wi-Fi) resterait utilisée pour toutes les requêtes suivantes.
	t.HTTP2 = &http.HTTP2Config{SendPingTimeout: 5 * time.Second, PingTimeout: 5 * time.Second}
	name := entry(u)
	r.open[key] = session{base, u, best, &http.Client{Transport: t, Jar: jar}, headers, name, &moved{}}
	if r.order = append(r.order, key); len(r.order) > kept {
		delete(r.open, r.order[0])
		r.order = r.order[1:]
	}
	return "/" + key + name
}

// entry : le nom sous lequel le lecteur reçoit l'adresse d'origine. Une liste HLS, ou dans le doute : « chaine.m3u8 », sans
// quoi certains lecteurs ne reconnaissent pas la liste. Un fichier vidéo (MP4 des films libres d'Internet Archive, film d'un
// abonnement…) garde son extension : sous un nom en « .m3u8 », VLC le prend pour une liste M3U et refuse de l'ouvrir
// (« Votre média d'entrée ne peut être ouvert », retour du 22/12 : aucun film libre ne se lisait dans le VLC de snap).
func entry(u *url.URL) string {
	switch ext := strings.ToLower(path.Ext(u.Path)); ext {
	case ".mp4", ".m4v", ".mkv", ".webm", ".mov", ".avi", ".ts", ".m2ts", ".mpg", ".mpeg", ".ogv", ".flv", ".wmv", ".3gp",
		".mp3", ".m4a", ".aac", ".ogg", ".opus", ".flac":
		return "/video" + ext
	}
	return first
}

// local garde la forme de l'adresse d'origine : une adresse relative dans une liste retombe juste toute seule.
func local(base, key string, u *url.URL) string {
	host := u.Host
	if u.User != nil {
		host = u.User.String() + "@" + host
	}
	s := base + "/" + key + "/" + u.Scheme + "/" + url.PathEscape(host) + "/" + strings.TrimPrefix(u.EscapedPath(), "/")
	if u.RawQuery != "" {
		s += "?" + u.RawQuery
	}
	return s
}

// localCut : l'adresse locale d'une partie d'un fichier (voir rewrite).
func localCut(base, key string, u *url.URL, c plage) string {
	s := local(base, key, u)
	return base + "/" + key + "/" + cutMark + strconv.FormatInt(c.from, 10) + "-" + strconv.FormatInt(c.size, 10) + strings.TrimPrefix(s, base+"/"+key)
}

// Alive dit si le serveur d'une chaîne répond, avant d'ouvrir un lecteur pour rien.
func Alive(ctx context.Context, address string, headers map[string]string) bool {
	if !strings.HasPrefix(address, "http") {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false
	}
	for k, v := range headers {
		q.Header.Set(k, v)
	}
	if q.Header.Get("User-Agent") == "" {
		q.Header.Set("User-Agent", "VLC/3.0.21 LibVLC/3.0.21") // certains serveurs refusent un inconnu, et c'est un lecteur qui suivra
	}
	jar, _ := cookiejar.New(nil)
	res, err := (&http.Client{Jar: jar}).Do(q)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode < 400
}

func (r *Relay) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	p := strings.SplitN(q.URL.EscapedPath(), "/", 5) // vide, clé, http ou https, serveur, chemin
	if len(p) < 3 || q.Method != http.MethodGet && q.Method != http.MethodHead {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	key := p[1]
	if key == "x" {
		r.serveInline(w, q, p)
		return
	}
	r.mu.Lock()
	s, ok := r.open[key]
	r.mu.Unlock()
	var target string
	var cut *plage // une partie d'un fichier : « /<clé>/~<début>-<taille>/https/… » (voir rewrite)
	if len(p) == 5 && strings.HasPrefix(p[2], cutMark) {
		if c, ok := parsePlage(strings.TrimPrefix(p[2], cutMark)); ok {
			cut = &c
			p = append(p[:2], strings.SplitN(p[3]+"/"+p[4], "/", 3)...)
		}
	}
	switch {
	case !ok:
	case "/"+p[2] == s.entry:
		target = s.address.String()
	case len(p) == 5 && (p[2] == "http" || p[2] == "https"):
		if host, err := url.PathUnescape(p[3]); err == nil {
			target = p[2] + "://" + host + "/" + p[4]
			if q.URL.RawQuery != "" {
				target += "?" + q.URL.RawQuery
			}
		}
	}
	if target == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	rq := q.Header.Get("Range")
	// Un morceau découpé (cut) : la plage écrite dans son adresse est demandée au serveur, et celle du lecteur s'y ajoute.
	asked, piece, up := rq, (*plage)(nil), plage{}
	if cut != nil {
		piece, up = cut, *cut
		if a, b, ok := span(rq); ok && rq != "" && a < cut.size {
			up.from = cut.from + a
			if n, err := strconv.ParseInt(b, 10, 64); err == nil && n >= a && n < cut.size {
				up.size = n - a + 1
			} else {
				up.size = cut.size - a
			}
		} else {
			rq = ""
		}
		asked = up.header()
	}
	res, cancel, body, err := s.fetchFile(q, target, asked)
	if err != nil {
		if q.Context().Err() == nil {
			w.WriteHeader(http.StatusBadGateway)
		}
		return
	}
	defer cancel()
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Access-Control-Allow-Origin", "*") // le lecteur Google Cast est une page web
	if t := res.Header.Get("Content-Type"); t != "" {
		h.Set("Content-Type", t)
	}
	if head, _ := body.Peek(10); res.StatusCode == http.StatusOK && bytes.HasPrefix(bytes.TrimPrefix(head, []byte("\ufeff")), []byte("#EXTM3U")) {
		b, err := io.ReadAll(io.LimitReader(body, maxPlaylist+1))
		if err != nil || len(b) > maxPlaylist {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if s.best {
			b = keepBest(b)
		}
		_, _ = w.Write(rewrite(s.base, key, res.Request.URL, b, s.best))
		return
	}
	status := res.StatusCode
	if piece != nil {
		if res.StatusCode != http.StatusPartialContent || res.ContentLength < 0 {
			w.WriteHeader(http.StatusBadGateway) // le serveur ne sait pas rendre une plage : rien de juste à donner
			return
		}
		h.Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
		h.Set("Accept-Ranges", "bytes")
		if rq != "" {
			a := up.from - piece.from
			h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", a, a+res.ContentLength-1, piece.size))
		} else {
			status = http.StatusOK // le lecteur a demandé le morceau entier
		}
	} else {
		for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
			if v := res.Header.Get(k); v != "" {
				h.Set(k, v)
			}
		}
	}
	w.WriteHeader(status)
	out := &toPlayer{w: w}
	sent, err := io.Copy(out, body)
	from, to, ok := span(asked)
	partial := res.StatusCode == http.StatusPartialContent || res.StatusCode == http.StatusOK && asked == ""
	for try := 1; err != nil && !out.gone && q.Context().Err() == nil && try < tries; try++ {
		if !ok || !partial || q.Method != http.MethodGet || res.ContentLength < 0 || sent >= res.ContentLength {
			break
		}
		// Le serveur s'est tu au milieu d'un morceau : la suite est redemandée sur une nouvelle connexion.
		next, stop, more, e := s.fetch(q, target, "bytes="+strconv.FormatInt(from+sent, 10)+"-"+to, try)
		if e != nil {
			continue
		}
		if next.StatusCode != http.StatusPartialContent || !strings.HasPrefix(next.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(from+sent, 10)+"-") {
			stop()
			break
		}
		var n int64
		n, err = io.Copy(out, more)
		sent += n
		stop()
	}
	if err != nil && !out.gone && q.Context().Err() == nil {
		// Le morceau est incomplet : la connexion avec le lecteur est coupée, pour qu'il passe à la suite au lieu d'attendre.
		panic(http.ErrAbortHandler)
	}
}

// fetchFile : comme fetch, mais un fichier vidéo (MP4 d'un film libre) est demandé tout droit là où son serveur l'a
// renvoyé la fois d'avant : Internet Archive renvoie chaque demande vers un de ses serveurs, et chaque saut dans le film
// la refaisait. Si cette adresse ne répond plus, on repasse par celle d'origine.
func (s session) fetchFile(q *http.Request, target, rq string) (*http.Response, context.CancelFunc, *bufio.Reader, error) {
	if s.entry == first || target != s.address.String() {
		return s.fetch(q, target, rq, 0)
	}
	if to := s.moved.get(); to != "" {
		res, cancel, body, err := s.fetch(q, to, rq, 0)
		if err == nil && res.StatusCode < 400 {
			return res, cancel, body, nil
		}
		if err == nil {
			cancel()
		}
		if q.Context().Err() != nil {
			return nil, nil, nil, q.Context().Err()
		}
		s.moved.set("")
	}
	res, cancel, body, err := s.fetch(q, target, rq, 0)
	if err == nil && res.StatusCode < 400 && res.Request.URL.String() != target {
		s.moved.set(res.Request.URL.String())
	}
	return res, cancel, body, err
}

// fetch demande une adresse au serveur de la chaîne. Si rien n'arrive pendant « stall » (ni réponse, ni données), la
// requête est abandonnée : body rend alors une erreur. try > 0 : sur une nouvelle connexion, l'ancienne a pu mourir.
func (s session) fetch(q *http.Request, target, rq string, try int) (*http.Response, context.CancelFunc, *bufio.Reader, error) {
	for {
		ctx, cancel := context.WithCancel(q.Context())
		watch := time.AfterFunc(stall, cancel)
		req, err := http.NewRequestWithContext(ctx, q.Method, target, nil)
		if err != nil {
			cancel()
			return nil, nil, nil, err
		}
		for _, h := range []string{"User-Agent", "Accept"} {
			if v := q.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
		if rq != "" {
			req.Header.Set("Range", rq)
		}
		for k, v := range s.headers {
			req.Header.Set(k, v)
		}
		c, done := s.client, func() {}
		if try > 0 {
			t := s.client.Transport.(*http.Transport).Clone()
			c, done = &http.Client{Transport: t, Jar: s.client.Jar}, t.CloseIdleConnections
		}
		res, err := c.Do(req)
		if err == nil {
			stop := func() { watch.Stop(); cancel(); res.Body.Close(); done() }
			return res, stop, bufio.NewReader(watched{res.Body, watch}), nil
		}
		watch.Stop()
		cancel()
		done()
		if try++; try >= tries || q.Context().Err() != nil || ctx.Err() == nil {
			return nil, nil, nil, err // pas une attente sans réponse : inutile d'insister
		}
	}
}

// watched ne compte que l'attente du serveur : un lecteur qui lit lentement (une télé dont la mémoire est pleine) ne doit
// pas faire tenir la connexion pour morte.
type watched struct {
	io.Reader
	watch *time.Timer
}

func (r watched) Read(p []byte) (int, error) {
	r.watch.Reset(stall)
	n, err := r.Reader.Read(p)
	r.watch.Stop()
	return n, err
}

// toPlayer retient que le lecteur est parti (il a sauté ailleurs) : rien à redemander pour lui.
type toPlayer struct {
	w    io.Writer
	gone bool
}

func (t *toPlayer) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	t.gone = t.gone || err != nil
	return n, err
}

// span lit une demande « Range » d'un seul morceau : son début, et sa fin telle qu'écrite (vide : jusqu'au bout).
func span(rq string) (int64, string, bool) {
	if rq == "" {
		return 0, "", true
	}
	a, b, ok := strings.Cut(strings.TrimPrefix(rq, "bytes="), "-")
	n, err := strconv.ParseInt(a, 10, 64)
	if !ok || err != nil || !strings.HasPrefix(rq, "bytes=") || strings.Contains(b, ",") {
		return 0, "", false
	}
	return n, b, true
}

var bandwidth = regexp.MustCompile(`[:,]BANDWIDTH=(\d+)`)

// keepBest ne garde qu'une qualité, la meilleure, dans une liste de qualités. Elle passe en tête : le lecteur de VLC ne
// regarde que les premiers 2 Ko pour reconnaître une liste, et certaines commencent par une longue suite de voix.
func keepBest(b []byte) []byte {
	var best, uri string
	var rest []string
	top := -1
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !strings.HasPrefix(l, "#EXT-X-STREAM-INF") {
			if strings.HasPrefix(l, "#EXT-X-") && !strings.HasPrefix(l, "#EXT-X-I-FRAME-STREAM-INF") {
				rest = append(rest, l)
			}
			continue
		}
		n := 0
		if m := bandwidth.FindStringSubmatch(l); m != nil {
			n, _ = strconv.Atoi(m[1])
		}
		for i++; i < len(lines) && (strings.HasPrefix(lines[i], "#") || strings.TrimSpace(lines[i]) == ""); i++ {
		}
		if i < len(lines) && n > top {
			best, uri, top = l, lines[i], n
		}
	}
	if top < 0 {
		return b
	}
	return []byte(strings.Join(append([]string{"#EXTM3U", best, uri}, rest...), "\n") + "\n")
}

var attribute = regexp.MustCompile(`URI="([^"]+)"`)

// cutMark : devant la plage écrite dans l'adresse locale d'un morceau découpé, « /<clé>/~<début>-<taille>/https/… ».
const cutMark = "~"

// plage : une partie d'un fichier, de « from » sur « size » octets.
type plage struct{ from, size int64 }

func (c plage) header() string {
	return "bytes=" + strconv.FormatInt(c.from, 10) + "-" + strconv.FormatInt(c.from+c.size-1, 10)
}

func parsePlage(s string) (plage, bool) {
	a, b, _ := strings.Cut(s, "-")
	from, e1 := strconv.ParseInt(a, 10, 64)
	size, e2 := strconv.ParseInt(b, 10, 64)
	return plage{from, size}, e1 == nil && e2 == nil && from >= 0 && size > 0
}

// byteRange lit « <taille>[@<début>] » (#EXT-X-BYTERANGE, BYTERANGE= de #EXT-X-MAP). Sans début, le morceau suit le
// précédent du même fichier.
func byteRange(v string, next int64) (plage, bool) {
	a, b, at := strings.Cut(strings.Trim(strings.TrimSpace(v), `"`), "@")
	size, err := strconv.ParseInt(a, 10, 64)
	if err != nil || size <= 0 {
		return plage{}, false
	}
	from := next
	if at {
		if from, err = strconv.ParseInt(b, 10, 64); err != nil || from < 0 {
			return plage{}, false
		}
	}
	return plage{from, size}, true
}

var mapRange = regexp.MustCompile(`,?BYTERANGE="[^"]*"`)

// rewrite fait passer par ici tout ce que nomme une liste HLS : morceaux de vidéo, autres listes, clés.
// cut : les morceaux décrits par une plage d'un grand fichier (#EXT-X-BYTERANGE, Flow sur Arte : tout le film dans un seul
// fichier) reçoivent chacun leur adresse, qui porte la plage. Le VLC de « snap » ne demande pas de plage : il lisait le
// fichier depuis le début jusqu'au morceau voulu (240 Mo pour un saut de 10 minutes).
func rewrite(at, key string, base *url.URL, b []byte, cut bool) []byte {
	link := func(s string, c *plage) string {
		u, err := base.Parse(strings.TrimSpace(s))
		if err != nil || u.Scheme != "http" && u.Scheme != "https" {
			return s
		}
		if c != nil {
			return localCut(at, key, u, *c)
		}
		return local(at, key, u)
	}
	var out bytes.Buffer
	var pending *plage
	ends := map[string]int64{} // fin du dernier morceau de chaque fichier
	for l := range strings.Lines(string(b)) {
		l = strings.TrimRight(l, "\r\n")
		switch t := strings.TrimSpace(strings.TrimPrefix(l, "\ufeff")); {
		case t == "":
		case cut && strings.HasPrefix(t, "#EXT-X-BYTERANGE:"):
			if c, ok := byteRange(t[len("#EXT-X-BYTERANGE:"):], -1); ok {
				pending = &c
				continue // la plage passe dans l'adresse du morceau
			}
		case cut && strings.HasPrefix(t, "#EXT-X-MAP:") && mapRange.MatchString(t):
			m := attribute.FindStringSubmatch(t)
			c, ok := byteRange(strings.TrimPrefix(strings.TrimPrefix(mapRange.FindString(t), ","), "BYTERANGE="), 0)
			if m != nil && ok {
				l = "#EXT-X-MAP:" + mapRange.ReplaceAllString(strings.TrimPrefix(t, "#EXT-X-MAP:"), "")
				l = strings.Replace(l, m[0], fmt.Sprintf(`URI="%s"`, link(m[1], &c)), 1)
				if u, err := base.Parse(m[1]); err == nil {
					ends[u.String()] = c.from + c.size
				}
				break
			}
			fallthrough
		case strings.HasPrefix(t, "#"):
			l = attribute.ReplaceAllStringFunc(l, func(a string) string { return fmt.Sprintf(`URI="%s"`, link(a[5:len(a)-1], nil)) })
		default:
			c := pending
			pending = nil
			if u, err := base.Parse(t); c != nil && err == nil {
				if c.from < 0 {
					c.from = ends[u.String()] // sans début : à la suite du précédent, ou au début du fichier
				}
				ends[u.String()] = c.from + c.size
			}
			l = link(t, c)
		}
		out.WriteString(l + "\n")
	}
	return out.Bytes()
}
