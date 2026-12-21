// Package channels : les chaînes de télé que chaque téléphone relié envoie à ce PC. Leurs adresses peuvent contenir les
// identifiants d'un abonnement : elles restent dans le dossier de l'utilisateur, et partent avec le téléphone retiré.
package channels

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// Channel est une chaîne, telle que le téléphone l'envoie.
type Channel struct {
	Name    string            `json:"name"`
	URL     string            `json:"url"`
	Logo    string            `json:"logo,omitempty"`
	Group   string            `json:"group,omitempty"`
	Page    string            `json:"page,omitempty"` // chaîne d'un site : sa page, à ouvrir dans le navigateur
	Fav     bool              `json:"fav,omitempty"`
	Seen    int64             `json:"seen,omitempty"` // regardée pour la dernière fois (millisecondes), sur un téléphone ou ici
	Headers map[string]string `json:"headers,omitempty"`
}

// ID ne dépend que de l'adresse. La fenêtre ne connaît que lui, jamais l'adresse.
func (c Channel) ID() string {
	h := sha256.Sum256([]byte(c.URL))
	return base64.RawURLEncoding.EncodeToString(h[:12])
}

// List est la liste d'un téléphone. Hash est calculé par lui : il ne renvoie la liste que si elle a changé.
type List struct {
	Hash     string    `json:"hash"`
	Channels []Channel `json:"channels"`
}

const (
	maxChannels = 50000
	maxLogo     = 2 << 20
	maxPixels   = 50_000_000
	logoSize    = 256     // plus grand côté d'un logo gardé
	logoExt     = ".png2" // les logos gardés par une version d'avant, en grand, s'effacent tout seuls
	retryLogo   = time.Hour
)

// Store garde les listes, une par téléphone.
type Store struct {
	dir    string
	mu     sync.Mutex
	lists  map[string]List
	rev    int64
	merged []Channel
	byID   map[string]Channel
	seen   map[string]int64     // chaînes regardées sur ce PC, par adresse
	missed map[string]time.Time // logos introuvables, à ne pas redemander tout de suite
	slots  chan struct{}
	shrink sync.Mutex
	client *http.Client
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Local : les listes ajoutées sur ce PC même, gardées comme celles d'un téléphone qui ne part jamais.
const Local = "ce-pc"

// withLocal ajoute ce PC aux téléphones reliés, en dernier : leurs favoris et leur ordre passent d'abord.
func withLocal(devices []config.Device) []config.Device {
	return append(append([]config.Device{}, devices...), config.Device{ID: Local})
}

// Open lit les listes gardées des téléphones encore reliés, et efface les autres.
func Open(dir string, devices []config.Device) *Store {
	s := &Store{dir: dir, lists: map[string]List{}, missed: map[string]time.Time{}, slots: make(chan struct{}, 6), rev: time.Now().UnixMilli(),
		client: &http.Client{Timeout: 15 * time.Second}}
	for _, d := range withLocal(devices) {
		var l List
		if b, err := os.ReadFile(s.file(d.ID)); err == nil && json.Unmarshal(b, &l) == nil {
			s.lists[d.ID] = l
		}
	}
	if b, err := os.ReadFile(filepath.Join(s.dir, seenFile)); err == nil {
		_ = json.Unmarshal(b, &s.seen)
	}
	s.merge(devices)
	s.prune()
	return s
}

// seenFile garde les chaînes regardées sur ce PC.
const seenFile = "vues.json"

// Watched note qu'une chaîne vient d'être regardée ici.
func (s *Store) Watched(id string, devices []config.Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.byID[id]
	if !ok {
		return
	}
	if s.seen == nil {
		s.seen = map[string]int64{}
	}
	s.seen[c.URL] = time.Now().UnixMilli()
	if b, err := json.Marshal(s.seen); err == nil && os.MkdirAll(s.dir, 0o700) == nil {
		_ = config.WriteFile(filepath.Join(s.dir, seenFile), b)
	}
	s.merge(devices)
}

func (s *Store) file(device string) string { return filepath.Join(s.dir, device+".json") }

// Hash dit quelle liste de ce téléphone est déjà là.
func (s *Store) Hash(device string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lists[device].Hash
}

// Put remplace la liste d'un téléphone. Ce qui n'est pas lisible est écarté.
func (s *Store) Put(device string, l List, devices []config.Device) error {
	if !safeID.MatchString(device) || len(l.Hash) > 128 {
		return errors.New("liste de chaînes non valable")
	}
	ok := make([]Channel, 0, len(l.Channels))
	for _, c := range l.Channels {
		if c, valid := clean(c); valid && len(ok) < maxChannels {
			ok = append(ok, c)
		}
	}
	l.Channels = ok
	if device == Local && len(ok) == 0 { // aucune liste sur ce PC : rien à garder
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.lists, Local)
		_ = os.Remove(s.file(Local))
		s.merge(devices)
		return nil
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := config.WriteFile(s.file(device), b); err != nil {
		return err
	}
	s.lists[device] = l
	s.merge(devices)
	s.prune()
	return nil
}

// Remove efface tout ce qu'un téléphone avait envoyé.
func (s *Store) Remove(devices []config.Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.merge(devices)
	s.prune()
}

// merge réunit les listes des téléphones reliés : une chaîne n'y est qu'une fois, les favorites d'abord.
func (s *Store) merge(devices []config.Device) {
	lists := map[string]List{}
	at, all := map[string]int{}, []Channel{}
	for _, d := range withLocal(devices) {
		l, ok := s.lists[d.ID]
		if !ok {
			continue
		}
		lists[d.ID] = l
		for _, c := range l.Channels {
			if i, seen := at[c.URL]; seen {
				all[i].Fav = all[i].Fav || c.Fav
				all[i].Seen = max(all[i].Seen, c.Seen)
				continue
			}
			at[c.URL] = len(all)
			all = append(all, c)
		}
	}
	for i := range all {
		all[i].Seen = max(all[i].Seen, s.seen[all[i].URL])
	}
	s.lists, s.byID = lists, map[string]Channel{}
	s.merged = make([]Channel, 0, len(all))
	for _, fav := range []bool{true, false} {
		for _, c := range all {
			if c.Fav == fav {
				s.merged = append(s.merged, c)
				s.byID[c.ID()] = c
			}
		}
	}
	s.rev++
}

// prune efface les listes des téléphones partis et les logos qui ne servent plus.
func (s *Store) prune() {
	keep := map[string]bool{}
	for _, c := range s.merged {
		keep[c.ID()+logoExt] = true
	}
	files, _ := os.ReadDir(s.dir)
	for _, f := range files {
		id, isList := strings.CutSuffix(f.Name(), ".json")
		if _, here := s.lists[id]; !f.IsDir() && !(isList && here) && f.Name() != seenFile {
			_ = os.Remove(filepath.Join(s.dir, f.Name()))
		}
	}
	logos := filepath.Join(s.dir, "logos")
	files, _ = os.ReadDir(logos)
	for _, f := range files {
		if !keep[f.Name()] {
			_ = os.Remove(filepath.Join(logos, f.Name()))
		}
	}
}

// State rend le nombre de chaînes, et un numéro qui change avec la liste.
func (s *Store) State() (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.merged), strconv.FormatInt(s.rev, 36)
}

