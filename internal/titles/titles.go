// Package titles met un nom, une affiche et un résumé sur les vidéos : il lit le nom du fichier, puis demande le film ou
// la série à TMDB, comme l'appli. Tout est gardé sur le disque. Rien n'est demandé tant que personne ne regarde la
// collection, ni quand l'utilisateur a coupé les affiches.
//
// This product uses the TMDB API but is not endorsed or certified by TMDB.
package titles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

const (
	workers    = 4
	retryAfter = 30 * time.Second
	maxRetry   = 5
	// TMDB demande de ne pas garder ses données plus de six mois.
	keepFound = 90 * 24 * time.Hour
	keepNone  = 14 * 24 * time.Hour
	keepSheet = 30 * 24 * time.Hour
	maxImages = 1 << 30 // au-delà, les images les moins récentes sont effacées
	saveDelay = 2 * time.Second
	tellDelay = 400 * time.Millisecond
)

// ErrOff : l'utilisateur a coupé les affiches et les résumés.
var ErrOff = errors.New("affiches coupées")

// known est un titre déjà demandé.
type known struct {
	Meta
	At    int64 `json:"at"`
	Fixed bool  `json:"fixed,omitempty"` // choisi par l'utilisateur
	seq   int64
}

// Page est la réponse à la fenêtre : les titres connus depuis le numéro demandé.
type Page struct {
	Seq     int64           `json:"seq"`
	Pending bool            `json:"pending"` // d'autres arrivent
	Offline bool            `json:"offline"` // TMDB injoignable
	Titles  map[string]Meta `json:"titles"`
}

// Store identifie les vidéos et garde les fiches.
type Store struct {
	// OnChange est appelé (sans attendre) quand des titres sont arrivés.
	OnChange func()
	// Enabled dit si l'utilisateur accepte les demandes à TMDB.
	Enabled func() bool

	dir       string
	key       string
	base, img string
	http      *http.Client
	log       *slog.Logger
	ctx       context.Context
	stop      context.CancelFunc
	images    chan struct{}

	mu      sync.Mutex
	lang    string
	seq     int64
	index   map[string]*known
	queue   []Guess
	queued  map[string]bool
	busy    int
	offline bool
	save    *time.Timer
	tell    *time.Timer
	owned   map[string][]Guess // les vidéos de la collection, par clé
	extra   map[string]bool    // titres d'ailleurs (films libres), gardés aussi
	syncing bool
	again   bool
}

