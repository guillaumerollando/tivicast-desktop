// Package online : les films et séries qui ne sont pas sur ce PC. Ceux d'un abonnement (norme « Xtream », avec les
// identifiants que le téléphone relié donne), ceux d'un disque réseau, et les films libres fournis avec Tivicast.
// Les adresses d'un abonnement contiennent un mot de passe : la fenêtre ne connaît que des identifiants.
package online

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/nas"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

//go:embed libres.json
var freeFile []byte

// Account est un abonnement.
type Account struct {
	Name string `json:"name,omitempty"`
	Base string `json:"base"` // « http://serveur:port/ »
	User string `json:"user"`
	Pass string `json:"pass"`
}

// File est une vidéo d'un disque réseau : Path sur l'ordinateur Hosts[Host], ou son adresse si un serveur la donne.
type File struct {
	Key      string `json:"key"`
	Host     int    `json:"host"`
	Path     string `json:"path"`
	URL      string `json:"url,omitempty"`
	Modified int64  `json:"modified,omitempty"`
	Size     int64  `json:"size,omitempty"`
}

// List est ce qu'un téléphone donne. Hash est calculé par lui.
type List struct {
	Hash     string     `json:"hash"`
	Accounts []Account  `json:"accounts"`
	Hosts    []nas.Host `json:"hosts"`
	Files    []File     `json:"files"`
}

// Title est un film ou une série montré par la fenêtre.
type Title struct {
	ID     string        `json:"id"`
	Type   string        `json:"type"` // movie, show
	Title  string        `json:"title"`
	Year   int           `json:"year,omitempty"`
	Rating float64       `json:"rating,omitempty"`
	Cat    string        `json:"cat,omitempty"`
	Added  int64         `json:"added,omitempty"`
	Poster bool          `json:"poster,omitempty"`
	Free   bool          `json:"free,omitempty"`
	Guess  *titles.Guess `json:"guess,omitempty"` // film libre : son affiche et son titre traduit viennent de TMDB
}

// Item est une vidéo d'un disque réseau, montrée comme celles de ce PC.
type Item struct {
	ID       string       `json:"id"`
	Folder   string       `json:"folder"`
	Path     string       `json:"path"`
	Mime     string       `json:"mime"`
	Size     int64        `json:"size"`
	Modified int64        `json:"modified"`
	Guess    titles.Guess `json:"guess"`
}

// Folder est un ordinateur ou un NAS.
type Folder struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Items     int    `json:"items"`
	Available bool   `json:"available"`
	Remote    bool   `json:"remote"`
}

// Episode d'une série d'abonnement.
type Episode struct {
	ID      string `json:"id"`
	Season  int    `json:"season"`
	Number  int    `json:"number"`
	Title   string `json:"title,omitempty"`
	Plot    string `json:"overview,omitempty"`
	Runtime int    `json:"runtime,omitempty"`
}

// Source est de quoi lire une vidéo.
type Source struct {
	Key, Title, Poster, Mime, Name string
	URL                            string
	Host                           *nas.Host
	Path                           string
}

type entry struct {
	Title
	account *Account
	ref     string // identifiant chez le fournisseur
	poster  string
	source  Source
	plot    string
	tmdb    int
	minutes int
}

// Store garde ce que les téléphones ont donné, et les catalogues lus chez les fournisseurs.
type Store struct {
	// Free dit si les films libres sont demandés (coupés par défaut).
	Free     func() bool
	OnChange func()

	dir     string
	log     *slog.Logger
	client  *http.Client
	slots   chan struct{}
	shrink  sync.Mutex
	mu      sync.Mutex
	lists   map[string]List
	order   []string
	rev     int64
	loading bool
	loaded  time.Time
	shown   []Title
	byID    map[string]*entry
	byKey   map[string]string
	files   []Item
	folders []Folder
	missed  map[string]time.Time
}

const (
	fresh     = 12 * time.Hour
	maxFiles  = 30000
	maxAnswer = 256 << 20
	posterMax = 342
	maxCovers = 300 << 20
	agent     = "VLC/3.0.21 LibVLC/3.0.21"
)

