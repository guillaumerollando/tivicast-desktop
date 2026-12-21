package ambiance

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Radios en ligne pour l'ambiance, trouvées dans l'annuaire libre Radio Browser (radio-browser.info, sans clé ni compte)
// par style ou par nom. Leur son est décodé par FFmpeg puis réencodé en AAC avec l'image (voir audio.go).

var (
	noisyName   = regexp.MustCompile(`^[#_\-\s*]`) // les « TOP 100 », « # … » : des compilations bruyantes
	streamTitle = regexp.MustCompile(`StreamTitle='(.*?)';`)
)

// mirrors : l'annuaire a plusieurs serveurs ; « all » en tire un au hasard, parfois en panne : on essaie les autres.
var mirrors = []string{"all.api.radio-browser.info", "de1.api.radio-browser.info", "de2.api.radio-browser.info", "fi1.api.radio-browser.info"}

type directory struct {
	ua     string
	client *http.Client
	mu     sync.Mutex
	good   string
	byTag  map[string]tagCache
	// country : le pays du PC (« FR »), pour proposer d'abord ses radios.
	country func() string
}

type tagCache struct {
	at   time.Time
	list []Station
}

type dirEntry struct {
	Name, URL, Country, Favicon, Codec string
	Resolved                           string `json:"url_resolved"`
	Bitrate                            int
}

func (d *directory) api(ctx context.Context, path string) ([]dirEntry, error) {
	d.mu.Lock()
	first := d.good
	d.mu.Unlock()
	if first == "" {
		first = mirrors[0]
	}
	order := []string{first}
	for _, m := range mirrors {
		if m != first {
			order = append(order, m)
		}
	}
	var last error
	for _, h := range order {
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		var list []dirEntry
		err := getJSON(c, d.client, d.ua, "https://"+h+"/json/"+path, &list)
		cancel()
		if err == nil {
			d.mu.Lock()
			d.good = h
			d.mu.Unlock()
			return list, nil
		}
		last = err
	}
	return nil, last
}

// playable : MP3 ou AAC seulement (comme le téléphone), et une adresse web.
func (e dirEntry) station() (Station, bool) {
	codec := strings.ToUpper(e.Codec)
	if codec != "MP3" && codec != "AAC" && codec != "AAC+" {
		return Station{}, false
	}
	u := e.Resolved
	if strings.TrimSpace(u) == "" {
		u = e.URL
	}
	name := strings.TrimSpace(e.Name)
	if !strings.HasPrefix(u, "http") || name == "" {
		return Station{}, false
	}
	logo := ""
	if strings.HasPrefix(e.Favicon, "http") {
		logo = e.Favicon
	}
	return Station{Name: name, URL: u, Country: strings.TrimSpace(e.Country), Logo: logo}, true
}

// search : une radio par son nom, les plus écoutées d'abord ; celles du pays du PC, puis le monde ; seulement celles
// dont le nom contient vraiment ce qu'on cherche.
func (d *directory) search(ctx context.Context, name string) []Station {
	q := url.QueryEscape(strings.TrimSpace(name))
	var all []dirEntry
	if cc := strings.ToUpper(d.country()); len(cc) == 2 {
		l, _ := d.api(ctx, "stations/search?name="+q+"&countrycode="+cc+"&order=clickcount&reverse=true&limit=30&hidebroken=true")
		all = append(all, l...)
	}
	w, _ := d.api(ctx, "stations/search?name="+q+"&order=clickcount&reverse=true&limit=60&hidebroken=true")
	all = append(all, w...)
	words := strings.Fields(fold(name))
	seen := map[string]bool{}
	out := []Station{}
	for _, e := range all {
		s, ok := e.station()
		if !ok || noisyName.MatchString(s.Name) {
			continue
		}
		n := fold(s.Name)
		if seen[n] {
			continue
		}
		keep := true
		for _, w := range words {
			if !strings.Contains(n, w) {
				keep = false
			}
		}
		if keep {
			seen[n] = true
			out = append(out, s)
			if len(out) == 40 {
				break
			}
		}
	}
	return out
}