// All rend toutes les chaînes, les favorites d'abord.
func (s *Store) All() []Channel {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.merged // jamais modifiée sur place : merge en fait une neuve
}

// Find retrouve une chaîne par son identifiant.
func (s *Store) Find(id string) (Channel, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.byID[id]
	return c, ok
}

func web(s string) bool {
	u, err := url.Parse(s)
	return err == nil && len(s) <= 4096 && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
}

func line(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f })
}

func clean(c Channel) (Channel, bool) {
	c.Name = strings.TrimSpace(c.Name)
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || len(c.URL) > 4096 || !line(c.URL) || c.Name == "" || len(c.Name) > 300 || !line(c.Name) {
		return c, false
	}
	switch u.Scheme { // jamais un fichier de ce PC, ni une option du lecteur vidéo
	case "http", "https", "rtsp", "rtp", "udp", "rtmp", "mms":
	default:
		return c, false
	}
	if !web(c.Logo) {
		c.Logo = ""
	}
	if !web(c.Page) {
		c.Page = ""
	}
	if len(c.Group) > 200 {
		c.Group = ""
	}
	h := map[string]string{}
	for k, v := range c.Headers {
		if k = http.CanonicalHeaderKey(k); (k == "User-Agent" || k == "Referer") && v != "" && len(v) < 1000 && line(v) {
			h[k] = v
		}
	}
	c.Headers = h
	return c, true
}

var errNoLogo = errors.New("pas de logo")

// Logo rend le fichier du logo d'une chaîne, demandé une fois à son adresse puis gardé.
func (s *Store) Logo(ctx context.Context, id string) (string, error) {
	c, ok := s.Find(id)
	if !ok || c.Logo == "" {
		return "", errNoLogo
	}
	file := filepath.Join(s.dir, "logos", id+logoExt)
	if _, err := os.Stat(file); err == nil {
		return file, nil
	}
	s.mu.Lock()
	wait := time.Since(s.missed[c.Logo]) < retryLogo
	s.mu.Unlock()
	if wait {
		return "", errNoLogo
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	b, err := s.fetch(ctx, c.Logo)
	if err != nil {
		if ctx.Err() == nil {
			s.mu.Lock()
			s.missed[c.Logo] = time.Now()
			s.mu.Unlock()
		}
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return "", err
	}
	s.shrink.Lock() // un seul grand logo ouvert à la fois
	b = small(b)
	s.shrink.Unlock()
	if b == nil {
		s.mu.Lock()
		s.missed[c.Logo] = time.Now()
		s.mu.Unlock()
		return "", errNoLogo
	}
	return file, config.WriteFile(file, b)
}

// small ramène un logo à la taille où il est montré : certains font des dizaines de millions de pixels, et la fenêtre se
// figeait en les ouvrant pendant le défilement. Un dessin (SVG) ou un format inconnu reste tel quel.
func small(b []byte) []byte {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width <= logoSize && c.Height <= logoSize {
		return b
	}
	if c.Width*c.Height > maxPixels {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return b
	}
	k := float64(logoSize) / float64(max(c.Width, c.Height))
	out := image.NewNRGBA(image.Rect(0, 0, max(1, int(float64(c.Width)*k)), max(1, int(float64(c.Height)*k))))
	draw.CatmullRom.Scale(out, out.Bounds(), img, img.Bounds(), draw.Src, nil)
	var w bytes.Buffer
	if png.Encode(&w, out) != nil {
		return b
	}
	return w.Bytes()
}

func (s *Store) fetch(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Tivicast (+https://rollandostudio.com)")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxLogo+1))
	if err != nil || res.StatusCode != http.StatusOK || len(b) > maxLogo || ImageType(b) == "" {
		return nil, errNoLogo
	}
	return b, nil
}

// ImageType rend le type d'une image d'après son contenu, ou rien si ce n'en est pas une.
func ImageType(b []byte) string {
	if t := http.DetectContentType(b); strings.HasPrefix(t, "image/") {
		return t
	}
	if strings.Contains(string(b[:min(len(b), 2048)]), "<svg") {
		return "image/svg+xml"
	}
	return ""
}
