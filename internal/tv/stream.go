package tv

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/mkv"
	"github.com/rollandostudio/tivicast-desktop/internal/mp4sub"
)

// Streams sert à la télé une vidéo ou une chaîne qui vient d'Internet : la télé ne sait pas toujours s'y connecter seule.
// Adresses : /s/{clé}/{nom}. La clé est tirée au hasard ; l'adresse d'origine, qui peut contenir un mot de passe, n'est
// jamais montrée.
type Streams struct {
	// Failed : la source refuse de donner la vidéo à la télé (code HTTP), ou ne répond pas (0).
	Failed func(code int)
	// Text : les sous-titres en cours (SRT, ou WebVTT), servis aussi à côté d'un MP4 sous-titré (media.srt), comme le
	// font media et le relais du téléphone pour les télés qui les cherchent là.
	Text func(vtt bool) []byte

	mu    sync.Mutex
	open  map[string]*source
	order []string
}

type source struct {
	address string
	headers map[string]string
	live    bool
	from    float64 // vidéo HLS (liste finie) servie en flux continu : à partir de cette place (secondes), voir OpenFrom
	client  *http.Client
	file    func(context.Context) (io.ReadSeekCloser, error)
	plan    *mp4sub.Plan // MP4 avec sous-titres intégrés : morceaux de l'original (lu par at) et morceaux en mémoire
	at      func(context.Context) (io.ReaderAt, func(), error)
	caption atomic.Pointer[string] // adresse complète des sous-titres, en en-tête CaptionInfo.sec
	name    string
	once    sync.Once
	patches []mkv.Patch
	failed  func(code int)
}

// refused prévient que la source ne donne pas la vidéo (code HTTP), ou ne répond pas (0) ; pas si la télé a raccroché.
func (s *source) refused(ctx context.Context, code int) {
	if s.failed != nil && ctx.Err() == nil {
		s.failed(code)
	}
}

const agent = "VLC/3.0.21 LibVLC/3.0.21" // certains serveurs refusent un lecteur inconnu

// Open prépare une vidéo et rend son chemin sur notre serveur.
func (s *Streams) Open(address string, headers map[string]string, live bool, name string) string {
	return s.add(&source{address: address, headers: headers, live: live, name: name})
}

// OpenFrom sert en flux continu une vidéo HLS d'un site (liste finie, pas un direct) à partir de from secondes, comme le
// relais du téléphone (« stream.ts?start= ») : la télé DLNA ne sait pas s'avancer dans un flux continu, il commence donc
// au morceau qui contient from (sa place est donnée par HLSInfo.At). Un direct, lui, part du direct comme avec Open.
func (s *Streams) OpenFrom(address string, headers map[string]string, name string, from float64) string {
	return s.add(&source{address: address, headers: headers, live: true, from: max(0, from), name: name})
}

// HLSInfo : ce que dit d'elle-même la liste HLS d'une vidéo (la qualité que choisira le flux continu).
type HLSInfo struct {
	VOD  bool    // liste finie (#EXT-X-ENDLIST) : une vidéo, pas un direct
	Dur  float64 // durée totale (secondes)
	durs []float64
}

// At rend le début du morceau où commence un flux continu demandé à from secondes (celui qui contient from).
func (i HLSInfo) At(from float64) float64 {
	acc := 0.0
	for k, d := range i.durs {
		if k == len(i.durs)-1 || acc+d > from {
			break
		}
		acc += d
	}
	return acc
}

// skip : le premier morceau d'une liste finie à envoyer pour commencer à from secondes (même règle que HLSInfo.At).
func skip(list []segment, from float64) int {
	acc := 0.0
	for k, g := range list {
		if k == len(list)-1 || acc+g.dur > from {
			return k
		}
		acc += g.dur
	}
	return 0
}

// Probe lit la liste HLS d'une vidéo (et, pour une liste de qualités, celle que prendra le flux continu).
func (s *Streams) Probe(ctx context.Context, address string, headers map[string]string) (HLSInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second) // la vidéo part sans attendre davantage (comme un direct)
	defer cancel()
	src := &source{address: address, headers: headers, client: newClient()}
	b, at, err := src.fetch(ctx, address, "")
	if err != nil {
		return HLSInfo{}, err
	}
	if !bytes.HasPrefix(bytes.TrimPrefix(b, []byte("\ufeff")), []byte("#EXTM3U")) {
		return HLSInfo{}, errPlay
	}
	plan := parse(b, at)
	if video, _ := choose(b, at); video != "" {
		if plan, err = src.load(ctx, video); err != nil {
			return HLSInfo{}, err
		}
	}
	i := HLSInfo{VOD: plan.end && len(plan.list) > 0}
	for _, g := range plan.list {
		i.Dur += g.dur
		i.durs = append(i.durs, g.dur)
	}
	return i, nil
}

func newClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 20 * time.Second
	return &http.Client{Transport: t, Jar: jar}
}

// OpenFile sert un fichier que nous savons lire, et pas la télé : celui d'un disque réseau.
func (s *Streams) OpenFile(open func(context.Context) (io.ReadSeekCloser, error), name string) string {
	return s.add(&source{file: open, name: name})
}

// OpenEmbedded sert un MP4 auquel une piste de sous-titres a été ajoutée sans le recopier (voir mp4sub) ; open lit
// l'original, par plages. caption : à appeler avec l'adresse complète des sous-titres séparés (Media.Caption).
func (s *Streams) OpenEmbedded(open func(context.Context) (io.ReaderAt, func(), error), plan *mp4sub.Plan, name string) (string, func(string)) {
	src := &source{at: open, plan: plan, name: name}
	return s.add(src), func(u string) { src.caption.Store(&u) }
}

func (s *Streams) add(src *source) string {
	key := rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open = map[string]*source{}
	}
	src.client = newClient()
	src.failed = s.Failed
	s.open[key] = src
	if s.order = append(s.order, key); len(s.order) > 8 {
		delete(s.open, s.order[0])
		s.order = s.order[1:]
	}
	return "/s/" + key + "/" + url.PathEscape(src.name)
}

func (s *source) get(ctx context.Context, address, span string) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("User-Agent", agent)
	for k, v := range s.headers {
		q.Header.Set(k, v)
	}
	if span != "" {
		q.Header.Set("Range", span)
	}
	return s.client.Do(q)
}

func (s *source) fetch(ctx context.Context, address, span string) ([]byte, *url.URL, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := s.get(ctx, address, span)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return nil, nil, errors.New(res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 128<<20))
	return b, res.Request.URL, err
}

// ServeHTTP répond à la télé.
func (s *Streams) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/s/"), "/")
	s.mu.Lock()
	src := s.open[key]
	s.mu.Unlock()
	if src == nil || r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "introuvable", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "no-store")
	h.Set("Server", "Tivicast UPnP/1.0 DLNADOC/1.50")
	h["transferMode.dlna.org"] = []string{"Streaming"}
	op := "01"
	if src.live {
		op = "00"
	}
	h["contentFeatures.dlna.org"] = []string{"DLNA.ORG_OP=" + op + ";DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000"}
	if src.plan != nil {
		_, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/s/"), "/")
		if ext := strings.ToLower(path.Ext(rest)); (ext == ".srt" || ext == ".vtt") && s.Text != nil {
			b := s.Text(ext == ".vtt")
			if b == nil {
				http.Error(w, "introuvable", http.StatusNotFound)
				return
			}
			h.Set("Content-Type", "text/srt; charset=utf-8")
			if ext == ".vtt" {
				h.Set("Content-Type", "text/vtt; charset=utf-8")
			}
			h.Set("Content-Length", strconv.Itoa(len(b)))
			if r.Method == http.MethodGet {
				_, _ = w.Write(b)
			}
			return
		}
		if c := src.caption.Load(); c != nil && *c != "" {
			h["CaptionInfo.sec"] = []string{*c}
		}
		f, done, err := src.at(r.Context())
		if err != nil {
			http.Error(w, "fichier injoignable", http.StatusBadGateway)
			return
		}
		defer done()
		h.Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "", time.Time{}, src.plan.Reader(f))
	} else if src.file != nil {
		f, err := src.file(r.Context())
		if err != nil {
			http.Error(w, "fichier injoignable", http.StatusBadGateway)
			return
		}
		defer f.Close()
		h.Set("Content-Type", FileMime("http://x/"+url.PathEscape(src.name), ""))
		body := io.ReadSeeker(f)
		if r.Method == http.MethodGet && strings.HasSuffix(strings.ToLower(src.name), ".mkv") {
			if body, err = mkv.For(f); err != nil {
				http.Error(w, "fichier illisible", http.StatusBadGateway)
				return
			}
		}
		http.ServeContent(w, r, "", time.Time{}, body)
	} else if src.live {
		src.serveLive(w, r)
	} else {
		src.serveFile(w, r)
	}
}

