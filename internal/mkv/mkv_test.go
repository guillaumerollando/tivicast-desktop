package mkv

import (
	"bytes"
	"io"
	"testing"
)

func el(id []byte, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	return append(append(append([]byte{}, id...), 0x40|byte(len(b)>>8), byte(len(b))), b...)
}

func film(profile, compat byte) []byte {
	conf := append([]byte{1, 0, profile << 1, 0, compat << 4}, make([]byte, 19)...)
	m := el([]byte{0x41, 0xE4}, el([]byte{0x41, 0xE7}, []byte("dvvC")), el([]byte{0x41, 0xED}, conf))
	tracks := el([]byte{0x16, 0x54, 0xAE, 0x6B}, el([]byte{0xAE}, el([]byte{0xD7}, []byte{1}), m, el([]byte{0x83}, []byte{1})))
	return bytes.Join([][]byte{{0x1A, 0x45, 0xDF, 0xA3, 0x80}, {0x16, 0x54, 0xAE, 0x6B, 0x00}, tracks, make([]byte, 5000)}, nil)
}

func TestMasque(t *testing.T) {
	src := film(8, 1)
	r, err := For(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(r)
	if len(out) != len(src) || bytes.Contains(out, []byte("dvvC")) || len(Mask(out)) != 0 {
		t.Fatal("pas masqué")
	}
	// Un morceau pris au milieu de la retouche est le même que dans l'ensemble.
	at := bytes.Index(src, []byte("dvvC")) + 2
	_, _ = r.Seek(int64(at), io.SeekStart)
	part := make([]byte, 7)
	_, _ = io.ReadFull(r, part)
	if !bytes.Equal(part, out[at:at+7]) {
		t.Fatal("morceau différent")
	}
	for _, b := range [][]byte{film(5, 0), []byte("autre chose"), nil, {0x1A, 0x45, 0xDF, 0xA3, 0x16, 0x54, 0xAE, 0x6B}} {
		if len(Mask(b)) != 0 {
			t.Fatal("à laisser tel quel")
		}
	}
}