var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Local : les abonnements et disques réseau ajoutés sur ce PC même, gardés comme ceux d'un téléphone qui ne part jamais.
const Local = "ce-pc"

func withLocal(devices []config.Device) []config.Device {
	return append(append([]config.Device{}, devices...), config.Device{ID: Local})
}

// Hash fait un identifiant à partir d'une adresse, sans la montrer.
func Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(h[:12])
}

// Open lit ce qui est gardé des téléphones encore reliés.
func Open(dir string, devices []config.Device, log *slog.Logger) *Store {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 6
	s := &Store{OnChange: func() {}, dir: dir, log: log, client: &http.Client{Transport: t, Timeout: 2 * time.Minute}, slots: make(chan struct{}, 6),
		lists: map[string]List{}, missed: map[string]time.Time{}, rev: time.Now().UnixMilli()}
	for _, d := range withLocal(devices) {
		var l List
		if b, err := os.ReadFile(s.file(d.ID)); err == nil && json.Unmarshal(b, &l) == nil {
			s.lists[d.ID] = l
		}
	}
	s.Remove(devices)
	return s
}

func (s *Store) file(device string) string { return filepath.Join(s.dir, "appareil-"+device+".json") }

// Hash dit ce que ce téléphone a déjà donné.
func (s *Store) Hash(device string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lists[device].Hash
}

func web(a string) bool {
	u, err := url.Parse(a)
	return err == nil && len(a) <= 4096 && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
}

func plain(a string) bool {
	return !strings.ContainsFunc(a, func(r rune) bool { return r < ' ' || r == 0x7f })
}

// Put remplace ce qu'un téléphone a donné.
func (s *Store) Put(device string, l List, devices []config.Device) error {
	if !safeID.MatchString(device) || len(l.Hash) > 128 || len(l.Accounts) > 20 || len(l.Hosts) > 50 {
		return errors.New("sources non valables")
	}
	ok := List{Hash: l.Hash, Hosts: l.Hosts}
	for _, a := range l.Accounts {
		if web(a.Base) && a.User != "" && plain(a.User+a.Pass) {
			if !strings.HasSuffix(a.Base, "/") {
				a.Base += "/"
			}
			ok.Accounts = append(ok.Accounts, a)
		}
	}
	for _, f := range l.Files {
		if len(ok.Files) < maxFiles && f.Host >= 0 && f.Host < len(l.Hosts) && f.Path != "" && len(f.Path) < 4096 && plain(f.Path) && f.Key != "" &&
			(f.URL == "" || web(f.URL)) {
			ok.Files = append(ok.Files, f)
		}
	}
	if device == Local && len(ok.Accounts) == 0 && len(ok.Files) == 0 { // rien d'ajouté sur ce PC : rien à garder
		s.mu.Lock()
		delete(s.lists, Local)
		s.mu.Unlock()
		_ = os.Remove(s.file(Local))
		s.Remove(devices)
		return nil
	}
	b, err := json.Marshal(ok)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := config.WriteFile(s.file(device), b); err != nil {
		return err
	}
	s.mu.Lock()
	s.lists[device] = ok
	s.mu.Unlock()
	s.Remove(devices)
	return nil
}

// Remove efface ce que les téléphones partis avaient donné.
func (s *Store) Remove(devices []config.Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keep := map[string]List{}
	s.order = nil
	accounts := map[string]bool{}
	for _, d := range withLocal(devices) {
		if l, ok := s.lists[d.ID]; ok {
			keep[d.ID] = l
			s.order = append(s.order, d.ID)
			for _, a := range l.Accounts {
				accounts[a.id()] = true
			}
		}
	}
	s.lists = keep
	files, _ := os.ReadDir(s.dir)
	for _, f := range files {
		if id, ok := strings.CutPrefix(f.Name(), "appareil-"); ok {
			if _, here := keep[strings.TrimSuffix(id, ".json")]; !here {
				_ = os.Remove(filepath.Join(s.dir, f.Name()))
			}
		} else if id, _, ok := strings.Cut(strings.TrimPrefix(f.Name(), "compte-"), "."); ok && strings.HasPrefix(f.Name(), "compte-") && !accounts[id] {
			_ = os.Remove(filepath.Join(s.dir, f.Name()))
		}
	}
	s.build()
	s.loaded = time.Time{}
}

