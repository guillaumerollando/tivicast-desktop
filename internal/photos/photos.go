// Package photos montre les photos du PC : le dossier Images de l'utilisateur et les dossiers partagés, chaque dossier
// qui contient des images formant un album. Rien n'est surveillé : les dossiers sont relus quand on les demande, sans
// jamais lire plus de quelques milliers de fichiers d'un coup. Les images envoyées sont des copies réduites, gardées
// dans le dossier de données ; les photos elles-mêmes ne sont jamais modifiées.
package photos

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/safefs"
	"github.com/rollandostudio/tivicast-desktop/internal/thumbs"
)

const (
	ThumbSide = 400   // vignettes, au plus grand côté
	FullSide  = 1920  // photo montrée en grand ou sur la télé
	maxSeen   = 20000 // noms lus au plus pour trouver les albums (aucun fichier n'est ouvert pour ça)
	maxPhotos = 5000  // photos gardées au plus par album (les plus récentes)
	maxDepth  = 8
	keepFull  = 40              // grandes copies gardées : elles ne servent que le temps de les regarder
	fresh     = 2 * time.Minute // au-delà, la liste est relue
)

// Les formats que le programme sait lire. HEIC n'en fait pas partie : aucun décodeur sans code C, ces photos sont ignorées.
var kinds = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}

// Root est un dossier où chercher des albums.
type Root struct{ Path, Name string }

// Album est un dossier qui contient des photos.
type Album struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Cover string `json:"cover"` // la photo la plus récente
	Date  int64  `json:"date"`  // sa date (ms)
}

