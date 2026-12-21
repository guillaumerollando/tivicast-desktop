// Package mkv retouche au passage le début d'un MKV pour les télés qui refusent sa déclaration Dolby Vision (Philips Titan OS).
// Le fichier n'est jamais modifié.
package mkv

import (
	"bytes"
	"encoding/binary"
	"io"
	"math/bits"
)

// Head : ce qu'on lit du début d'un MKV pour trouver ses pistes (l'en-tête « Tracks » y est presque toujours).
const Head = 256 << 10

const (
	trackEntry = 0xAE
	mapping    = 0x41E4 // BlockAdditionMapping
	extraData  = 0x41ED // BlockAddIDExtraData
)

// Patch remplace des octets à une place du fichier.
type Patch struct {
	At   int64
	Data []byte
}

// Mask rend les retouches qui cachent la déclaration Dolby Vision : la télé lit alors l'image de base, en HDR10. Même longueur,
// rien d'autre ne bouge. Un film sans image de base lisible (profil 5) est laissé tel quel.
func Mask(head []byte) (out []Patch) {
	if !bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		return nil
	}
	tracks := []byte{0x16, 0x54, 0xAE, 0x6B}
	// Ces quatre octets sont aussi dans l'index du début : on continue jusqu'aux vraies pistes.
	for from := 0; len(out) == 0; from++ {
		i := bytes.Index(head[from:], tracks)
		if i < 0 {
			return nil
		}
		from += i
		size, n := number(head, from+4)
		if n == 0 {
			continue
		}
		body, end := from+4+n, len(head)
		if size >= 0 && size < int64(end-body) {
			end = body + int(size)
		}
		children(head, body, end, func(id uint32, _, a, b int) {
			if id != trackEntry {
				return
			}
			children(head, a, b, func(id uint32, at, a, b int) {
				if id == mapping && hdr10(head, a, b) {
					if v := void(b - at); v != nil {
						out = append(out, Patch{int64(at), v})
					}
				}
			})
		})
	}
	return out
}

func hdr10(b []byte, from, to int) (ok bool) {
	children(b, from, to, func(id uint32, _, a, z int) {
		if id == extraData && z-a >= 5 {
			ok = b[a+2]>>1 != 5 && b[a+4]>>4 != 0
		}
	})
	return
}

// void : un élément vide d'exactement n octets.
func void(n int) []byte {
	if n < 2 {
		return nil
	}
	v := make([]byte, n)
	v[0] = 0xEC
	if n-2 <= 126 {
		v[1] = 0x80 | byte(n-2)
	} else {
		binary.BigEndian.PutUint64(v[1:], 1<<56|uint64(n-9))
	}
	return v
}

func children(b []byte, from, to int, f func(id uint32, at, start, end int)) {
	for p := from; p < to && p < len(b); {
		n := bits.LeadingZeros8(b[p]) + 1
		if n > 4 || p+n > len(b) {
			return
		}
		id := uint32(0)
		for _, c := range b[p : p+n] {
			id = id<<8 | uint32(c)
		}
		size, k := number(b, p+n)
		start := p + n + k
		if k == 0 || size < 0 || size > int64(min(to, len(b))-start) {
			return // élément coupé
		}
		f(id, p, start, start+int(size))
		p = start + int(size)
	}
}

// number lit une taille ; -1 : inconnue. n : octets lus, 0 si illisible.
func number(b []byte, p int) (v int64, n int) {
	if p >= len(b) {
		return 0, 0
	}
	n = bits.LeadingZeros8(b[p]) + 1
	if n > 8 || p+n > len(b) {
		return 0, 0
	}
	v = int64(b[p]) & (0xFF >> n)
	for _, c := range b[p+1 : p+n] {
		v = v<<8 | int64(c)
	}
	if v == 1<<(7*n)-1 {
		return -1, n
	}
	return v, n
}

// Reader applique les retouches à ce qui est lu, où qu'on en soit dans le fichier.
type Reader struct {
	R       io.Reader
	Pos     int64
	Patches []Patch
}

func (r *Reader) Read(p []byte) (int, error) {
	n, err := r.R.Read(p)
	for _, x := range r.Patches {
		a, b := max(x.At, r.Pos), min(x.At+int64(len(x.Data)), r.Pos+int64(n))
		if a < b {
			copy(p[a-r.Pos:b-r.Pos], x.Data[a-x.At:b-x.At])
		}
	}
	r.Pos += int64(n)
	return n, err
}

// Seek marche si la source sait se déplacer.
func (r *Reader) Seek(off int64, whence int) (int64, error) {
	s, ok := r.R.(io.Seeker)
	if !ok {
		return 0, io.ErrNoProgress
	}
	at, err := s.Seek(off, whence)
	if err == nil {
		r.Pos = at
	}
	return at, err
}

// For prépare la lecture d'un fichier pour une télé. La source est remise au début.
func For(f io.ReadSeeker) (io.ReadSeeker, error) {
	head, err := io.ReadAll(io.LimitReader(f, Head))
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if p := Mask(head); p != nil {
		return &Reader{R: f, Patches: p}, nil
	}
	return f, nil
}
