package photos

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// photo fabrique un JPEG de w×h pixels, avec l'orientation EXIF o si elle n'est pas nulle.
func photo(t *testing.T, file string, w, h, o int, at time.Time) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.White)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	out := b.Bytes()
	if o != 0 {
		tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00")
		binary.BigEndian.PutUint16(tiff[18:], uint16(o))
		seg := append([]byte("Exif\x00\x00"), tiff...)
		app := append([]byte{0xFF, 0xE1, 0, 0}, seg...)
		binary.BigEndian.PutUint16(app[2:], uint16(len(seg)+2))
		out = append(append([]byte{0xFF, 0xD8}, app...), out[2:]...)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, out, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestAlbums(t *testing.T) {
	picturesOnce = func() string { return "" }
	root, cache := t.TempDir(), t.TempDir()
	day := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	photo(t, filepath.Join(root, "Vacances", "plage.jpg"), 40, 20, 6, day) // prise téléphone tourné
	photo(t, filepath.Join(root, "Vacances", "port.JPG"), 30, 30, 0, day.Add(time.Hour))
	photo(t, filepath.Join(root, "Noël", "sapin.jpeg"), 10, 10, 0, day.Add(-time.Hour))
	photo(t, filepath.Join(root, ".cache", "x.jpg"), 10, 10, 0, day)
	f, _ := os.Create(filepath.Join(root, "Noël", "dessin.png"))
	_ = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 5, 5)))
	f.Close()
	_ = os.Chtimes(filepath.Join(root, "Noël", "dessin.png"), day.Add(-2*time.Hour), day.Add(-2*time.Hour))
	_ = os.WriteFile(filepath.Join(root, "Noël", "iphone.heic"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(root, "film.mkv"), []byte("x"), 0o600)

	s := New(cache, func() []Root { return []Root{{Path: root, Name: "Partage"}} })
	list := s.Albums(false)
	if len(list) != 2 || list[0].Name != "Vacances" || list[0].Count != 2 || list[1].Name != "Noël" || list[1].Count != 2 {
		t.Fatalf("albums : %+v", list)
	}
	ps, err := s.Photos(list[0].ID)
	if err != nil || len(ps) != 2 || ps[0].Name != "port.JPG" || list[0].Cover != ps[0].ID {
		t.Fatalf("photos : %+v %v", ps, err)
	}
	// La photo tournée de 90° sort debout : 20×40, et sa taille est connue ensuite.
	file, err := s.Full(context.Background(), list[0].ID, ps[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width != 20 || c.Height != 40 {
		t.Fatal("photo en grand :", c, err)
	}
	if ps, _ = s.Photos(list[0].ID); ps[1].Width != 20 || ps[1].Height != 40 {
		t.Fatalf("taille : %+v", ps[1])
	}
	if again, err := s.Full(context.Background(), list[0].ID, ps[1].ID); again != file || err != nil {
		t.Fatal("pas gardée :", again, err)
	}
	if _, err := s.Thumb(context.Background(), list[1].ID, ps[0].ID); err == nil {
		t.Fatal("photo d'un autre album acceptée")
	}
	if _, err := s.Photos("inconnu"); err == nil {
		t.Fatal("album inconnu accepté")
	}
}

func TestUpright(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	src.Set(0, 0, color.White) // coin en haut à gauche
	for o, want := range map[int]image.Point{1: {0, 0}, 2: {2, 0}, 3: {2, 1}, 4: {0, 1}, 5: {0, 0}, 6: {1, 0}, 7: {1, 2}, 8: {0, 2}} {
		out := upright(src, o)
		if r, _, _, _ := out.At(want.X, want.Y).RGBA(); r == 0 {
			t.Error("orientation", o, "coin mal placé")
		}
	}
}
