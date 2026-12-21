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

func TestChoix(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	day := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	photo(t, filepath.Join(root, "Vacances", "plage.jpg"), 40, 20, 6, day) // prise téléphone tourné
	photo(t, filepath.Join(root, "Vacances", "port.JPG"), 30, 30, 0, day.Add(time.Hour))
	photo(t, filepath.Join(root, "Noël", "sapin.jpeg"), 10, 10, 0, day.Add(-time.Hour))
	photo(t, filepath.Join(root, ".cache", "x.jpg"), 10, 10, 0, day)
	photo(t, filepath.Join(root, "Autre", "loin.jpg"), 10, 10, 0, day)
	f, _ := os.Create(filepath.Join(root, "Noël", "dessin.png"))
	_ = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 5, 5)))
	f.Close()
	_ = os.WriteFile(filepath.Join(root, "Noël", "iphone.heic"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(root, "film.mkv"), []byte("x"), 0o600)
	_ = os.Symlink(filepath.Join(root, "Autre", "loin.jpg"), filepath.Join(root, "Noël", "lien.jpg"))

	file := filepath.Join(data, "photos.json")
	s := New(filepath.Join(data, "photos"), file)
	if list := s.Selection(); len(list) != 0 {
		t.Fatal("choix au départ :", list)
	}
	// Des fichiers : dans l'ordre donné, sans doublon, sans ce qui n'est pas une photo lisible ni un lien.
	vac := filepath.Join(root, "Vacances")
	list, err := s.Choose([]string{filepath.Join(vac, "port.JPG"), filepath.Join(vac, "plage.jpg"), filepath.Join(vac, "port.JPG"),
		filepath.Join(root, "film.mkv"), filepath.Join(root, "Noël", "lien.jpg"), "relatif.jpg"})
	if err != nil || len(list) != 2 || list[0].Name != "port.JPG" || list[1].Name != "plage.jpg" {
		t.Fatalf("fichiers : %+v %v", list, err)
	}
	// La photo tournée de 90° sort debout : 20×40, et sa taille est connue ensuite.
	full, err := s.Full(context.Background(), list[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(full)
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width != 20 || c.Height != 40 {
		t.Fatal("photo en grand :", c, err)
	}
	if list = s.Selection(); list[1].Width != 20 || list[1].Height != 40 {
		t.Fatalf("taille : %+v", list[1])
	}
	if again, err := s.Full(context.Background(), list[1].ID); again != full || err != nil {
		t.Fatal("pas gardée :", again, err)
	}
	if _, err := s.Thumb(context.Background(), short(filepath.Join(root, "Autre", "loin.jpg"))); err == nil {
		t.Fatal("photo hors du choix servie")
	}
	// Le choix est gardé, lisible par l'utilisateur seul.
	if i, err := os.Stat(file); err != nil || i.Mode().Perm() != 0o600 {
		t.Fatal("fichier du choix :", i, err)
	}
	if again := New(filepath.Join(data, "photos"), file).Selection(); len(again) != 2 || again[0].ID != list[0].ID {
		t.Fatalf("choix relu : %+v", again)
	}
	// Rien de lisible : le choix d'avant reste.
	if empty, err := s.Choose([]string{filepath.Join(root, "film.mkv")}); err != nil || len(empty) != 0 || len(s.Selection()) != 2 {
		t.Fatal("choix vide :", empty, err)
	}
	// Un dossier : ses photos et celles de ses sous-dossiers, sauf les dossiers cachés et les liens.
	if list, err = s.ChooseFolder(root); err != nil || len(list) != 5 {
		t.Fatalf("dossier : %+v %v", list, err)
	}
	if _, err := s.ChooseFolder(filepath.Join(root, "absent")); err == nil {
		t.Fatal("dossier absent accepté")
	}
	if _, err := os.Stat(full); err != nil || list[0].Name != "loin.jpg" || list[4].Name != "port.JPG" {
		t.Fatalf("ordre, ou copie d'une photo encore choisie effacée : %+v %v", list, err)
	}
	if list, err = s.ChooseFolder(filepath.Join(root, "Noël")); err != nil || len(list) != 2 {
		t.Fatalf("autre dossier : %+v %v", list, err)
	}
	if _, err := os.Stat(full); err == nil {
		t.Fatal("copie d'une photo qui n'est plus choisie gardée")
	}
	if err := s.Clear(); err != nil || len(s.Selection()) != 0 {
		t.Fatal("vider :", err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("choix encore sur le disque")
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
