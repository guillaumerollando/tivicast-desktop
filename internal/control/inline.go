package control

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
)

// Listes HLS fabriquées dans la page, comme le téléphone (VideoSniffer.buildInline, retour du 22/12 : lecteur
// xtremestream). Le lecteur du site monte sa liste maîtresse en mémoire (Blob passé à URL.createObjectURL), ses
// variantes en data:…;base64, et chiffre lui-même ses morceaux (AES-128-CBC, vecteur = numéro du morceau comme en HLS,
// sans « #EXT-X-KEY ») avec une clé qu'il donne au navigateur (crypto.subtle.importKey). Rien ne passe sur le réseau :
// le repérage (hook.js, sniff.js) transmet le texte de la liste, l'adresse du cadre et la clé ; le programme en fait
// une liste HLS ordinaire, vérifiée sur le premier morceau, servie par le relais. Elle part ensuite vers la télé ou le
// lecteur du PC comme toute vidéo repérée, avec le Referer et l'Origin du cadre.

// InlineList : ce que la fenêtre transmet d'une liste fabriquée dans la page.
type InlineList struct {
	Text  string // la liste, telle que la page l'a écrite (« #EXTM3U… »)
	Frame string // l'adresse du cadre qui l'a faite : base des adresses relatives, Referer et Origin
	Key   string // dernière clé AES-128 donnée par la page (32 chiffres hexadécimaux), vide si aucune
	UA    string
}

// InlineFound : la liste servie par le relais, à proposer comme une vidéo HLS repérée.
type InlineFound struct {
	URL string  `json:"url"`
	Dur float64 `json:"dur"` // secondes ; 0 : inconnue (direct)
	Q   int     `json:"q"`   // nombre de qualités
	H   int     `json:"h"`   // la plus haute
	Key bool    `json:"key"` // morceaux chiffrés par la page : clé ajoutée
}

var (
	errNeedKey  = &apierr.Error{Status: http.StatusConflict, Code: "cle_attendue", Message: "Morceaux chiffrés par la page : sa clé n'est pas encore là."}
	errNotVideo = &apierr.Error{Status: http.StatusUnprocessableEntity, Code: "pas_une_video", Message: "Cette liste ne donne pas de vidéo lisible."}
)

const maxInline = 4 << 20

// inlineStore : les listes déjà faites (une même liste redonnée ne refait rien) et les en-têtes de chacune.
type inlineStore struct {
	mu      sync.Mutex
	done    map[[32]byte]InlineFound
	headers map[string]map[string]string
	order   [][32]byte
}

func (st *inlineStore) get(id [32]byte) (InlineFound, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	f, ok := st.done[id]
	return f, ok
}

func (st *inlineStore) put(id [32]byte, f InlineFound, h map[string]string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.done == nil {
		st.done, st.headers = map[[32]byte]InlineFound{}, map[string]map[string]string{}
	}
	st.done[id], st.headers[f.URL] = f, h
	if st.order = append(st.order, id); len(st.order) > 60 {
		delete(st.headers, st.done[st.order[0]].URL)
		delete(st.done, st.order[0])
		st.order = st.order[1:]
	}
}

// headersOf : les en-têtes d'une liste faite ici ; ok faux si l'adresse n'en est pas une.
func (st *inlineStore) headersOf(address string) (map[string]string, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	h, ok := st.headers[address]
	return h, ok
}

var inlineClient = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 4 {
		return http.ErrUseLastResponse
	}
	return nil
}}

// buildInline fait de la liste de la page une liste HLS servie par le relais.
func (s *Server) buildInline(ctx context.Context, q InlineList) (InlineFound, error) {
	text := strings.TrimPrefix(q.Text, "\ufeff")
	frame, err := url.Parse(q.Frame)
	if !strings.HasPrefix(text, "#EXTM3U") || len(text) > maxInline || err != nil || (frame.Scheme != "http" && frame.Scheme != "https") ||
		frame.Host == "" || frame.User != nil {
		return InlineFound{}, apierr.BadRequest
	}
	frame.Fragment, frame.RawFragment = "", ""
	var key []byte
	if q.Key != "" {
		if key, err = hex.DecodeString(q.Key); err != nil || len(key) != 16 {
			return InlineFound{}, apierr.BadRequest
		}
	}
	id := sha256.Sum256([]byte(text + "\x00" + frame.String() + "\x00" + q.Key))
	if f, ok := s.inline.get(id); ok {
		return f, nil
	}
	headers := map[string]string{"Referer": frame.String(), "Origin": frame.Scheme + "://" + frame.Host}
	if ua := q.UA; ua != "" && len(ua) < 400 && !strings.ContainsAny(ua, "\r\n") {
		headers["User-Agent"] = ua
	}
	b := inlineBuilder{frame: frame, key: key, headers: headers, put: s.Engine.Relay.Put,
		head: func(u string) ([]byte, error) { return firstBytes(ctx, u, headers) }}
	f, err := b.build(text)
	if err != nil {
		return InlineFound{}, err
	}
	s.inline.put(id, f, headers)
	s.Engine.Log.Info("liste HLS fabriquée dans la page", "chiffrée", f.Key, "qualités", f.Q)
	return f, nil
}

