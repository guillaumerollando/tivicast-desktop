// Package photos tient l'album : les photos et vidéos que l'utilisateur a choisies, comme le sélecteur du téléphone.
// Seuls ces fichiers sont servis. Le choix est gardé pour la prochaine fois (une liste de chemins dans
// le dossier de données, lisible par l'utilisateur seul). Les images envoyées sont des copies réduites, gardées dans le
// dossier de données ; les photos elles-mêmes ne sont jamais modifiées.
package photos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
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
	ThumbSide = 400  // vignettes, au plus grand côté
	FullSide  = 1920 // photo montrée en grand ou sur la télé
	maxPhotos = 5000 // photos gardées au plus dans un choix
	keepFull  = 40   // grandes copies gardées : elles ne servent que le temps de les regarder
)

// Les formats que le programme sait lire. HEIC n'en fait pas partie : aucun décodeur sans code C, ces photos sont ignorées.
var kinds = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}

// Les vidéos que l'album accepte aussi (comme le sélecteur du téléphone, photos et vidéos), et leur format.
var videos = map[string]string{".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".mkv": "video/x-matroska",
	".webm": "video/webm", ".avi": "video/x-msvideo", ".3gp": "video/3gpp"}

// Photo est une image ou une vidéo choisie.
type Photo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Date   int64  `json:"date"` // date du fichier (ms)
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Video  bool   `json:"video,omitempty"` // lue en entier, puis l'album passe à la suite
}

// Store garde le choix et fabrique les copies réduites.
type Store struct {
	dir, file string        // dossier des copies, fichier du choix
	turn      chan struct{} // deux fabrications à la fois au plus : une grande photo prend beaucoup de mémoire
	choose    sync.Mutex    // un seul changement du choix à la fois

	mu     sync.Mutex
	loaded bool
	paths  []string          // les photos choisies, dans l'ordre
	ids    map[string]string // identifiant → chemin
	sizes  map[string][2]int // largeur et hauteur des photos déjà ouvertes
}

// New range les copies dans dir et le choix dans file, créés au premier besoin.
func New(dir, file string) *Store {
	return &Store{dir: dir, file: file, turn: make(chan struct{}, 2), ids: map[string]string{}, sizes: map[string][2]int{}}
}

// Dir est le dossier des copies.
func (s *Store) Dir() string { return s.dir }

func short(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

// isMedia : une image que le programme sait lire, ou une vidéo.
func isMedia(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return !safefs.HiddenName(name) && (kinds[ext] || videos[ext] != "")
}

// look : l'élément de ce chemin, si c'est toujours un vrai fichier d'image ou de vidéo (jamais un lien), et sa taille.
func look(p string) (Photo, int64, bool) {
	i, err := os.Lstat(p)
	if err != nil || !i.Mode().IsRegular() || !isMedia(i.Name()) {
		return Photo{}, 0, false
	}
	return Photo{ID: short(p), Name: i.Name(), Date: i.ModTime().UnixMilli(), Video: videos[strings.ToLower(filepath.Ext(p))] != ""}, i.Size(), true
}

type saved struct {
	Paths []string `json:"paths"`
}

// use met en place un choix ; à appeler avec mu tenu.
func (s *Store) use(paths []string) {
	s.paths, s.loaded = paths, true
	s.ids = make(map[string]string, len(paths))
	for _, p := range paths {
		s.ids[short(p)] = p
	}
}

// current rend le choix, lu sur le disque la première fois.
func (s *Store) current() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		var v saved
		if b, err := os.ReadFile(s.file); err == nil {
			_ = json.Unmarshal(b, &v)
		}
		var ok []string
		for _, p := range v.Paths {
			if filepath.IsAbs(p) && len(ok) < maxPhotos { // le fichier a pu être retouché à la main
				ok = append(ok, filepath.Clean(p))
			}
		}
		s.use(ok)
	}
	return s.paths
}

// Selection rend les photos choisies qui sont encore là (un disque débranché les cache sans les oublier).
func (s *Store) Selection() []Photo {
	out := []Photo{}
	for _, p := range s.current() {
		if ph, _, ok := look(p); ok {
			out = append(out, ph)
		}
	}
	s.mu.Lock()
	for i := range out {
		wh := s.sizes[out[i].ID]
		out[i].Width, out[i].Height = wh[0], wh[1]
	}
	s.mu.Unlock()
	return out
}

