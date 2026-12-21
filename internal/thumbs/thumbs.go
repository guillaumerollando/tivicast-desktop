// Package thumbs donne l'image d'une vidéo : l'affiche posée à côté du film, sinon la miniature que sait faire le
// système. Une image est faite seulement quand on la demande, une à la fois, puis gardée en petit sur le disque.
package thumbs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/safefs"
)

const (
	size      = 480              // plus grand côté, en pixels
	maxPixels = 40_000_000       // au-delà, l'image n'est pas ouverte : elle prendrait trop de mémoire
	maxBytes  = 30 << 20         // idem pour le fichier
	patience  = 20 * time.Second // temps laissé au système pour une vidéo
)

// ErrNone : pas d'affiche, et le système ne sait pas faire de miniature de cette vidéo.
var ErrNone = errors.New("pas de miniature")

// Store garde les miniatures d'un catalogue.
type Store struct {
	cat  *catalog.Catalog
	dir  string
	turn chan struct{} // une seule fabrication à la fois

	mu   sync.Mutex
	none map[string]bool // vidéos sans miniature possible, jusqu'au prochain lancement
}

// New range les miniatures dans dir, créé au premier besoin.
func New(cat *catalog.Catalog, dir string) *Store {
	return &Store{cat: cat, dir: dir, turn: make(chan struct{}, 1), none: map[string]bool{}}
}

// File rend le fichier JPEG de la miniature d'une vidéo du catalogue, fait au besoin.
func (s *Store) File(ctx context.Context, id string) (string, error) {
	it, root, err := s.cat.Find(id)
	if err != nil {
		return "", err
	}
	poster, stamp := findPoster(root, it.Path, s.cat.Alone(id))
	h := sha256.Sum256(fmt.Appendf(nil, "%d|%d|%s|%d", it.Modified, it.Size, poster, stamp))
	key := id + "." + hex.EncodeToString(h[:6])
	file := filepath.Join(s.dir, key+".jpg")
	if ready(file) {
		return file, nil
	}
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	s.mu.Lock()
	none := s.none[key]
	s.mu.Unlock()
	if none {
		return "", ErrNone
	}
	if ready(file) { // faite pendant l'attente
		return file, nil
	}
	img := s.make(ctx, root, it, poster)
	if img == nil {
		if ctx.Err() == nil {
			s.mu.Lock()
			s.none[key] = true
			s.mu.Unlock()
		}
		return "", ErrNone
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, Shrink(img, size), &jpeg.Options{Quality: 82}); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(s.dir, id+".*.jpg"))
	for _, o := range old {
		_ = os.Remove(o)
	}
	return file, config.WriteFile(file, b.Bytes())
}

func ready(file string) bool {
	i, err := os.Stat(file)
	return err == nil && i.Size() > 0
}

func (s *Store) make(ctx context.Context, root string, it catalog.Item, poster string) image.Image {
	if poster != "" {
		if img, err := decode(root, poster); err == nil {
			return img
		}
	}
	// Le système ouvre le fichier par son chemin : on vérifie d'abord qu'il est bien dans le dossier partagé.
	f, _, err := safefs.Open(root, it.Path)
	if err != nil {
		return nil
	}
	f.Close()
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	img, err := fromSystem(ctx, filepath.Join(root, filepath.FromSlash(it.Path)), it.Mime)
	if err != nil {
		return nil
	}
	return img
}

// findPoster cherche une affiche avec les noms habituels (Kodi, Jellyfin…). « poster.jpg » ne vaut que pour un film
// seul dans son sous-dossier : sinon tous les films du dossier auraient la même image.
func findPoster(root, rel string, alone bool) (string, int64) {
	dir, base := path.Split(rel)
	base = strings.TrimSuffix(base, path.Ext(base))
	names := []string{base + "-poster", base, base + "-thumb"}
	if alone && dir != "" {
		names = append(names, "poster", "folder", "cover")
	}
	for _, n := range names {
		for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
			p := dir + n + ext
			if i, err := os.Lstat(filepath.Join(root, filepath.FromSlash(p))); err == nil && i.Mode().IsRegular() && i.Size() <= maxBytes {
				return p, i.ModTime().UnixMilli()
			}
		}
	}
	return "", 0
}

func decode(root, rel string) (image.Image, error) {
	f, _, err := safefs.Open(root, rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Decode(f)
}

// Decode lit une image JPEG, PNG ou WebP, sauf si elle prendrait trop de mémoire.
func Decode(f io.ReadSeeker) (image.Image, error) {
	c, _, err := image.DecodeConfig(io.LimitReader(f, maxBytes))
	if err != nil {
		return nil, err
	}
	if c.Width < 1 || c.Height < 1 || c.Width > maxPixels/c.Height {
		return nil, ErrNone
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(io.LimitReader(f, maxBytes))
	return img, err
}

// Shrink réduit une image à side pixels au plus grand côté (jamais agrandie), sur fond noir.
func Shrink(img image.Image, side int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if big := max(w, h); big > side {
		w, h = max(1, w*side/big), max(1, h*side/big)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.Black, image.Point{}, draw.Src) // le JPEG n'a pas de transparence
	draw.ApproxBiLinear.Scale(out, out.Bounds(), img, b, draw.Over, nil)
	return out
}

// Prune efface les miniatures des vidéos qui ne sont plus dans la collection.
func (s *Store) Prune() {
	list, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range list {
		if id, _, ok := strings.Cut(e.Name(), "."); ok && !s.cat.Has(id) {
			_ = os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
}