// inlineBuilder : la fabrication, sans réseau ni relais (pour les essais).
type inlineBuilder struct {
	frame   *url.URL
	key     []byte
	headers map[string]string
	put     func(body []byte, kind, name string) (string, error)
	head    func(address string) ([]byte, error) // les premiers octets d'un morceau
	keyURL  string
	dur     float64
	height  int
}

func (b *inlineBuilder) build(text string) (InlineFound, error) {
	const kind = "application/vnd.apple.mpegurl"
	if !strings.Contains(text, "#EXT-X-STREAM-INF") {
		m, err := b.media(text)
		if err != nil {
			return InlineFound{}, err
		}
		u, err := b.put([]byte(m), kind, "master.m3u8")
		return InlineFound{URL: u, Dur: b.dur, Key: b.keyURL != ""}, err
	}
	var out []string
	n := 0
	var last error = errNotVideo
	for _, l := range lines(text) {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "#EXT-X-STREAM-INF"):
			if m := resolution.FindStringSubmatch(t); m != nil {
				if h, _ := strconv.Atoi(m[1]); h > b.height {
					b.height = h
				}
			}
			out = append(out, l)
		case strings.HasPrefix(t, "data:"):
			v, ok := decodeDataURL(t)
			if !ok {
				out = append(out, l)
				continue
			}
			m, err := b.media(v)
			if err != nil {
				last = err
				out = append(out, l)
				continue
			}
			u, err := b.put([]byte(m), kind, "index.m3u8")
			if err != nil {
				return InlineFound{}, err
			}
			n++
			out = append(out, u)
		case t == "" || strings.HasPrefix(t, "#"):
			out = append(out, l)
		default:
			out = append(out, b.abs(t))
		}
	}
	if n == 0 {
		return InlineFound{}, last
	}
	u, err := b.put([]byte(strings.Join(out, "\n")+"\n"), kind, "master.m3u8")
	return InlineFound{URL: u, Dur: b.dur, Q: strings.Count(text, "#EXT-X-STREAM-INF"), H: b.height, Key: b.keyURL != ""}, err
}

var (
	resolution = regexp.MustCompile(`RESOLUTION=\d+x(\d+)`)
	uriAttr    = regexp.MustCompile(`URI="([^"]+)"`)
)

func lines(t string) []string { return strings.Split(strings.ReplaceAll(t, "\r\n", "\n"), "\n") }

// abs rend absolue une adresse de la liste, avec l'adresse du cadre pour base.
func (b *inlineBuilder) abs(s string) string {
	u, err := b.frame.Parse(s)
	if err != nil {
		return s
	}
	return u.String()
}