// Choose garde ces fichiers, dans cet ordre, sans les doublons ni ce qui n'est ni une photo lisible ni une vidéo. S'il n'y a rien de
// lisible, le choix d'avant reste et la liste rendue est vide.
func (s *Store) Choose(paths []string) ([]Photo, error) {
	var keep []string
	seen := map[string]bool{}
	for _, p := range paths {
		if len(keep) >= maxPhotos {
			break
		}
		if p = filepath.Clean(p); !filepath.IsAbs(p) || seen[p] {
			continue
		}
		seen[p] = true
		if _, _, ok := look(p); ok {
			keep = append(keep, p)
		}
	}
	return s.set(keep)
}

func (s *Store) set(paths []string) ([]Photo, error) {
	if len(paths) == 0 {
		return []Photo{}, nil
	}
	s.choose.Lock()
	defer s.choose.Unlock()
	b, err := json.MarshalIndent(saved{paths}, "", " ")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0o700); err != nil {
		return nil, err
	}
	if err := config.WriteFile(s.file, b); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.use(paths)
	s.mu.Unlock()
	s.forget()
	return s.Selection(), nil
}

// forget efface les copies des photos qui ne sont plus choisies.
func (s *Store) forget() {
	s.mu.Lock()
	ids := s.ids
	for id := range s.sizes {
		if ids[id] == "" {
			delete(s.sizes, id)
		}
	}
	s.mu.Unlock()
	list, _ := filepath.Glob(filepath.Join(s.dir, "*.jpg"))
	for _, f := range list {
		if id, _, _ := strings.Cut(filepath.Base(f), "-"); ids[id] == "" {
			_ = os.Remove(f)
		}
	}
}

// path rend le chemin d'une photo choisie ; aucune autre n'est jamais ouverte.
func (s *Store) path(id string) (string, error) {
	s.current()
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.ids[id]; p != "" {
		return p, nil
	}
	return "", apierr.FileNotFound
}

// Video rend le chemin et le format d'une vidéo de l'album.
func (s *Store) Video(id string) (string, string, error) {
	p, err := s.path(id)
	if err != nil {
		return "", "", err
	}
	ph, _, ok := look(p)
	if !ok || !ph.Video {
		return "", "", apierr.FileNotFound
	}
	return p, videos[strings.ToLower(filepath.Ext(p))], nil
}

// Name rend le nom du fichier d'une photo.
func (s *Store) Name(id string) (string, error) {
	p, err := s.path(id)
	return filepath.Base(p), err
}

// Thumb rend le fichier JPEG de la vignette d'une photo, faite au besoin.
func (s *Store) Thumb(ctx context.Context, id string) (string, error) {
	return s.copy(ctx, id, ThumbSide)
}

// Full rend le fichier JPEG de la photo en grand (FullSide au plus), bien tournée.
func (s *Store) Full(ctx context.Context, id string) (string, error) {
	return s.copy(ctx, id, FullSide)
}

func (s *Store) copy(ctx context.Context, id string, side int) (string, error) {
	p, err := s.path(id)
	if err != nil {
		return "", err
	}
	ph, size, ok := look(p)
	if !ok {
		return "", apierr.FileNotFound
	}
	prefix := fmt.Sprintf("%s-%d-", id, side)
	file := filepath.Join(s.dir, prefix+short(fmt.Sprint(ph.Date, size))+".jpg")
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
	var b []byte
	var wh [2]int
	if ph.Video {
		b, wh, err = frame(ctx, p, side)
	} else {
		b, wh, err = shrink(filepath.Dir(p), filepath.Base(p), side)
	}
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.sizes[id] = wh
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

// shrink lit la photo name du dossier dir, la réduit, la tourne selon l'EXIF et rend le JPEG, avec la taille de l'original.
func shrink(dir, name string, side int) ([]byte, [2]int, error) {
	f, _, err := safefs.Open(dir, name)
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

// frame : une image de la vidéo, réduite, en JPEG.
func frame(ctx context.Context, p string, side int) ([]byte, [2]int, error) {
	img, err := thumbs.Frame(ctx, p, videos[strings.ToLower(filepath.Ext(p))])
	if err != nil {
		return nil, [2]int{}, apierr.FileNotFound // le système ne sait pas en faire une image : la fenêtre montre une vignette vide
	}
	wh := [2]int{img.Bounds().Dx(), img.Bounds().Dy()}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, thumbs.Shrink(img, side), &jpeg.Options{Quality: 85}); err != nil {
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
