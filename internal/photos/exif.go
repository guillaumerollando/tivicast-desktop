package photos

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	"io"
)

// orientation lit l'orientation EXIF d'un JPEG (1 à 8) : 1, l'image est déjà droite, ou l'on n'en sait rien.
func orientation(r io.Reader) int {
	br := bufio.NewReader(io.LimitReader(r, 1<<20)) // l'EXIF est toujours au début
	var b [4]byte
	if _, err := io.ReadFull(br, b[:2]); err != nil || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for {
		if _, err := io.ReadFull(br, b[:4]); err != nil || b[0] != 0xFF {
			return 1
		}
		marker, n := b[1], int(binary.BigEndian.Uint16(b[2:]))-2
		if marker == 0xDA || marker == 0xD9 || n < 0 { // début de l'image elle-même : pas d'EXIF
			return 1
		}
		if marker != 0xE1 {
			if _, err := br.Discard(n); err != nil {
				return 1
			}
			continue
		}
		seg := make([]byte, n)
		if _, err := io.ReadFull(br, seg); err != nil {
			return 1
		}
		if tiff, ok := bytes.CutPrefix(seg, []byte("Exif\x00\x00")); ok {
			return tiffOrientation(tiff)
		}
	}
}

// tiffOrientation cherche la balise 0x0112 dans le premier répertoire TIFF.
func tiffOrientation(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	var bo binary.ByteOrder = binary.BigEndian
	if string(b[:2]) == "II" {
		bo = binary.LittleEndian
	}
	at := int(bo.Uint32(b[4:]))
	if at < 8 || at+2 > len(b) {
		return 1
	}
	for i := range int(bo.Uint16(b[at:])) {
		e := at + 2 + 12*i
		if e+12 > len(b) {
			break
		}
		if bo.Uint16(b[e:]) == 0x0112 {
			if v := int(bo.Uint16(b[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			break
		}
	}
	return 1
}

// upright tourne ou retourne l'image comme le demande son orientation EXIF.
func upright(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 { // un quart de tour : largeur et hauteur s'échangent
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			s, d := src.PixOffset(x+src.Rect.Min.X, y+src.Rect.Min.Y), dst.PixOffset(dx, dy)
			copy(dst.Pix[d:d+4], src.Pix[s:s+4])
		}
	}
	return dst
}