// media : une liste de morceaux, avec des adresses absolues ; ses morceaux chiffrés par la page reçoivent la clé
// (« #EXT-X-KEY ») une fois vérifiée sur le premier.
func (b *inlineBuilder) media(text string) (string, error) {
	if !strings.Contains(text, "#EXTINF") {
		return "", errNotVideo
	}
	ls := lines(text)
	first, seq, keyed, total, end := "", int64(0), false, 0.0, false
	for i, l := range ls {
		t := strings.TrimSpace(l)
		switch {
		case t == "":
		case strings.HasPrefix(t, "#"):
			if strings.HasPrefix(t, "#EXT-X-KEY") || strings.HasPrefix(t, "#EXT-X-MAP") {
				keyed = keyed || strings.HasPrefix(t, "#EXT-X-KEY") && !strings.Contains(t, "METHOD=NONE")
				ls[i] = uriAttr.ReplaceAllStringFunc(l, func(a string) string { return `URI="` + b.abs(a[5:len(a)-1]) + `"` })
			}
			if v, ok := strings.CutPrefix(t, "#EXT-X-MEDIA-SEQUENCE:"); ok {
				seq, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			}
			if v, ok := strings.CutPrefix(t, "#EXTINF:"); ok {
				d, _, _ := strings.Cut(v, ",")
				f, _ := strconv.ParseFloat(strings.TrimSpace(d), 64)
				total += f
			}
			end = end || t == "#EXT-X-ENDLIST"
		default:
			ls[i] = b.abs(t)
			if first == "" {
				first = ls[i]
			}
		}
	}
	if end && b.dur == 0 {
		b.dur = total
	}
	out := strings.Join(ls, "\n")
	if keyed { // la liste dit déjà comment déchiffrer ses morceaux
		return out, nil
	}
	if first == "" {
		return "", errNotVideo
	}
	head, err := b.head(first)
	if err != nil {
		return "", errNotVideo
	}
	if looksLikeMedia(head) {
		return out, nil
	}
	// Morceaux illisibles tels quels : chiffrés par la page. Sans sa clé (pas encore là), on attend.
	if b.key == nil {
		return "", errNeedKey
	}
	if !decryptsTo(head, b.key, seq) {
		return "", errNotVideo
	}
	if b.keyURL == "" {
		if b.keyURL, err = b.put(b.key, "application/octet-stream", "key.bin"); err != nil {
			return "", err
		}
	}
	at := 0
	for at < len(ls) && !strings.HasPrefix(strings.TrimSpace(ls[at]), "#EXTINF") {
		at++
	}
	ls = append(ls[:at], append([]string{`#EXT-X-KEY:METHOD=AES-128,URI="` + b.keyURL + `"`}, ls[at:]...)...)
	return strings.Join(ls, "\n"), nil
}

// firstBytes lit les 4 premiers Ko d'un morceau, comme le lecteur de la page (Referer et Origin du cadre).
func firstBytes(ctx context.Context, address string, headers map[string]string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errNotVideo
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		q.Header.Set(k, v)
	}
	q.Header.Set("Range", "bytes=0-4095")
	res, err := inlineClient.Do(q)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 4096))
}

// decodeDataURL : le texte d'une adresse data: (en base64 ou non).
func decodeDataURL(u string) (string, bool) {
	meta, data, ok := strings.Cut(strings.TrimPrefix(u, "data:"), ",")
	if !ok || len(u) > maxInline {
		return "", false
	}
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		data = strings.TrimRight(strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
				return -1
			}
			return r
		}, data), "=")
		b, err := base64.RawStdEncoding.DecodeString(data)
		if err != nil {
			if b, err = base64.RawURLEncoding.DecodeString(data); err != nil {
				return "", false
			}
		}
		return string(b), true
	}
	s, err := url.PathUnescape(data)
	return s, err == nil
}

// looksLikeMedia : du MPEG-TS (octet 0x47 en 0 et en 188), du MP4 (boîte ftyp, styp, moof, sidx ou moov), ou le début
// d'un morceau de son (AAC en ADTS, ID3).
func looksLikeMedia(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	if b[0] == 0x47 && (len(b) < 189 || b[188] == 0x47) {
		return true
	}
	if len(b) >= 8 {
		switch string(b[4:8]) {
		case "ftyp", "styp", "moof", "sidx", "moov":
			return true
		}
	}
	return len(b) >= 3 && (b[0] == 0xFF && b[1]&0xF0 == 0xF0 || bytes.HasPrefix(b, []byte("ID3")))
}

// decryptsTo : le début du premier morceau, illisible tel quel, devient-il une vidéo une fois déchiffré avec cette clé
// (AES-128-CBC, vecteur = numéro du morceau, comme en HLS) ?
func decryptsTo(b, key []byte, seq int64) bool {
	if len(b) < 32 {
		return false
	}
	c, err := aes.NewCipher(key)
	if err != nil {
		return false
	}
	iv := make([]byte, 16)
	binary.BigEndian.PutUint64(iv[8:], uint64(seq))
	out := make([]byte, len(b)/16*16)
	cipher.NewCBCDecrypter(c, iv).CryptBlocks(out, b[:len(out)])
	return looksLikeMedia(out)
}

func (s *Server) inlineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/browser/inline", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxInline+64<<10)
		var q InlineList
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		f, err := s.buildInline(r.Context(), q)
		if err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, f)
	})
}