// New range les fiches et les images dans dir, créé au premier besoin.
func New(dir string, log *slog.Logger) *Store {
	key := os.Getenv("TMDB_API_KEY")
	if key == "" {
		key = defaultKey
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Store{OnChange: func() {}, Enabled: func() bool { return true }, dir: dir, key: key, base: "https://api.themoviedb.org", img: "https://image.tmdb.org",
		http: &http.Client{Timeout: 20 * time.Second}, log: log, ctx: ctx, stop: stop, images: make(chan struct{}, 8), queued: map[string]bool{}}
}

// Close arrête les demandes en cours et écrit ce qui attend.
func (s *Store) Close() {
	s.stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = nil
	if s.save != nil && s.save.Stop() {
		s.write()
	}
}

func (s *Store) file(name string) string { return filepath.Join(s.dir, s.lang, name) }

// open charge les titres d'une langue. À appeler avec le verrou.
func (s *Store) open(lang string) {
	if locales[lang][0] == "" {
		lang = "en"
	}
	if s.lang == lang {
		return
	}
	if s.save != nil && s.save.Stop() {
		s.write()
	}
	s.lang, s.index, s.queue, s.queued = lang, map[string]*known{}, nil, map[string]bool{}
	s.seq++
	if b, err := os.ReadFile(s.file("titres.json")); err == nil {
		if err := json.Unmarshal(b, &s.index); err != nil || s.index == nil {
			s.index = map[string]*known{}
		}
	}
	for k, t := range s.index {
		if t == nil {
			delete(s.index, k)
			continue
		}
		t.seq = s.seq
	}
}

func (k *known) old() bool {
	keep := keepFound
	if k.ID == 0 {
		keep = keepNone
	}
	return !k.Fixed && time.Since(time.UnixMilli(k.At)) > keep
}

// Want demande les titres de ces vidéos, s'ils ne sont pas déjà connus.
func (s *Store) Want(lang string, list []Guess) {
	on := s.Enabled()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(lang)
	if !on {
		return
	}
	for _, g := range list {
		if t := s.index[g.Key]; s.queued[g.Key] || t != nil && !t.old() {
			continue
		}
		s.queued[g.Key] = true
		s.queue = append(s.queue, g)
	}
	s.offline = false
	s.work()
}

// Also demande et garde ces titres, qui ne sont pas dans la collection.
func (s *Store) Also(lang string, list []Guess) {
	extra := map[string]bool{}
	for _, g := range list {
		extra[g.Key] = true
	}
	s.mu.Lock()
	s.extra = extra
	s.mu.Unlock()
	s.Want(lang, list)
}

// Known rend un titre déjà trouvé, dans la dernière langue montrée.
func (s *Store) Known(key string) (Meta, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k := s.index[key]; k != nil {
		return k.Meta, true
	}
	return Meta{}, false
}

// Sure rend un titre déjà trouvé et dit s'il a été choisi par l'utilisateur.
func (s *Store) Sure(key string) (m Meta, fixed, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k := s.index[key]; k != nil {
		return k.Meta, k.Fixed, true
	}
	return Meta{}, false, false
}

// Alias donne à une vidéo renommée par Tivicast (règles de rangement) la fiche qu'elle avait sous son ancien nom : son nom
// de fichier change, pas le film. Retenu comme un choix de l'utilisateur, pour qu'aucune recherche ne le remplace.
func (s *Store) Alias(lang, from, to string) {
	if from == to {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(lang)
	if k := s.index[from]; k != nil && k.ID != 0 {
		s.set(to, &known{Meta: k.Meta, At: time.Now().UnixMilli(), Fixed: true})
	}
}

// Lookup reconnaît tout de suite un titre, sans le garder dans la collection.
func (s *Store) Lookup(ctx context.Context, lang string, g Guess) (Meta, error) {
	s.mu.Lock()
	s.open(lang)
	lang = s.lang
	k := s.index[g.Key]
	s.mu.Unlock()
	if k != nil {
		return k.Meta, nil
	}
	if !s.Enabled() {
		return Meta{}, ErrOff
	}
	return s.identify(ctx, g, lang)
}

func (s *Store) work() {
	for s.busy < workers && s.busy < len(s.queue) {
		s.busy++
		go s.loop(s.lang)
	}
}

func (s *Store) loop(lang string) {
	fails := 0
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		s.busy--
		s.changed()
		if s.ctx.Err() == nil { // la langue a pu changer pendant ce temps
			s.work()
		}
	}()
	for s.lang == lang && len(s.queue) > 0 && s.ctx.Err() == nil {
		g := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()
		var m Meta
		err := ErrOff
		if s.Enabled() {
			m, err = s.identify(s.ctx, g, lang)
		}
		s.mu.Lock()
		if s.lang != lang {
			return
		}
		if err == nil {
			fails = 0
			s.offline = false
			delete(s.queued, g.Key)
			s.set(g.Key, &known{Meta: m, At: time.Now().UnixMilli()})
			continue
		}
		// Pas de réseau : on réessaie un moment, puis on attend que la collection soit rouverte.
		if fails++; fails > maxRetry || errors.Is(err, ErrOff) || s.ctx.Err() != nil {
			s.queue, s.queued = nil, map[string]bool{}
			return
		}
		s.queue = append(s.queue, g)
		if !s.offline {
			s.log.Info("affiches : TMDB ne répond pas", "err", err)
		}
		s.offline = true
		s.changed()
		s.mu.Unlock()
		select {
		case <-time.After(retryAfter):
		case <-s.ctx.Done():
		}
		s.mu.Lock()
	}
}

func (s *Store) set(key string, k *known) {
	if old := s.index[key]; old != nil && old.Fixed && !k.Fixed {
		return
	}
	s.seq++
	k.seq = s.seq
	s.index[key] = k
	if s.save == nil {
		s.save = time.AfterFunc(saveDelay, func() { s.mu.Lock(); defer s.mu.Unlock(); s.write() })
	} else {
		s.save.Reset(saveDelay)
	}
	s.changed()
}

// changed prévient la fenêtre, quelques titres à la fois.
func (s *Store) changed() {
	if s.tell == nil {
		s.tell = time.AfterFunc(tellDelay, func() {
			s.mu.Lock()
			s.tell = nil
			s.mu.Unlock()
			s.OnChange()
		})
	}
}

func (s *Store) write() { s.put("titres.json", s.index) }

func (s *Store) put(name string, v any) {
	b, err := json.Marshal(v)
	if err == nil {
		if err = os.MkdirAll(filepath.Join(s.dir, s.lang), 0o700); err == nil {
			err = config.WriteFile(s.file(name), b)
		}
	}
	if err != nil {
		s.log.Warn("fiches non gardées", "err", err)
	}
}

// Since rend les titres arrivés depuis ce numéro.
func (s *Store) Since(lang string, since int64) Page {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(lang)
	p := Page{Seq: s.seq, Pending: s.busy > 0 && !s.offline, Offline: s.offline, Titles: map[string]Meta{}}
	for k, t := range s.index {
		if t.seq > since {
			p.Titles[k] = t.Meta
		}
	}
	return p
}

// Seq change dès qu'il y a quelque chose à relire.
func (s *Store) Seq() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprint(s.seq, s.busy > 0, s.offline)
}

