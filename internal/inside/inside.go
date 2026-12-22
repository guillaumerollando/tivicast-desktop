// Package inside lit ce qu'un fichier vidéo contient déjà, sans le décoder : ses voix (pistes son), les langues de ses
// sous-titres et ses chapitres. Mêmes lectures que l'appli mobile (MediaProbe.kt, MkvProbe.kt, Voices.kt) : le début d'un
// MKV ou d'un TS, l'index (« moov ») d'un MP4.
package inside

import (
	"bytes"
	"encoding/binary"
	"io"
	"path"
	"sort"
	"strings"
	"unicode/utf8"
)

// Voice est une piste son : son nom écrit dans le fichier (« French VFQ »), sa langue (« fre », « en »), par défaut.
type Voice struct {
	Label   string `json:"label,omitempty"`
	Lang    string `json:"lang,omitempty"`
	Default bool   `json:"default,omitempty"`
}

// Chapter est un chapitre : début et fin en secondes (fin 0 : inconnue), et son nom.
type Chapter struct {
	Start float64
	End   float64
	Name  string
}

// Found est ce qu'on a trouvé.
type Found struct {
	Voices   []Voice
	Subs     []string // langues des sous-titres déjà dans la vidéo (MKV)
	Chapters []Chapter
}

// HeadMax : ce qu'on lit du début d'un MKV ou d'un TS (comme le téléphone, Probe.HEAD_MAX).
const HeadMax = 2 << 20

// Probe lit un fichier de taille size. name et mime disent de quel format il est.
func Probe(r io.ReaderAt, size int64, name, mime string) Found {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	switch {
	case ext == "mkv" || ext == "webm" || ext == "mka" || strings.Contains(mime, "matroska") || strings.Contains(mime, "webm"):
		head := read(r, 0, min(size, HeadMax))
		return Found{Voices: mkvVoices(head), Subs: mkvSubs(head), Chapters: mkvChapters(head)}
	case ext == "mp4" || ext == "m4v" || ext == "mov" || strings.Contains(mime, "mp4") || strings.Contains(mime, "quicktime"):
		return Found{Voices: mp4Voices(r, size)}
	case ext == "ts" || ext == "m2t" || ext == "mts" || strings.Contains(mime, "mp2t") || mime == "video/mpeg":
		return Found{Voices: tsVoices(read(r, 0, min(size, HeadMax)))}
	}
	return Found{}
}

func read(r io.ReaderAt, off, n int64) []byte {
	if n <= 0 {
		return nil
	}
	b := make([]byte, n)
	k, _ := r.ReadAt(b, off)
	return b[:k]
}

// ------------------------------------------------------------------ MKV (EBML)

var (
	tracksID   = []byte{0x16, 0x54, 0xAE, 0x6B}
	chaptersID = []byte{0x10, 0x43, 0xA7, 0x70}
)

const (
	trackEntry   = 0xAE
	trackType    = 0x83
	trackNumber  = 0xD7
	trackName    = 0x536E
	language     = 0x22B59C
	languageBCP  = 0x22B59D
	flagDefault  = 0x88
	typeAudio    = 2
	typeSubtitle = 0x11
)

func matroska(b []byte) bool { return bytes.HasPrefix(b, []byte{0x1A, 0x45, 0xDF, 0xA3}) }

// id lit un identifiant EBML (marqueur de longueur gardé) et sa longueur.
func id(b []byte, p int) (uint64, int) {
	if p >= len(b) || b[p] == 0 {
		return 0, 0
	}
	n := 1
	for m := byte(0x80); b[p]&m == 0; m >>= 1 {
		n++
	}
	if n > 4 || p+n > len(b) {
		return 0, 0
	}
	var v uint64
	for i := range n {
		v = v<<8 | uint64(b[p+i])
	}
	return v, n
}

// size lit une taille EBML ; -1 : inconnue. n = 0 : illisible.
func size(b []byte, p int) (int64, int) {
	if p >= len(b) || b[p] == 0 {
		return 0, 0
	}
	n := 1
	for m := byte(0x80); b[p]&m == 0; m >>= 1 {
		n++
	}
	if n > 8 || p+n > len(b) {
		return 0, 0
	}
	v := uint64(b[p] & (0xFF >> n))
	for i := 1; i < n; i++ {
		v = v<<8 | uint64(b[p+i])
	}
	if v == 1<<(7*n)-1 {
		return -1, n
	}
	return int64(v), n
}

// children appelle f pour chaque enfant d'un élément (identifiant, début et fin de son contenu). S'arrête à un élément coupé.
func children(b []byte, from, to int, f func(id uint64, start, end int)) {
	for p := from; p < to; {
		i, n := id(b, p)
		if n == 0 {
			return
		}
		s, m := size(b, p+n)
		if m == 0 || s < 0 {
			return
		}
		start := p + n + m
		if int64(to-start) < s {
			return
		}
		end := start + int(s)
		f(i, start, end)
		p = end
	}
}