func (s *source) serveFile(w http.ResponseWriter, r *http.Request) {
	res, err := s.get(r.Context(), s.address, r.Header.Get("Range"))
	if err != nil {
		if span := r.Header.Get("Range"); span == "" || span == "bytes=0-" { // au démarrage seulement : un raté en cours de film se rattrape
			s.refused(r.Context(), 0)
		}
		http.Error(w, "source injoignable", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		s.refused(r.Context(), res.StatusCode)
	}
	h := w.Header()
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := res.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	h.Set("Content-Type", FileMime(s.address, res.Header.Get("Content-Type")))
	w.WriteHeader(res.StatusCode)
	if r.Method == http.MethodGet {
		body := io.Reader(res.Body)
		if h.Get("Content-Type") == "video/x-matroska" {
			from := int64(0)
			if res.StatusCode == http.StatusPartialContent {
				_, _ = fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-", &from)
			}
			if from < mkv.Head {
				body = &mkv.Reader{R: body, Pos: from, Patches: s.mask(r.Context())}
			}
		}
		_, _ = io.Copy(w, body)
	}
}

// mask lit le début du film une seule fois.
func (s *source) mask(ctx context.Context) []mkv.Patch {
	s.once.Do(func() {
		if res, err := s.get(ctx, s.address, "bytes=0-"+strconv.Itoa(mkv.Head-1)); err == nil {
			defer res.Body.Close()
			head, _ := io.ReadAll(io.LimitReader(res.Body, mkv.Head))
			s.patches = mkv.Mask(head)
		}
	})
	return s.patches
}

// FileMime : le format d'une vidéo d'après son nom ; les serveurs répondent souvent « octet-stream ».
func FileMime(address, given string) string {
	u, err := url.Parse(address)
	if err == nil {
		p := strings.ToLower(u.Path)
		for ext, m := range map[string]string{".mp4": "video/mp4", ".m4v": "video/mp4", ".mkv": "video/x-matroska", ".avi": "video/x-msvideo",
			".ts": "video/mp2t", ".webm": "video/webm", ".mov": "video/quicktime", ".mpg": "video/mpeg", ".ogv": "video/ogg"} {
			if strings.HasSuffix(p, ext) {
				return m
			}
		}
	}
	if strings.HasPrefix(given, "video/") {
		return given
	}
	return "video/mp4"
}

// ------------------------------------------------------------------ direct

type segment struct {
	address, span, init, initSpan string
	seq                           int64
	dur                           float64
	key, iv                       string
	cut                           bool
}

type playlist struct {
	address string
	target  float64
	end     bool
	list    []segment
}

var (
	attributes = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)
	errPlay    = errors.New("format de chaîne non pris en charge")
)

func attrs(line string) map[string]string {
	_, v, _ := strings.Cut(line, ":")
	out := map[string]string{}
	for _, m := range attributes.FindAllStringSubmatch(v, -1) {
		out[m[1]] = strings.Trim(m[2], `"`)
	}
	return out
}

func join(base *url.URL, s string) string {
	u, err := base.Parse(strings.TrimSpace(s))
	if err != nil {
		return s
	}
	return u.String()
}

func parse(b []byte, base *url.URL) playlist {
	p := playlist{address: base.String(), target: 6}
	var next segment
	var seq int64
	ends := map[string]int64{}
	span := func(v, address string) string {
		size, at, has := strings.Cut(v, "@")
		n, _ := strconv.ParseInt(size, 10, 64)
		from := ends[address]
		if has {
			from, _ = strconv.ParseInt(at, 10, 64)
		}
		ends[address] = from + n
		return fmt.Sprintf("bytes=%d-%d", from, from+n-1)
	}
	pending := ""
	for l := range strings.Lines(string(b)) {
		l = strings.TrimSpace(l)
		_, v, _ := strings.Cut(l, ":")
		switch {
		case l == "":
		case strings.HasPrefix(l, "#EXT-X-MEDIA-SEQUENCE:"):
			seq, _ = strconv.ParseInt(v, 10, 64)
		case strings.HasPrefix(l, "#EXT-X-TARGETDURATION:"):
			if t, err := strconv.ParseFloat(v, 64); err == nil && t > 0 {
				p.target = t
			}
		case strings.HasPrefix(l, "#EXTINF:"):
			d, _, _ := strings.Cut(v, ",")
			next.dur, _ = strconv.ParseFloat(d, 64)
		case strings.HasPrefix(l, "#EXT-X-KEY:"):
			a := attrs(l)
			next.key, next.iv = "", ""
			switch a["METHOD"] {
			case "NONE":
			case "AES-128":
				next.key, next.iv = join(base, a["URI"]), a["IV"]
			default:
				next.key = "?"
			}
		case strings.HasPrefix(l, "#EXT-X-MAP:"):
			a := attrs(l)
			next.init, next.initSpan = join(base, a["URI"]), ""
			if r := a["BYTERANGE"]; r != "" {
				if !strings.Contains(r, "@") {
					r += "@0"
				}
				next.initSpan = span(r, "init")
			}
		case strings.HasPrefix(l, "#EXT-X-BYTERANGE:"):
			pending = v
		case l == "#EXT-X-ENDLIST":
			p.end = true
		case l == "#EXT-X-DISCONTINUITY":
			next.cut = true
		case strings.HasPrefix(l, "#"):
		default:
			next.address, next.seq, next.span = join(base, l), seq, ""
			if pending != "" {
				next.span, pending = span(pending, next.address), ""
			}
			p.list = append(p.list, next)
			next.cut, next.dur = false, 0
			seq++
		}
	}
	return p
}