// cached lit une fiche gardée ; à défaut, ou trop vieille, elle la demande. Hors ligne, une vieille fiche vaut mieux que rien.
func cached[T any](s *Store, lang, name string, fetch func(lang string) (T, error)) (T, error) {
	var v T
	s.mu.Lock()
	s.open(lang)
	lang = s.lang
	file := s.file(name)
	s.mu.Unlock()
	b, err := os.ReadFile(file)
	have := err == nil && json.Unmarshal(b, &v) == nil
	if i, err := os.Stat(file); have && err == nil && time.Since(i.ModTime()) < keepSheet {
		return v, nil
	}
	if !s.Enabled() {
		if have {
			return v, nil
		}
		return v, ErrOff
	}
	n, err := fetch(lang)
	if err != nil {
		if have {
			return v, nil
		}
		return n, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lang == lang {
		s.put(name, n)
	}
	return n, nil
}

// Detail rend la fiche d'un film ou d'une série.
func (s *Store) Detail(ctx context.Context, lang string, series bool, id int) (Detail, error) {
	return cached(s, lang, fmt.Sprintf("%s-%d.json", kind(series), id), func(l string) (Detail, error) { return s.fetch(ctx, id, series, l) })
}

// Season rend les épisodes d'une saison.
func (s *Store) Season(ctx context.Context, lang string, id, n int) ([]Episode, error) {
	return cached(s, lang, fmt.Sprintf("tv-%d-%d.json", id, n), func(l string) ([]Episode, error) { return s.fetchSeason(ctx, id, n, l) })
}

// Search cherche un titre à la main, pour corriger une erreur.
func (s *Store) Search(ctx context.Context, lang, query string, series bool) ([]Meta, error) {
	if !s.Enabled() {
		return nil, ErrOff
	}
	if locales[lang][0] == "" {
		lang = "en"
	}
	list, err := s.search(ctx, query, 0, series, locales[lang][0])
	out := []Meta{}
	for _, a := range list[:min(12, len(list))] {
		out = append(out, a.meta(series))
	}
	return out, err
}

// Fix retient le choix de l'utilisateur pour ces vidéos ; id 0 : ce n'est ni un film ni une série connue.
func (s *Store) Fix(ctx context.Context, lang, key string, series bool, id int) error {
	var m Meta
	if id != 0 {
		d, err := s.Detail(ctx, lang, series, id)
		if err != nil {
			return err
		}
		m = d.Meta
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(lang)
	s.set(key, &known{Meta: m, At: time.Now().UnixMilli(), Fixed: true})
	return nil
}

var (
	imageName  = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}\.(?:jpg|png)$`)
	imageSizes = map[string]bool{"w92": true, "w185": true, "w300": true, "w342": true, "w500": true, "w1280": true}
)

// URL : l'adresse de cette image chez TMDB, pour un téléphone relié qui la charge lui-même ; vide si le nom n'en est pas un.
func (s *Store) URL(size, name string) string {
	if !imageName.MatchString(name) {
		return ""
	}
	return s.img + "/t/p/" + size + "/" + name
}

func (s *Store) imageFile(size, name string) string {
	return filepath.Join(s.dir, "images", size+"-"+name)
}

// Image rend le fichier d'une image de TMDB, demandée une seule fois.
func (s *Store) Image(ctx context.Context, size, name string) (string, error) {
	if !imageSizes[size] || !imageName.MatchString(name) {
		return "", errNotFound
	}
	file := s.imageFile(size, name)
	if i, err := os.Stat(file); err == nil && i.Size() > 0 {
		if time.Since(i.ModTime()) > 24*time.Hour {
			_ = os.Chtimes(file, time.Now(), time.Now()) // servie récemment : gardée plus longtemps
		}
		return file, nil
	}
	if !s.Enabled() {
		return "", ErrOff
	}
	select {
	case s.images <- struct{}{}:
		defer func() { <-s.images }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	r, err := http.NewRequestWithContext(ctx, "GET", s.img+"/t/p/"+size+"/"+name, nil)
	if err != nil {
		return "", errNotFound
	}
	res, err := s.http.Do(r)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errNotFound
	}
	const limit = 10 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(b) > limit {
		return "", errors.New("image illisible")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return "", err
	}
	return file, config.WriteFile(file, b)
}

// Prune efface les images les moins récentes quand elles prennent trop de place.
func (s *Store) Prune() {
	list, err := os.ReadDir(filepath.Join(s.dir, "images"))
	if err != nil {
		return
	}
	type img struct {
		path string
		size int64
		at   time.Time
	}
	var all []img
	var total int64
	for _, e := range list {
		if i, err := e.Info(); err == nil {
			all = append(all, img{filepath.Join(s.dir, "images", e.Name()), i.Size(), i.ModTime()})
			total += i.Size()
		}
	}
	sort.Slice(all, func(a, b int) bool { return all[a].at.Before(all[b].at) })
	for _, i := range all {
		if total <= maxImages {
			return
		}
		if os.Remove(i.path) == nil {
			total -= i.size
		}
	}
}