func (a Account) id() string { return Hash(a.Base + "|" + a.User) }

func (a Account) api(action string) string {
	return a.Base + "player_api.php?" + url.Values{"username": {a.User}, "password": {a.Pass}, "action": {action}}.Encode()
}

func (a Account) link(kind, id, ext string) string {
	return a.Base + kind + "/" + url.PathEscape(a.User) + "/" + url.PathEscape(a.Pass) + "/" + url.PathEscape(id) + "." + url.PathEscape(ext)
}

func (s *Store) accounts() []Account {
	out, seen := []Account{}, map[string]bool{}
	for _, d := range s.order {
		for _, a := range s.lists[d].Accounts {
			if !seen[a.id()] {
				seen[a.id()] = true
				out = append(out, a)
			}
		}
	}
	return out
}

// build refait la liste à partir de ce qui est sur le disque. À appeler avec le verrou.
func (s *Store) build() {
	s.byID, s.byKey, s.shown = map[string]*entry{}, map[string]string{}, nil
	add := func(e *entry) {
		if s.byID[e.ID] != nil {
			return
		}
		e.Poster = e.poster != ""
		s.byID[e.ID] = e
		if e.source.Key != "" {
			s.byKey[e.source.Key] = e.ID
		}
		s.shown = append(s.shown, e.Title)
	}
	for _, a := range s.accounts() {
		for _, e := range s.read(a) {
			add(e)
		}
	}
	if s.Free != nil && s.Free() { // films libres : seulement si on les a demandés
		for _, e := range free() {
			add(e)
		}
	}
	s.nas()
	s.rev++
}

var yearEnd = regexp.MustCompile(`\s*[(\[]?((?:19|20)\d\d)[)\]]?\s*$`)

// Beaucoup de fournisseurs mettent la langue ou la qualité devant le titre : « FR - Dune », « |EN| 4K: Dune ».
var prefix = regexp.MustCompile(`^(?:\|?[A-Z]{2,3}\|?\s*[-:|]\s*|\[[^\]]{1,12}\]\s*|4K\s*[-:|]\s*)+`)

func name(raw string, year int) (string, int) {
	t := strings.TrimSpace(raw)
	if c := strings.TrimSpace(prefix.ReplaceAllString(t, "")); len(c) > 1 {
		t = c
	}
	if m := yearEnd.FindStringSubmatchIndex(t); m != nil && m[0] > 0 {
		if y, _ := strconv.Atoi(t[m[2]:m[3]]); year == 0 || year == y {
			year = y
			t = strings.TrimRight(t[:m[0]], " -–")
		}
	}
	return t, year
}

// loose lit un champ que les fournisseurs écrivent tantôt en texte, tantôt en nombre.
type loose string

func (l *loose) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*l = loose(strings.TrimSpace(s))
	} else if len(b) > 0 && (b[0] == '-' || b[0] >= '0' && b[0] <= '9') {
		*l = loose(b)
	}
	return nil // tableau, objet, null : rien
}

func (l loose) num() float64 { f, _ := strconv.ParseFloat(string(l), 64); return f }

type apiTitle struct {
	Stream   loose `json:"stream_id"`
	Series   loose `json:"series_id"`
	Name     loose `json:"name"`
	Icon     loose `json:"stream_icon"`
	Cover    loose `json:"cover"`
	Rating   loose `json:"rating"`
	Category loose `json:"category_id"`
	Ext      loose `json:"container_extension"`
	Added    loose `json:"added"`
	Modified loose `json:"last_modified"`
	Plot     loose `json:"plot"`
	Tmdb     loose `json:"tmdb"`
	TmdbID   loose `json:"tmdb_id"`
	Year     loose `json:"year"`
	Date     loose `json:"releaseDate"`
	Date2    loose `json:"release_date"`
}

