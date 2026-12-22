package control

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func tsPackets(n int) []byte {
	b := make([]byte, 188*n)
	for i := 0; i < n; i++ {
		b[i*188] = 0x47
	}
	return b
}

// encrypt : comme le lecteur xtremestream, AES-128-CBC (bourrage PKCS#7), vecteur = numéro du morceau.
func encrypt(t *testing.T, plain, key []byte, seq int64) []byte {
	t.Helper()
	c, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	pad := 16 - len(plain)%16
	b := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	iv := make([]byte, 16)
	binary.BigEndian.PutUint64(iv[8:], uint64(seq))
	cipher.NewCBCEncrypter(c, iv).CryptBlocks(b, b)
	return b
}

func TestDataURL(t *testing.T) {
	list := "#EXTM3U\n#EXTINF:4,\nseg-0.html\n"
	for _, u := range []string{
		"data:application/vnd.apple.mpegurl;base64," + base64.StdEncoding.EncodeToString([]byte(list)),
		"data:application/vnd.apple.mpegurl;base64," + base64.RawStdEncoding.EncodeToString([]byte(list)),
		"data:application/vnd.apple.mpegurl," + url.PathEscape(list),
	} {
		if got, ok := decodeDataURL(u); !ok || got != list {
			t.Errorf("%.60s… → %q %v", u, got, ok)
		}
	}
	if _, ok := decodeDataURL("data:application/vnd.apple.mpegurl;base64,@@@"); ok {
		t.Error("base64 invalide accepté")
	}
}

func TestVideoReconnue(t *testing.T) {
	mp4 := append([]byte{0, 0, 0, 24}, []byte("ftypisom0000")...)
	moof := append([]byte{0, 0, 0, 24}, []byte("moof0000")...)
	for name, c := range map[string]struct {
		b    []byte
		want bool
	}{
		"ts": {tsPackets(3), true}, "ts court": {tsPackets(1)[:100], true}, "mp4": {mp4, true}, "fmp4": {moof, true},
		"id3": {[]byte("ID3\x04\x00"), true}, "aac": {[]byte{0xFF, 0xF1, 0x50}, true},
		"html": {[]byte("<!doctype html><html>"), false}, "vide": {nil, false},
		"ts faux": {append([]byte{0x47}, make([]byte, 300)...), false},
	} {
		if looksLikeMedia(c.b) != c.want {
			t.Error(name)
		}
	}
}

func TestDechiffrement(t *testing.T) {
	key := []byte("0123456789abcdef")
	enc := encrypt(t, tsPackets(20), key, 7)
	if looksLikeMedia(enc[:4096]) {
		t.Fatal("chiffré pris pour une vidéo")
	}
	if !decryptsTo(enc[:4096], key, 7) {
		t.Error("bonne clé, bon numéro : pas reconnu")
	}
	// Un autre numéro ne change que le premier bloc, pas son premier octet : seule la clé compte ici.
	if decryptsTo(enc[:4096], []byte("fedcba9876543210"), 7) || decryptsTo(enc[:20], key, 7) {
		t.Error("mauvaise clé, ou trop court, accepté")
	}
}

// fakeRelay : Put sans réseau ; head lit les morceaux d'un faux site.
type fakeRelay struct{ items map[string][]byte }

func (f *fakeRelay) put(b []byte, _, name string) (string, error) {
	if f.items == nil {
		f.items = map[string][]byte{}
	}
	u := fmt.Sprintf("http://127.0.0.1:9/x/%d/%s", len(f.items), name)
	f.items[u] = b
	return u, nil
}

func TestListeFabriquee(t *testing.T) {
	key := []byte("0123456789abcdef")
	frame, _ := url.Parse("https://lecteur.test/embed/abc?x=1")
	segs := map[string][]byte{
		"https://lecteur.test/embed/seg-0.html":     encrypt(t, tsPackets(30), key, 0),
		"https://cdn.test/hd/seg-0.html":            encrypt(t, tsPackets(30), key, 0),
		"https://lecteur.test/clair/seg-0.ts":       tsPackets(30),
		"https://lecteur.test/embed/autre/seg-0.ht": bytes.Repeat([]byte("x"), 4096),
	}
	head := func(u string) ([]byte, error) {
		if b, ok := segs[u]; ok {
			return b[:min(len(b), 4096)], nil
		}
		return nil, errors.New("404")
	}
	variant := "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:4.0,\nseg-0.html\n#EXTINF:3.5,\nseg-1.html\n#EXT-X-ENDLIST\n"
	hd := strings.ReplaceAll(variant, "seg-", "https://cdn.test/hd/seg-")
	data := func(s string) string {
		return "data:application/vnd.apple.mpegurl;base64," + base64.StdEncoding.EncodeToString([]byte(s))
	}
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360\n" + data(variant) +
		"\n#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1280x720\n" + data(hd) + "\n"

	// La clé n'est pas encore là : on attend.
	r := &fakeRelay{}
	b := inlineBuilder{frame: frame, put: r.put, head: head}
	if _, err := b.build(master); err != errNeedKey {
		t.Fatal("sans clé :", err)
	}
	// Avec la clé : liste maîtresse, deux variantes, une clé servie par le relais.
	r = &fakeRelay{}
	b = inlineBuilder{frame: frame, key: key, put: r.put, head: head}
	f, err := b.build(master)
	if err != nil {
		t.Fatal(err)
	}
	if f.Q != 2 || f.H != 720 || f.Dur != 7.5 || !f.Key || len(r.items) != 4 {
		t.Fatalf("%+v, %d éléments", f, len(r.items))
	}
	m := string(r.items[f.URL])
	if strings.Contains(m, "data:") || !strings.Contains(m, "http://127.0.0.1:9/x/") {
		t.Error("maîtresse :", m)
	}
	v := string(r.items["http://127.0.0.1:9/x/1/index.m3u8"])
	want := "#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-KEY:METHOD=AES-128,URI=\"http://127.0.0.1:9/x/0/key.bin\"\n#EXTINF:4.0,\nhttps://lecteur.test/embed/seg-0.html\n"
	if !strings.Contains(v, want) || !bytes.Equal(r.items["http://127.0.0.1:9/x/0/key.bin"], key) {
		t.Error("variante :", v)
	}
	// Morceaux en clair : la liste telle quelle (adresses absolues), sans clé.
	r = &fakeRelay{}
	b = inlineBuilder{frame: frame, key: key, put: r.put, head: head}
	clear := strings.ReplaceAll(variant, "seg-", "../clair/seg-")
	clear = strings.ReplaceAll(clear, ".html", ".ts")
	if f, err = b.build(clear); err != nil || f.Key || !strings.Contains(string(r.items[f.URL]), "\nhttps://lecteur.test/clair/seg-1.ts\n") {
		t.Errorf("en clair : %+v %v %q", f, err, r.items[f.URL])
	}
	// Ni vidéo, ni vidéo une fois déchiffrée : rien.
	bad := strings.ReplaceAll(variant, "seg-0.html", "autre/seg-0.ht")
	if _, err = b.build(bad); err != errNotVideo {
		t.Error("illisible :", err)
	}
}