// stations : les radios les plus écoutées d'un style dans l'annuaire (au moins 96 kb/s), gardées 6 h.
func (d *directory) stations(ctx context.Context, tags []string) []Station {
	seen := map[string]bool{}
	var out []Station
	for _, tag := range tags {
		d.mu.Lock()
		c, ok := d.byTag[tag]
		d.mu.Unlock()
		if !ok || time.Since(c.at) > 6*time.Hour {
			l, err := d.api(ctx, "stations/bytag/"+url.PathEscape(tag)+"?order=clickcount&reverse=true&limit=40&hidebroken=true")
			if err != nil {
				continue
			}
			c = tagCache{at: time.Now()}
			for _, e := range l {
				if e.Bitrate > 0 && e.Bitrate < 96 {
					continue
				}
				s, ok := e.station()
				low := strings.ToLower(s.Name)
				if !ok || strings.Contains(low, "christmas") || strings.Contains(low, "xmas") || noisyName.MatchString(s.Name) {
					continue
				}
				c.list = append(c.list, Station{Name: s.Name, URL: s.URL})
			}
			d.mu.Lock()
			if d.byTag == nil {
				d.byTag = map[string]tagCache{}
			}
			d.byTag[tag] = c
			d.mu.Unlock()
		}
		for _, s := range c.list {
			if k := strings.ToLower(s.Name); !seen[k] {
				seen[k] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// moodStations : les radios d'un style, dans l'ordre où on les essaie (et la liste de « Choisir une radio »). Une liste
// choisie : elle seule (l'annuaire donnerait n'importe quoi).
func (d *directory) moodStations(ctx context.Context, m Mood) []Station {
	if len(m.Picks) > 0 {
		return m.Picks
	}
	return d.stations(ctx, m.Tags)
}

func getJSON(ctx context.Context, c *http.Client, ua, address string, v any) error {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	q.Header.Set("User-Agent", ua)
	res, err := c.Do(q)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(v)
}

// ---------------------------------------------------------------- une radio qui joue

// Feed : le son d'une radio, en continu. Ouvert par openFeed (qui vérifie qu'elle envoie vraiment du MP3 ou de l'AAC),
// puis copy jusqu'à l'arrêt ; se reconnecte seul après une coupure.
type Feed struct {
	Station Station
	Type    int // 0x03 MP3, 0x0F AAC
	ua      string
	client  *http.Client
	body    io.Reader
	closer  io.Closer
	stopped atomic.Bool
	title   atomic.Pointer[func(string)]
	mu      sync.Mutex
}

// OnTitle : le morceau qui passe (« Artiste - Titre »), quand la radio le dit.
func (f *Feed) OnTitle(fn func(string)) { f.title.Store(&fn) }

func (f *Feed) say(t string) {
	if fn := f.title.Load(); fn != nil && *fn != nil {
		(*fn)(t)
	}
}

// Stop coupe la radio.
func (f *Feed) Stop() {
	f.stopped.Store(true)
	f.mu.Lock()
	if f.closer != nil {
		f.closer.Close()
	}
	f.mu.Unlock()
}

func (f *Feed) connect(ctx context.Context) (io.Reader, io.Closer, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, f.Station.URL, nil)
	if err != nil {
		return nil, nil, err
	}
	q.Header.Set("User-Agent", f.ua)
	q.Header.Set("Icy-MetaData", "1")
	res, err := f.client.Do(q)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		res.Body.Close()
		return nil, nil, errors.New(res.Status)
	}
	var r io.Reader = res.Body
	if every, err := strconv.Atoi(strings.TrimSpace(res.Header.Get("icy-metaint"))); err == nil && every > 0 {
		r = &icy{src: bufio.NewReaderSize(res.Body, 32<<10), every: every, left: every, say: f.say}
	}
	return r, res.Body, nil
}

// openFeed se connecte et reconnaît le format ; erreur si la radio ne répond pas ou n'envoie pas de son reconnu.
func openFeed(ctx context.Context, client *http.Client, ua string, s Station) (*Feed, error) {
	f := &Feed{Station: s, ua: ua, client: client}
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// Le délai ne vaut que pour l'ouverture : la lecture, elle, dure.
	r, closer, err := f.connect(context.WithoutCancel(ctx))
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(c, func() { closer.Close() })
	head := make([]byte, 8<<10)
	n, _ := io.ReadFull(r, head)
	if !stop() {
		closer.Close()
		return nil, errors.New("radio trop lente")
	}
	t := detect(head[:n])
	if t == 0 {
		closer.Close()
		return nil, errors.New("pas de son MP3 ni AAC")
	}
	f.Type = t
	f.body = io.MultiReader(strings.NewReader(string(head[:n])), r)
	f.closer = closer
	if s.Meta > 0 {
		go f.followRadioFrance(client, ua)
	}
	return f, nil
}

// copy envoie le son de la radio vers w jusqu'à son arrêt ; après une coupure, jusqu'à 6 reconnexions.
func (f *Feed) copy(w io.Writer) error {
	failures := 0
	for !f.stopped.Load() {
		f.mu.Lock()
		body := f.body
		f.mu.Unlock()
		n, err := io.Copy(w, body)
		if f.stopped.Load() {
			return nil
		}
		var pe *pipeError
		if errors.As(err, &pe) {
			return err // le décodeur s'est arrêté
		}
		if n > 64<<10 {
			failures = 0
		}
		if failures++; failures > 6 {
			return fmt.Errorf("%s : fin (%v)", f.Station.Name, err)
		}
		time.Sleep(time.Duration(failures) * 1500 * time.Millisecond)
		r, closer, cerr := f.connect(context.Background())
		if cerr != nil {
			continue
		}
		f.mu.Lock()
		f.closer.Close()
		f.body, f.closer = r, closer
		f.mu.Unlock()
		if f.stopped.Load() {
			closer.Close()
		}
	}
	return nil
}

// pipeError : l'écriture vers le décodeur a échoué (il s'est arrêté), à ne pas confondre avec une coupure de la radio.
type pipeError struct{ error }

// icy : le titre du morceau, glissé dans le flux par la radio (protocole ICY) tous les « icy-metaint » octets de son, un
// petit bloc « StreamTitle='Artiste - Titre'; ». On le retire du son et on le transmet.
type icy struct {
	src   *bufio.Reader
	every int
	left  int
	last  string
	say   func(string)
}

func (r *icy) Read(b []byte) (int, error) {
	if r.left == 0 {
		if err := r.meta(); err != nil {
			return 0, err
		}
		r.left = r.every
	}
	n, err := r.src.Read(b[:min(len(b), r.left)])
	r.left -= n
	return n, err
}

func (r *icy) meta() error {
	size, err := r.src.ReadByte()
	if err != nil || size == 0 {
		return err
	}
	block := make([]byte, int(size)*16)
	if _, err := io.ReadFull(r.src, block); err != nil {
		return err
	}
	text := strings.TrimRight(string(block), "\x00")
	if m := streamTitle.FindStringSubmatch(text); m != nil {
		if t := strings.TrimSpace(m[1]); t != "" && t != r.last {
			r.last = t
			r.say(t)
		}
	}
	return nil
}

// followRadioFrance : le titre en cours des radios Radio France (FIP, France Musique), dont les flux ne le portent pas,
// lu dans leur annonce publique du direct, au rythme qu'elle indique (10 s à 1 min). Seul l'identifiant est envoyé.
func (f *Feed) followRadioFrance(c *http.Client, ua string) {
	last := ""
	time.Sleep(2 * time.Second)
	for !f.stopped.Load() {
		wait := 30 * time.Second
		var o struct {
			Delay int64 `json:"delayToRefresh"`
			Now   *struct {
				First    string  `json:"firstLine"`
				Second   string  `json:"secondLine"`
				SongUUID *string `json:"songUuid"`
			} `json:"now"`
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		err := getJSON(ctx, c, ua, fmt.Sprintf("https://api.radiofrance.fr/livemeta/live/%d/webrf_fip_player", f.Station.Meta), &o)
		cancel()
		if err == nil {
			if o.Delay > 0 {
				wait = min(60*time.Second, max(10*time.Second, time.Duration(o.Delay)*time.Millisecond))
			}
			if n := o.Now; n != nil && n.SongUUID != nil {
				title, artist := strings.TrimSpace(n.First), strings.TrimSpace(n.Second)
				if title != "" && !strings.EqualFold(title, "Le direct") { // entre deux morceaux, ou une émission
					t := title
					if artist != "" {
						t = artist + " - " + title
					}
					if t != last {
						last = t
						f.say(t)
					}
				}
			}
		}
		for end := time.Now().Add(wait); !f.stopped.Load() && time.Now().Before(end); {
			time.Sleep(time.Second)
		}
	}
}

// openPreferred : d'abord les radios choisies, une par une, dans l'ordre ; puis seulement les autres si aucune ne répond.
func openPreferred(ctx context.Context, open func(Station) (*Feed, error), safe, rest []Station) *Feed {
	for _, s := range safe {
		if ctx.Err() != nil {
			return nil
		}
		if f, err := open(s); err == nil {
			return f
		}
	}
	var others []Station
	for _, r := range rest {
		if !slicesHasURL(safe, r.URL) {
			others = append(others, r)
		}
	}
	return openFirst(ctx, open, others)
}

func slicesHasURL(l []Station, u string) bool {
	for _, s := range l {
		if s.URL == u {
			return true
		}
	}
	return false
}

// openFirst : la première radio de la liste qui envoie vraiment du son, trois essais à la fois, dans l'ordre. Les autres
// connexions ouvertes sont refermées.
func openFirst(ctx context.Context, open func(Station) (*Feed, error), list []Station) *Feed {
	if len(list) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var mu sync.Mutex
	var winner *Feed
	jobs := make(chan Station)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for s := range jobs {
				mu.Lock()
				done := winner != nil
				mu.Unlock()
				if done || ctx.Err() != nil {
					continue
				}
				f, err := open(s)
				if err != nil {
					continue
				}
				mu.Lock()
				if winner == nil {
					winner = f
					cancel()
				} else {
					f.Stop()
				}
				mu.Unlock()
			}
		})
	}
	for _, s := range list {
		select {
		case jobs <- s:
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()
	return winner
}

// ---------------------------------------------------------------- reconnaître le son

var (
	mp3Rates  = [3][3]int{{44100, 48000, 32000}, {22050, 24000, 16000}, {11025, 12000, 8000}}
	mp3KbpsV1 = []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	mp3KbpsV2 = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
	aacRates  = []int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
)

// frame : position et longueur d'une trame trouvée.
type frame struct{ start, length int }

// detect : MP3 (0x03) ou AAC ADTS (0x0F) : trois trames d'affilée bien formées ; 0 sinon.
func detect(b []byte) int {
	for _, t := range []int{0x03, 0x0F} {
		off, ok := 0, 0
		for ok < 3 {
			f, found := nextFrame(b, off, t)
			if !found || f.start+f.length > len(b) {
				break
			}
			if ok > 0 && f.start != off {
				ok = 0 // pas collée à la précédente : faux départ
			}
			ok++
			off = f.start + f.length
		}
		if ok >= 3 {
			return t
		}
	}
	return 0
}

func nextFrame(b []byte, from, t int) (frame, bool) {
	for i := from; i+7 <= len(b); i++ {
		if b[i] != 0xFF || b[i+1]&0xE0 != 0xE0 {
			continue
		}
		var n int
		if t == 0x0F {
			n = adtsLen(b, i)
		} else {
			n = mp3Len(b, i)
		}
		if n > 0 {
			return frame{i, n}, true
		}
	}
	return frame{}, false
}

func mp3Len(b []byte, i int) int {
	h1, h2 := int(b[i+1]), int(b[i+2])
	ver, layer := (h1>>3)&3, (h1>>1)&3 // 3 : MPEG-1, 2 : MPEG-2, 0 : MPEG-2.5
	if ver == 1 || layer != 1 {
		return 0 // couche III seulement
	}
	br, sr, pad := (h2>>4)&15, (h2>>2)&3, (h2>>1)&1
	if br == 0 || br == 15 || sr == 3 {
		return 0
	}
	v1 := ver == 3
	row := 2
	if v1 {
		row = 0
	} else if ver == 2 {
		row = 1
	}
	rate := mp3Rates[row][sr]
	kbps, k := mp3KbpsV2[br], 72
	if v1 {
		kbps, k = mp3KbpsV1[br], 144
	}
	n := k*kbps*1000/rate + pad
	if n < 24 {
		return 0
	}
	return n
}

func adtsLen(b []byte, i int) int {
	if b[i+1]&0xF6 != 0xF0 { // synchro 0xFFF, couche 00
		return 0
	}
	if int(b[i+2]>>2)&15 >= len(aacRates) {
		return 0
	}
	n := int(b[i+3]&3)<<11 | int(b[i+4])<<3 | int(b[i+5])>>5
	if n < 7 {
		return 0
	}
	return n
}