func (t apiTitle) year() int {
	for _, v := range []loose{t.Year, t.Date, t.Date2} {
		if len(v) >= 4 {
			if y, err := strconv.Atoi(string(v[:4])); err == nil && y >= 1880 && y <= 2100 {
				return y
			}
		}
	}
	return 0
}

func (s *Store) cache(a Account, what string) string {
	return filepath.Join(s.dir, "compte-"+a.id()+"."+what+".json")
}

func (s *Store) read(a Account) []*entry {
	var out []*entry
	cats := func(what string) map[string]string {
		var l []struct {
			ID   loose `json:"category_id"`
			Name loose `json:"category_name"`
		}
		b, _ := os.ReadFile(s.cache(a, what))
		_ = json.Unmarshal(b, &l)
		m := map[string]string{}
		for _, c := range l {
			m[string(c.ID)] = string(c.Name)
		}
		return m
	}
	for _, k := range [][3]string{{"movie", "films", "genres-films"}, {"show", "series", "genres-series"}} {
		f, err := os.Open(s.cache(a, k[1]))
		if err != nil {
			continue
		}
		group := cats(k[2])
		// Lu au fil de l'eau : des dizaines de milliers de films.
		d := json.NewDecoder(f)
		if t, err := d.Token(); err != nil || t != json.Delim('[') {
			f.Close()
			continue
		}
		for d.More() {
			var t apiTitle
			if d.Decode(&t) != nil {
				break
			}
			id, icon := string(t.Stream), string(t.Icon)
			if k[0] == "show" {
				id, icon = string(t.Series), string(t.Cover)
			}
			if id == "" || t.Name == "" {
				continue
			}
			if !web(icon) {
				icon = ""
			}
			title, year := name(string(t.Name), t.year())
			e := &entry{Title: Title{Type: k[0], Title: title, Year: year, Cat: group[string(t.Category)], Added: int64(max(t.Added.num(), t.Modified.num())) * 1000},
				account: &a, ref: id, poster: icon, plot: string(t.Plot), tmdb: int(max(t.Tmdb.num(), t.TmdbID.num()))}
			if r := t.Rating.num(); r > 0 && r <= 10 {
				e.Rating = r
			}
			if k[0] == "movie" {
				ext := string(t.Ext)
				if ext == "" {
					ext = "mp4"
				}
				u := a.link("movie", id, ext)
				e.source = Source{Key: u, URL: u, Title: title, Poster: icon, Name: title + "." + ext, Mime: tv.FileMime(u, "")}
				e.ID = "o" + Hash(u)
			} else {
				e.ID = "o" + Hash(a.id()+"|series|"+id)
			}
			out = append(out, e)
		}
		f.Close()
	}
	return out
}

func free() []*entry {
	var l struct {
		Movies []struct {
			ID, Name, Category, Poster, URL, Plot string
			Year, Dur                             int
		}
	}
	_ = json.Unmarshal(freeFile, &l)
	out := []*entry{}
	for i, m := range l.Movies {
		g := titles.Parse(fmt.Sprintf("%s (%d).mp4", strings.ReplaceAll(m.Name, "/", " "), m.Year))
		out = append(out, &entry{Title: Title{ID: "o" + Hash(m.URL), Type: "movie", Title: m.Name, Year: m.Year, Cat: m.Category, Added: int64(len(l.Movies) - i), Free: true, Guess: &g},
			poster: m.Poster, plot: m.Plot, minutes: m.Dur / 60,
			source: Source{Key: m.URL, URL: m.URL, Title: m.Name, Poster: m.Poster, Name: m.Name + ".mp4", Mime: "video/mp4"}})
	}
	return out
}

