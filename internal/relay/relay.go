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
)

// Relay écoute seulement sur ce PC, à partir de la première chaîne. Sans la clé tirée au hasard, il ne répond rien.
type Relay struct {
	mu    sync.Mutex
	base  string
	order []string
	open  map[string]session
	// Listes et clés fabriquées dans une page (inline.go) : elles n'ont pas d'adresse sur le réseau, le relais les sert.
	inline map[string]stored
	kept   []string
}

type session struct {
	base    string
	address *url.URL
	best    bool // seulement la meilleure qualité : le lecteur ne sait pas choisir
	client  *http.Client
	headers map[string]string
}

// Open rend l'adresse locale d'une chaîne. Elle finit par « .m3u8 » : sans ce nom, certains lecteurs ne reconnaissent pas la
// liste. Elle ne montre pas l'adresse d'origine, qui peut contenir un mot de passe.
func (r *Relay) Open(address string, headers map[string]string, best bool) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	base, err := r.listen()
	if err != nil {
		return "", err
	}
	return base + r.add(base, u, headers, best), nil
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
	r.open[key] = session{base, u, best, &http.Client{Transport: t, Jar: jar}, headers}
	if r.order = append(r.order, key); len(r.order) > kept {
		delete(r.open, r.order[0])
		r.order = r.order[1:]
	}
	return "/" + key + first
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
	switch {
	case !ok:
	case "/"+p[2] == first:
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
	req, err := http.NewRequestWithContext(q.Context(), q.Method, target, nil)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, h := range []string{"User-Agent", "Range", "Accept"} {
		if v := q.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	for k, v := range s.headers {
		req.Header.Set(k, v)
	}
	res, err := s.client.Do(req)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Access-Control-Allow-Origin", "*") // le lecteur Google Cast est une page web
	if t := res.Header.Get("Content-Type"); t != "" {
		h.Set("Content-Type", t)
	}
	body := bufio.NewReader(res.Body)
	if head, _ := body.Peek(10); res.StatusCode == http.StatusOK && bytes.HasPrefix(bytes.TrimPrefix(head, []byte("\ufeff")), []byte("#EXTM3U")) {
		b, err := io.ReadAll(io.LimitReader(body, maxPlaylist+1))
		if err != nil || len(b) > maxPlaylist {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if s.best {
			b = keepBest(b)
		}
		_, _ = w.Write(rewrite(s.base, key, res.Request.URL, b))
		return
	}
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, body)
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

// rewrite fait passer par ici tout ce que nomme une liste HLS : morceaux de vidéo, autres listes, clés.
func rewrite(at, key string, base *url.URL, b []byte) []byte {
	link := func(s string) string {
		u, err := base.Parse(strings.TrimSpace(s))
		if err != nil || u.Scheme != "http" && u.Scheme != "https" {
			return s
		}
		return local(at, key, u)
	}
	var out bytes.Buffer
	for l := range strings.Lines(string(b)) {
		l = strings.TrimRight(l, "\r\n")
		switch t := strings.TrimSpace(strings.TrimPrefix(l, "\ufeff")); {
		case t == "":
		case strings.HasPrefix(t, "#"):
			l = attribute.ReplaceAllStringFunc(l, func(a string) string { return fmt.Sprintf(`URI="%s"`, link(a[5:len(a)-1])) })
		default:
			l = link(t)
		}
		out.WriteString(l + "\n")
	}
	return out.Bytes()
}