func num(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

func text(b []byte) string {
	s := strings.TrimRight(string(b), "\x00")
	if !utf8.ValidString(s) {
		return ""
	}
	return strings.TrimSpace(s)
}

// element trouve le premier élément [mark] qui contient vraiment quelque chose (l'identifiant apparaît aussi dans l'index
// du début) et rend sa plage ; ok faux si aucun.
func element(b []byte, mark []byte, from int, good func(start, end int) bool) {
	for {
		k := bytes.Index(b[from:], mark)
		if k < 0 {
			return
		}
		at := from + k
		if s, n := size(b, at+4); n > 0 {
			start, end := at+4+n, len(b)
			if s >= 0 && int64(len(b)-start) > s {
				end = start + int(s)
			}
			if good(start, end) {
				return
			}
		}
		from = at + 1
	}
}

type mkvTrack struct {
	kind, number uint64
	name, lang   string
	def          bool
}

func mkvTracks(b []byte) []mkvTrack {
	if !matroska(b) {
		return nil
	}
	var out []mkvTrack
	element(b, tracksID, 0, func(start, end int) bool {
		entries := 0
		children(b, start, end, func(i uint64, s, e int) {
			if i != trackEntry {
				return
			}
			entries++
			t := mkvTrack{lang: "eng", def: true} // valeurs par défaut de Matroska
			children(b, s, e, func(c uint64, cs, ce int) {
				switch c {
				case trackType:
					t.kind = num(b[cs:ce])
				case trackNumber:
					t.number = num(b[cs:ce])
				case trackName:
					t.name = text(b[cs:ce])
				case language, languageBCP:
					t.lang = text(b[cs:ce])
				case flagDefault:
					t.def = num(b[cs:ce]) != 0
				}
			})
			out = append(out, t)
		})
		return entries > 0
	})
	return out
}

func mkvVoices(b []byte) []Voice {
	var out []Voice
	for _, t := range mkvTracks(b) {
		if t.kind == typeAudio {
			out = append(out, Voice{Label: t.name, Lang: t.lang, Default: t.def})
		}
	}
	return out
}

func mkvSubs(b []byte) []string {
	var out []string
	for _, t := range mkvTracks(b) {
		if t.kind == typeSubtitle {
			out = append(out, t.lang)
		}
	}
	return out
}

// mkvChapters : les chapitres de la première édition (« Opening », « Ending »…), s'ils sont dans le début du fichier.
func mkvChapters(b []byte) []Chapter {
	if !matroska(b) {
		return nil
	}
	var out []Chapter
	element(b, chaptersID, 0, func(start, end int) bool {
		children(b, start, end, func(i uint64, s, e int) {
			if i != 0x45B9 || len(out) > 0 { // EditionEntry : la première seulement
				return
			}
			children(b, s, e, func(c uint64, as, ae int) {
				if c != 0xB6 { // ChapterAtom
					return
				}
				var from, to int64 = -1, -1
				name := ""
				children(b, as, ae, func(k uint64, ks, ke int) {
					switch k {
					case 0x91:
						from = int64(num(b[ks:ke]))
					case 0x92:
						to = int64(num(b[ks:ke]))
					case 0x80: // ChapterDisplay
						children(b, ks, ke, func(d uint64, ds, de int) {
							if d == 0x85 && name == "" {
								name = text(b[ds:de])
							}
						})
					}
				})
				if from >= 0 {
					ch := Chapter{Start: float64(from) / 1e9, Name: name}
					if to > from {
						ch.End = float64(to) / 1e9
					}
					out = append(out, ch)
				}
			})
		})
		return len(out) > 0
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// ------------------------------------------------------------------ MP4 / MOV

// box est une boîte MP4 : type, début du contenu, fin.
type box struct {
	kind       string
	start, end int
}

func boxes(b []byte, from, to int, f func(box)) {
	for p := from; p+8 <= to; {
		n := int64(binary.BigEndian.Uint32(b[p:]))
		head := 8
		if n == 1 && p+16 <= to {
			n, head = int64(binary.BigEndian.Uint64(b[p+8:])), 16
		} else if n == 0 {
			n = int64(to - p)
		}
		if n < int64(head) || int64(to-p) < n {
			return
		}
		f(box{string(b[p+4 : p+8]), p + head, p + int(n)})
		p += int(n)
	}
}

func mp4Voices(r io.ReaderAt, total int64) []Voice {
	var moov []byte
	for p, guard := int64(0), 0; p+8 <= total && guard < 64; guard++ {
		h := read(r, p, 16)
		if len(h) < 8 {
			return nil
		}
		n, head := int64(binary.BigEndian.Uint32(h)), int64(8)
		if n == 1 && len(h) >= 16 {
			n, head = int64(binary.BigEndian.Uint64(h[8:])), 16
		} else if n == 0 {
			n = total - p
		}
		if n < head {
			return nil
		}
		if string(h[4:8]) == "moov" {
			if n > 64<<20 {
				return nil
			}
			moov = read(r, p, n)
			break
		}
		p += n
	}
	if len(moov) < 8 {
		return nil
	}
	var out []Voice
	boxes(moov, 8, len(moov), func(t box) {
		if t.kind != "trak" {
			return
		}
		handler, lang, label := "", "", ""
		boxes(moov, t.start, t.end, func(m box) {
			if m.kind != "mdia" {
				return
			}
			boxes(moov, m.start, m.end, func(x box) {
				switch x.kind {
				case "hdlr":
					if x.end-x.start >= 24 {
						handler = string(moov[x.start+8 : x.start+12])
						label = strings.Trim(text(moov[x.start+24:x.end]), "\x00 ")
					}
				case "mdhd":
					if x.start >= x.end {
						return
					}
					lp := x.start + 4 + 16
					if moov[x.start] == 1 {
						lp = x.start + 4 + 28
					}
					if lp+2 <= x.end {
						c := int(moov[lp])<<8 | int(moov[lp+1])
						s := string([]byte{byte(c>>10&31 + 0x60), byte(c>>5&31 + 0x60), byte(c&31 + 0x60)})
						if strings.Trim(s, "abcdefghijklmnopqrstuvwxyz") == "" {
							lang = s
						}
					}
				}
			})
		})
		if handler == "soun" {
			if strings.HasSuffix(strings.ToLower(label), "handler") {
				label = ""
			}
			out = append(out, Voice{Label: label, Lang: lang, Default: len(out) == 0})
		}
	})
	return out
}

// ------------------------------------------------------------------ MPEG-TS

var tsAudio = map[byte]bool{0x03: true, 0x04: true, 0x0F: true, 0x11: true, 0x81: true, 0x87: true}

func tsVoices(b []byte) []Voice {
	if len(b) < 188*4 || b[0] != 0x47 {
		return nil
	}
	pmt := -1
	for p := 0; p+188 <= len(b); p += 188 {
		if b[p] != 0x47 {
			return nil
		}
		pid := int(b[p+1]&0x1F)<<8 | int(b[p+2])
		o, sl, ok := section(b, p)
		if !ok {
			continue
		}
		if pid == 0 && pmt < 0 {
			for q := o + 8; q+4 <= o+3+sl-4; q += 4 {
				if prog := int(b[q])<<8 | int(b[q+1]); prog != 0 {
					pmt = int(b[q+2]&0x1F)<<8 | int(b[q+3])
					break
				}
			}
		} else if pmt >= 0 && pid == pmt {
			return streams(b, o, sl)
		}
	}
	return nil
}

// section : début (table_id) et longueur d'une section qui commence et finit dans ce paquet.
func section(b []byte, p int) (int, int, bool) {
	if b[p+1]&0x40 == 0 {
		return 0, 0, false
	}
	o := p + 4
	if b[p+3]&0x20 != 0 {
		o += 1 + int(b[o])
	}
	if o >= p+188 {
		return 0, 0, false
	}
	o += 1 + int(b[o])
	if o+3 > p+188 {
		return 0, 0, false
	}
	sl := int(b[o+1]&0x0F)<<8 | int(b[o+2])
	if o+3+sl > p+188 || sl < 13 {
		return 0, 0, false
	}
	return o, sl, true
}

func streams(b []byte, o, sl int) []Voice {
	pil := int(b[o+10]&0x0F)<<8 | int(b[o+11])
	end := o + 3 + sl - 4
	var out []Voice
	for q := o + 12 + pil; q+5 <= end; {
		kind := b[q]
		il := int(b[q+3]&0x0F)<<8 | int(b[q+4])
		lang, ac3 := "", false
		for k := q + 5; k+2 <= q+5+il && k+2 <= end; k += 2 + int(b[k+1]) {
			tag, l := b[k], int(b[k+1])
			if tag == 0x0A && l >= 3 && k+5 <= end {
				lang = strings.TrimRight(string(b[k+2:k+5]), "\x00 ")
			}
			if tag == 0x6A || tag == 0x7A || tag == 0x81 {
				ac3 = true
			}
		}
		if tsAudio[kind] || kind == 0x06 && ac3 {
			out = append(out, Voice{Lang: lang, Default: len(out) == 0})
		}
		q += 5 + il
	}
	return out
}