func (s *Store) nas() {
	s.files, s.folders = []Item{}, []Folder{}
	seen, at := map[string]bool{}, map[string]int{}
	for _, d := range s.order {
		l := s.lists[d]
		for _, f := range l.Files {
			id := "n" + Hash(f.Key)
			if seen[id] {
				continue
			}
			seen[id] = true
			h := l.Hosts[f.Host]
			folder := "n" + Hash(h.Host+"|"+h.Name)
			if _, ok := at[folder]; !ok {
				at[folder] = len(s.folders)
				s.folders = append(s.folders, Folder{ID: folder, Name: h.Name, Available: true, Remote: true})
			}
			s.folders[at[folder]].Items++
			it := Item{ID: id, Folder: folder, Path: strings.Trim(f.Path, "/"), Mime: tv.FileMime("http://x/"+url.PathEscape(path.Base(f.Path)), ""), Size: f.Size, Modified: f.Modified, Guess: titles.Parse(f.Path)}
			s.files = append(s.files, it)
			src := Source{Key: f.Key, Title: it.Guess.Title, Name: path.Base(f.Path), Mime: it.Mime, Path: f.Path, URL: f.URL}
			if f.URL == "" {
				src.Host = &h
			}
			s.byID[id] = &entry{Title: Title{ID: id}, source: src}
			s.byKey[f.Key] = id
		}
	}
}

// Rev change avec ce qu'il y a à montrer ; loading : des catalogues arrivent.
func (s *Store) Rev() (rev string, loading bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strconv.FormatInt(s.rev, 36), s.loading
}

// All rend tout ce qui est à montrer, et rafraîchit les catalogues trop vieux, en arrière-plan.
func (s *Store) All() ([]Title, []Item, []Folder) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loading && time.Since(s.loaded) > time.Hour {
		s.loaded = time.Now()
		if list := s.accounts(); len(list) > 0 {
			s.loading = true
			go s.load(list)
		}
	}
	return s.shown, s.files, s.folders
}

// Guesses : les titres à demander à TMDB. Ceux d'un abonnement ont déjà leur affiche.
func (s *Store) Guesses() (files, free []titles.Guess) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.files {
		files = append(files, f.Guess)
	}
	for _, t := range s.shown {
		if t.Guess != nil {
			free = append(free, *t.Guess)
		}
	}
	return
}

func (s *Store) load(list []Account) {
	changed := false
	for _, a := range list {
		for _, k := range [][2]string{{"genres-films", "get_vod_categories"}, {"films", "get_vod_streams"}, {"genres-series", "get_series_categories"}, {"series", "get_series"}} {
			file := s.cache(a, k[0])
			if i, err := os.Stat(file); err == nil && time.Since(i.ModTime()) < fresh {
				continue
			}
			b, err := s.fetch(context.Background(), a.api(k[1]))
			if err == nil && !bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
				err = errors.New("réponse inattendue")
			}
			if err == nil {
				err = config.WriteFile(file, b)
			}
			if err != nil {
				s.log.Warn("catalogue d'abonnement illisible", "quoi", k[0], "err", hide(err))
				continue
			}
			changed = true
		}
	}
	s.mu.Lock()
	s.loading = false
	if changed {
		s.build()
	}
	s.mu.Unlock()
	s.OnChange()
}