// Photo est une image d'un album.
type Photo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Date   int64  `json:"date"` // date du fichier (ms)
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`

	size int64
}

type album struct {
	Album
	root, rel string // dossier de départ, et chemin de l'album dedans (séparé par des « / », « . » pour lui-même)
	photos    []Photo
	listed    time.Time
}

// Store trouve les albums et fabrique les copies réduites.
type Store struct {
	shared func() []Root // dossiers partagés, relus à chaque recherche
	dir    string
	turn   chan struct{} // deux fabrications à la fois au plus : une grande photo prend beaucoup de mémoire
	scan   sync.Mutex    // une seule recherche d'albums à la fois

	mu     sync.Mutex
	albums []*album
	found  time.Time
	sizes  map[string][2]int // largeur et hauteur des photos déjà ouvertes
}

// New range les copies dans dir, créé au premier besoin. shared donne les dossiers partagés.
func New(dir string, shared func() []Root) *Store {
	return &Store{shared: shared, dir: dir, turn: make(chan struct{}, 2), sizes: map[string][2]int{}}
}

// Dir est le dossier des copies.
func (s *Store) Dir() string { return s.dir }

var picturesOnce = sync.OnceValue(pictures)

func short(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

// isPhoto : un fichier d'image que le programme sait lire.
func isPhoto(name string) bool {
	return !safefs.HiddenName(name) && kinds[strings.ToLower(path.Ext(name))]
}

// Albums rend les albums, les plus récents d'abord. again : relire les dossiers même si la liste est récente.
func (s *Store) Albums(again bool) []Album {
	s.scan.Lock()
	defer s.scan.Unlock()
	s.mu.Lock()
	list, at := s.albums, s.found
	s.mu.Unlock()
	if again || list == nil || time.Since(at) > fresh {
		list = s.find()
		s.mu.Lock()
		s.albums, s.found = list, time.Now()
		s.mu.Unlock()
	}
	out := make([]Album, len(list))
	for i, a := range list {
		out[i] = a.Album
	}
	return out
}

func (s *Store) find() []*album {
	roots := []Root{}
	if p := picturesOnce(); p != "" {
		roots = append(roots, Root{Path: p, Name: filepath.Base(p)})
	}
	roots = append(roots, s.shared()...)
	seen, budget := map[string]bool{}, maxSeen
	var out []*album
	var walk func(r Root, rel string, depth int)
	walk = func(r Root, rel string, depth int) {
		full := filepath.Join(r.Path, filepath.FromSlash(rel))
		if budget <= 0 || seen[full] {
			return
		}
		seen[full] = true // un dossier Images dans un dossier partagé n'est compté qu'une fois
		list, err := os.ReadDir(full)
		if err != nil {
			return
		}
		a := &album{root: r.Path, rel: rel}
		var dirs []string
		for _, e := range list {
			if budget--; budget < 0 {
				break
			}
			switch name := e.Name(); {
			case e.IsDir() && !safefs.HiddenName(name): // les liens ne sont jamais suivis
				dirs = append(dirs, name)
			case e.Type().IsRegular() && isPhoto(name):
				a.Count++
				if i, err := e.Info(); err == nil && i.ModTime().UnixMilli() > a.Date {
					a.Date, a.Cover = i.ModTime().UnixMilli(), short(name)
				}
			}
		}
		if a.Count > 0 {
			a.ID, a.Name = short(full), path.Base(rel)
			if rel == "." {
				a.Name = r.Name
			}
			out = append(out, a)
		}
		if depth < maxDepth {
			for _, d := range dirs {
				walk(r, path.Join(rel, d), depth+1)
			}
		}
	}
	for _, r := range roots {
		if filepath.IsAbs(r.Path) {
			walk(r, ".", 0)
		}
	}
	slices.SortStableFunc(out, func(a, b *album) int { return cmp.Compare(b.Date, a.Date) })
	return out
}

func (s *Store) album(id string) (*album, error) {
	s.mu.Lock()
	known := s.albums != nil
	s.mu.Unlock()
	if !known {
		s.Albums(false)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.albums {
		if a.ID == id {
			return a, nil
		}
	}
	return nil, apierr.FolderNotFound
}

// Photos rend les photos d'un album, les plus récentes d'abord.
func (s *Store) Photos(id string) ([]Photo, error) {
	a, err := s.album(id)
	if err != nil {
		return nil, err
	}
	list, err := s.list(a)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(list)
	s.mu.Lock()
	for i := range out {
		wh := s.sizes[a.ID+out[i].ID]
		out[i].Width, out[i].Height = wh[0], wh[1]
	}
	s.mu.Unlock()
	return out, nil
}

// list rend les photos d'un album, relues si la liste n'est plus récente.
func (s *Store) list(a *album) ([]Photo, error) {
	s.mu.Lock()
	list, at := a.photos, a.listed
	s.mu.Unlock()
	if list != nil && time.Since(at) < fresh {
		return list, nil
	}
	list, err := read(a)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	a.photos, a.listed = list, time.Now()
	s.mu.Unlock()
	return list, nil
}

func read(a *album) ([]Photo, error) {
	dir, err := safefs.Dir(a.root, a.rel)
	if err != nil {
		return nil, err
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, safefs.RootError(dir, err)
	}
	out := []Photo{}
	for _, e := range list[:min(len(list), 4*maxPhotos)] {
		if !e.Type().IsRegular() || !isPhoto(e.Name()) {
			continue
		}
		if i, err := e.Info(); err == nil {
			out = append(out, Photo{ID: short(e.Name()), Name: e.Name(), Date: i.ModTime().UnixMilli(), size: i.Size()})
		}
	}
	slices.SortStableFunc(out, func(x, y Photo) int { return cmp.Compare(y.Date, x.Date) })
	return out[:min(len(out), maxPhotos)], nil
}

// photo retrouve une photo et son album.
func (s *Store) photo(albumID, photoID string) (*album, Photo, error) {
	a, err := s.album(albumID)
	if err != nil {
		return nil, Photo{}, err
	}
	list, err := s.list(a)
	if err != nil {
		return nil, Photo{}, err
	}
	if i := slices.IndexFunc(list, func(p Photo) bool { return p.ID == photoID }); i >= 0 {
		return a, list[i], nil
	}
	return nil, Photo{}, apierr.FileNotFound
}

// Name rend le nom du fichier d'une photo.
func (s *Store) Name(albumID, photoID string) (string, error) {
	_, p, err := s.photo(albumID, photoID)
	return p.Name, err
}

// Thumb rend le fichier JPEG de la vignette d'une photo, faite au besoin.
func (s *Store) Thumb(ctx context.Context, albumID, photoID string) (string, error) {
	return s.copy(ctx, albumID, photoID, ThumbSide)
}

// Full rend le fichier JPEG de la photo en grand (FullSide au plus), bien tournée.
func (s *Store) Full(ctx context.Context, albumID, photoID string) (string, error) {
	return s.copy(ctx, albumID, photoID, FullSide)
}

func (s *Store) copy(ctx context.Context, albumID, photoID string, side int) (string, error) {
	a, p, err := s.photo(albumID, photoID)
	if err != nil {
		return "", err
	}
	prefix := fmt.Sprintf("%s-%s-%d-", albumID, photoID, side)
	file := filepath.Join(s.dir, prefix+short(fmt.Sprint(p.Date, p.size))+".jpg")
	if i, err := os.Stat(file); err == nil && i.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(file, now, now) // reste parmi les grandes copies gardées
		return file, nil
	}
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	b, wh, err := shrink(a.root, path.Join(a.rel, p.Name), side)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.sizes[albumID+photoID] = wh
	s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(s.dir, prefix+"*.jpg")) // la photo a changé depuis
	for _, o := range old {
		_ = os.Remove(o)
	}
	if err := config.WriteFile(file, b); err != nil {
		return "", err
	}
	if side == FullSide {
		s.prune()
	}
	return file, nil
}

// shrink lit une photo du dossier root, la réduit, la tourne selon l'EXIF et rend le JPEG, avec la taille de l'original.
func shrink(root, rel string, side int) ([]byte, [2]int, error) {
	f, _, err := safefs.Open(root, rel)
	if err != nil {
		return nil, [2]int{}, err
	}
	defer f.Close()
	o := orientation(f)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, [2]int{}, err
	}
	img, err := thumbs.Decode(f)
	if err != nil {
		return nil, [2]int{}, apierr.FileNotFound // abîmée, ou trop grande pour être ouverte
	}
	small := upright(thumbs.Shrink(img, side).(*image.RGBA), o)
	wh := [2]int{img.Bounds().Dx(), img.Bounds().Dy()}
	if o >= 5 {
		wh = [2]int{wh[1], wh[0]}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, small, &jpeg.Options{Quality: 85}); err != nil {
		return nil, wh, err
	}
	return b.Bytes(), wh, nil
}

// prune ne garde que les grandes copies les plus récentes.
func (s *Store) prune() {
	list, _ := filepath.Glob(filepath.Join(s.dir, fmt.Sprintf("*-%d-*.jpg", FullSide)))
	if len(list) <= keepFull {
		return
	}
	at := map[string]time.Time{}
	for _, f := range list {
		if i, err := os.Stat(f); err == nil {
			at[f] = i.ModTime()
		}
	}
	slices.SortFunc(list, func(a, b string) int { return at[b].Compare(at[a]) })
	for _, f := range list[keepFull:] {
		_ = os.Remove(f)
	}
}