// choose lit une liste de qualités : la meilleure que toutes les télés savent lire, et sa piste son si elle est à part.
func choose(b []byte, base *url.URL) (video, audio string) {
	sound := map[string]string{}
	type variant struct {
		uri, group string
		rate       int
		hevc       bool
	}
	var all []variant
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "#EXT-X-MEDIA:") {
			if a := attrs(l); a["TYPE"] == "AUDIO" && a["URI"] != "" && (sound[a["GROUP-ID"]] == "" || a["DEFAULT"] == "YES") {
				sound[a["GROUP-ID"]] = join(base, a["URI"])
			}
		}
		if !strings.HasPrefix(l, "#EXT-X-STREAM-INF:") {
			continue
		}
		a := attrs(l)
		c := strings.ToLower(a["CODECS"])
		v := variant{group: a["AUDIO"], hevc: strings.Contains(c, "hvc1") || strings.Contains(c, "hev1") || strings.Contains(c, "dvh")}
		v.rate, _ = strconv.Atoi(a["BANDWIDTH"])
		for _, n := range lines[i+1:] {
			if n = strings.TrimSpace(n); n != "" && !strings.HasPrefix(n, "#") {
				v.uri = join(base, n)
				break
			}
		}
		if v.uri != "" {
			all = append(all, v)
		}
	}
	best, top := variant{}, -1
	for _, v := range all {
		n := v.rate
		if !v.hevc { // le H.265 en flux continu fige certaines télés
			n += 1 << 40
		}
		if sound[v.group] == "" {
			n += 1 << 39
		}
		if n > top {
			best, top = v, n
		}
	}
	return best.uri, sound[best.group]
}

func (s *source) load(ctx context.Context, address string) (playlist, error) {
	b, at, err := s.fetch(ctx, address, "")
	if err != nil {
		return playlist{}, err
	}
	return parse(b, at), nil
}

type fetcher struct {
	s    *source
	keys map[string][]byte
}

func (f *fetcher) segment(ctx context.Context, g segment) ([]byte, error) {
	b, _, err := f.s.fetch(ctx, g.address, g.span)
	if err != nil || g.key == "" {
		return b, err
	}
	key := f.keys[g.key]
	if key == nil {
		if key, _, err = f.s.fetch(ctx, g.key, ""); err != nil {
			return nil, err
		}
		f.keys[g.key] = key
	}
	c, err := aes.NewCipher(key)
	if err != nil || len(b) == 0 || len(b)%aes.BlockSize != 0 {
		return nil, errPlay
	}
	iv := make([]byte, 16)
	if h := strings.TrimPrefix(strings.ToLower(g.iv), "0x"); h != "" {
		v, err := hex.DecodeString(strings.Repeat("0", max(0, 32-len(h))) + h)
		if err != nil || len(v) != 16 {
			return nil, errPlay
		}
		iv = v
	} else {
		binary.BigEndian.PutUint64(iv[8:], uint64(g.seq))
	}
	cipher.NewCBCDecrypter(c, iv).CryptBlocks(b, b)
	if n := int(b[len(b)-1]); n >= 1 && n <= 16 && n <= len(b) {
		b = b[:len(b)-n]
	}
	return b, nil
}