// hide retire l'adresse d'une erreur : elle contient le mot de passe.
func hide(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

func (s *Store) fetch(ctx context.Context, address string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("adresse illisible")
	}
	r.Header.Set("User-Agent", agent)
	res, err := s.client.Do(r)
	if err != nil {
		return nil, hide(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if len(b) > maxAnswer {
		return nil, errors.New("réponse trop longue")
	}
	return b, err
}

func (s *Store) find(id string) *entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byID[id]
}

// Info : ce qu'on sait d'un titre avant de demander à TMDB.
type Info struct {
	Title
	Plot     string
	TMDB     int
	Minutes  int
	Episodes []Episode
}

// Info rend la fiche d'un titre, avec les épisodes d'une série.
func (s *Store) Info(ctx context.Context, id string) (Info, bool) {
	e := s.find(id)
	if e == nil || e.Type == "" {
		return Info{}, false
	}
	out := Info{Title: e.Title, Plot: e.plot, TMDB: e.tmdb, Minutes: e.minutes}
	if e.Type == "show" {
		list, err := s.episodes(ctx, e)
		if err != nil {
			s.log.Warn("épisodes illisibles", "err", hide(err))
		}
		for _, x := range list {
			out.Episodes = append(out.Episodes, x.Episode)
		}
	}
	return out, true
}

type episode struct {
	Episode
	ext, image string
}

func (s *Store) episodes(ctx context.Context, e *entry) ([]episode, error) {
	file := s.cache(*e.account, "serie-"+Hash(e.ref))
	b, err := os.ReadFile(file)
	if i, serr := os.Stat(file); err != nil || serr != nil || time.Since(i.ModTime()) > fresh {
		n, ferr := s.fetch(ctx, e.account.api("get_series_info")+"&series_id="+url.QueryEscape(e.ref))
		if ferr == nil && json.Valid(n) {
			b = n
			_ = config.WriteFile(file, b)
		} else if err != nil {
			return nil, ferr
		}
	}
	type one struct {
		ID     loose `json:"id"`
		Season loose `json:"season"`
		Number loose `json:"episode_num"`
		Title  loose `json:"title"`
		Ext    loose `json:"container_extension"`
		Info   json.RawMessage
	}
	var r struct{ Episodes json.RawMessage }
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	seasons := map[string][]one{}
	if json.Unmarshal(r.Episodes, &seasons) != nil {
		var l [][]one
		_ = json.Unmarshal(r.Episodes, &l)
		for i, x := range l {
			seasons[strconv.Itoa(i+1)] = x
		}
	}
	out := []episode{}
	for k, l := range seasons {
		for i, x := range l {
			if x.ID == "" {
				continue
			}
			var info struct {
				Image loose `json:"movie_image"`
				Plot  loose `json:"plot"`
				Secs  loose `json:"duration_secs"`
			}
			_ = json.Unmarshal(x.Info, &info)
			n := episode{Episode: Episode{ID: e.ID + "." + string(x.ID), Season: int(x.Season.num()), Number: int(x.Number.num()), Title: string(x.Title), Plot: string(info.Plot), Runtime: int(info.Secs.num()) / 60}, ext: string(x.Ext), image: string(info.Image)}
			if x.Season == "" {
				n.Season, _ = strconv.Atoi(k)
			}
			if n.Number == 0 {
				n.Number = i + 1
			}
			if n.ext == "" {
				n.ext = "mp4"
			}
			if strings.Contains(strings.ToLower(n.Title), strings.ToLower(e.Title.Title)) { // « Dark - S01E02 » n'apprend rien
				n.Title = ""
			}
			out = append(out, n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Season < out[j].Season || out[i].Season == out[j].Season && out[i].Number < out[j].Number
	})
	return out, nil
}

// Source rend de quoi lire un film, un épisode ou un fichier d'un disque réseau.
func (s *Store) Source(ctx context.Context, id string) (Source, bool) {
	show, ep, isEp := strings.Cut(id, ".")
	e := s.find(show)
	if e == nil {
		return Source{}, false
	}
	if !isEp {
		return e.source, e.source.Key != ""
	}
	if e.Type != "show" {
		return Source{}, false
	}
	list, _ := s.episodes(ctx, e)
	for _, x := range list {
		if x.ID == show+"."+ep {
			u := e.account.link("series", ep, x.ext)
			t := fmt.Sprintf("%s S%02dE%02d", e.Title.Title, x.Season, x.Number)
			return Source{Key: u, URL: u, Title: t, Poster: e.poster, Name: t + "." + x.ext, Mime: tv.FileMime(u, "")}, true
		}
	}
	return Source{}, false
}

// Owned dit si cette adresse vient d'un abonnement connu : un relevé du téléphone qui la nomme peut alors être rouvert.
func (s *Store) Owned(address string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.accounts() {
		for _, k := range []string{"movie/", "series/"} {
			if strings.HasPrefix(address, a.Base+k) {
				return true
			}
		}
	}
	return false
}

// Card : ce que la carte d'une vidéo montre sans TMDB (frontend/library.js, goingCard). Guess : le titre à demander à
// TMDB (film libre, fichier d'un disque réseau) ; File : un fichier d'un disque réseau ; Show : une série ; Poster :
// l'adresse de son affiche. Un épisode (« série.n ») : celle de sa série.
type Card struct {
	Guess  *titles.Guess
	File   bool
	Show   bool
	Poster string
}

// CardOf rend la carte de cette vidéo.
func (s *Store) CardOf(id string) (Card, bool) {
	show, _, _ := strings.Cut(id, ".")
	e := s.find(show)
	if e == nil {
		return Card{}, false
	}
	if e.Type == "" { // fichier d'un disque réseau
		g := titles.Parse(e.source.Path)
		return Card{Guess: &g, File: true}, true
	}
	return Card{Guess: e.Guess, Show: e.Type == "show", Poster: e.poster}, true
}

// ByKey retrouve l'identifiant d'une vidéo d'après son adresse.
func (s *Store) ByKey(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byKey[key]
	return id, ok
}

var errNone = errors.New("pas d'image")

// Poster rend l'affiche d'un titre, demandée une fois à son adresse, réduite, puis gardée.
func (s *Store) Poster(ctx context.Context, id string) (string, error) {
	e := s.find(id)
	if e == nil {
		return "", errNone
	}
	return s.Cover(ctx, e.poster)
}

// Cover rend l'image de cette adresse, réduite et gardée.
func (s *Store) Cover(ctx context.Context, address string) (string, error) {
	if !web(address) {
		return "", errNone
	}
	file := filepath.Join(s.dir, "affiches", Hash(address)+".jpg")
	if i, err := os.Stat(file); err == nil {
		if time.Since(i.ModTime()) > 24*time.Hour {
			_ = os.Chtimes(file, time.Now(), time.Now())
		}
		return file, nil
	}
	s.mu.Lock()
	wait := time.Since(s.missed[address]) < time.Hour
	s.mu.Unlock()
	if wait {
		return "", errNone
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	fctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := s.fetch(fctx, address)
	if err == nil {
		s.shrink.Lock()
		b, err = small(b)
		s.shrink.Unlock()
	}
	if err != nil {
		if ctx.Err() == nil {
			s.mu.Lock()
			s.missed[address] = time.Now()
			s.mu.Unlock()
		}
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return "", err
	}
	return file, config.WriteFile(file, b)
}

func small(b []byte) ([]byte, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width*c.Height > 50_000_000 {
		return nil, errNone
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	w := min(c.Width, posterMax)
	out := image.NewRGBA(image.Rect(0, 0, w, max(1, c.Height*w/c.Width)))
	draw.Draw(out, out.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(out, out.Bounds(), img, img.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, out, &jpeg.Options{Quality: 85})
	return buf.Bytes(), err
}

// Prune efface les affiches les moins récentes quand elles prennent trop de place.
func (s *Store) Prune() {
	dir := filepath.Join(s.dir, "affiches")
	files, _ := os.ReadDir(dir)
	type img struct {
		name string
		size int64
		at   time.Time
	}
	var all []img
	total := int64(0)
	for _, f := range files {
		if i, err := f.Info(); err == nil {
			all = append(all, img{f.Name(), i.Size(), i.ModTime()})
			total += i.Size()
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	for _, i := range all {
		if total <= maxCovers {
			return
		}
		if os.Remove(filepath.Join(dir, i.name)) == nil {
			total -= i.size
		}
	}
}

// Rebuild refait la liste, après un changement de réglage.
func (s *Store) Rebuild() {
	s.mu.Lock()
	s.build()
	s.mu.Unlock()
	s.OnChange()
}