func (s *source) serveLive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	h := w.Header()
	res, err := s.get(ctx, s.address, "")
	if err != nil {
		s.refused(ctx, 0)
		http.Error(w, "chaîne injoignable", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	body := bufio.NewReaderSize(res.Body, 64<<10)
	head, _ := body.Peek(10)
	if res.StatusCode >= 400 {
		s.refused(ctx, res.StatusCode)
		http.Error(w, "chaîne injoignable", http.StatusBadGateway)
		return
	}
	if !bytes.HasPrefix(bytes.TrimPrefix(head, []byte("\ufeff")), []byte("#EXTM3U")) {
		// Déjà un flux continu : il passe tel quel.
		h.Set("Content-Type", FileMime(res.Request.URL.String(), "video/mp2t"))
		if r.Method == http.MethodGet {
			_, _ = io.Copy(w, body)
		}
		return
	}
	first, err := io.ReadAll(io.LimitReader(body, 8<<20))
	if err != nil {
		http.Error(w, "chaîne injoignable", http.StatusBadGateway)
		return
	}
	video, audio := choose(first, res.Request.URL)
	var plan, sound playlist
	if video == "" {
		plan = parse(first, res.Request.URL)
	} else if plan, err = s.load(ctx, video); err == nil && audio != "" {
		sound, err = s.load(ctx, audio)
	}
	if err != nil || len(plan.list) == 0 || plan.list[0].key == "?" || audio != "" && (plan.list[0].init != "" || len(sound.list) == 0) {
		http.Error(w, errPlay.Error(), http.StatusBadGateway)
		return
	}
	mime := "video/mp2t"
	if plan.list[0].init != "" {
		mime = "video/mp4"
	}
	h.Set("Content-Type", mime)
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	s.pump(ctx, w, plan, sound, audio != "")
}

// pump envoie les morceaux à la suite, au rythme où la télé les prend.
func (s *source) pump(ctx context.Context, w io.Writer, plan, sound playlist, split bool) {
	f := &fetcher{s, map[string][]byte{}}
	clock, merge := newClock(), &tsMerge{}
	next := int64(0)
	if !plan.end {
		next = plan.list[max(0, len(plan.list)-3)].seq // la marge habituelle des lecteurs
	} else {
		next = plan.list[skip(plan.list, s.from)].seq
	}
	init, sent, fails, cut := "", 0, 0, false
	for ctx.Err() == nil {
		progress := false
		if last := plan.list[len(plan.list)-1].seq; last < next-20 { // la chaîne a recommencé sa numérotation
			next, cut = plan.list[max(0, len(plan.list)-3)].seq, true
		}
		for _, g := range plan.list {
			if g.seq < next {
				continue
			}
			if g.seq > next && sent > 0 {
				cut = true // des morceaux perdus après une longue pause : on reprend au direct
			}
			b, err := f.segment(ctx, g)
			if ctx.Err() != nil {
				return
			}
			next, progress = g.seq+1, true
			if err != nil {
				cut = true
				continue
			}
			if g.init != "" {
				if id := g.init + g.initSpan; id != init {
					if i, _, err := s.fetch(ctx, g.init, g.initSpan); err == nil {
						b, init = append(i, b...), id
					}
				}
			} else {
				if split {
					if a, ok := match(sound, plan, g); ok {
						if x, err := f.segment(ctx, a); err == nil {
							b = merge.run(b, x)
						}
					}
				}
				b = syncTS(b)
				clock.run(b, (g.cut || cut) && sent > 0)
			}
			cut = false
			if _, err := w.Write(b); err != nil {
				return
			}
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			sent++
		}
		if plan.end {
			return
		}
		if !progress && !pause(ctx, time.Duration(max(1, min(5, plan.target/2))*float64(time.Second))) {
			return
		}
		p, err := s.load(ctx, plan.address)
		if err == nil && split {
			var a playlist
			if a, err = s.load(ctx, sound.address); err == nil && len(a.list) > 0 {
				sound = a
			}
		}
		if err != nil || len(p.list) == 0 {
			if fails++; fails > 10 || !pause(ctx, 2*time.Second) {
				return
			}
			continue
		}
		plan, fails = p, 0
	}
}

// match trouve le son d'un morceau d'image : même numéro, sinon même place à partir de la fin.
func match(sound, plan playlist, g segment) (segment, bool) {
	for _, a := range sound.list {
		if a.seq == g.seq {
			return a, true
		}
	}
	i := len(sound.list) - int(plan.list[len(plan.list)-1].seq-g.seq) - 1
	if i < 0 || i >= len(sound.list) {
		return segment{}, false
	}
	return sound.list[i], true
}
