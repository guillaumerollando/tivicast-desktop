// Package mp4sub ajoute une piste de sous-titres (tx3g, le format texte standard du MP4) à un MP4 sans le recopier, comme
// Mp4Subtitler.kt du téléphone : l'index (« moov ») est lu une seule fois, réécrit avec une piste de plus et des repères
// décalés, et le fichier envoyé à la télé est « virtuel » : des morceaux de l'original et des morceaux en mémoire. Aucune
// image n'est décodée ni réencodée. Pour les télés DLNA qui ignorent les sous-titres séparés.
//
// Seulement les MP4 « classiques » (index au début ou à la fin) ; les MP4 fragmentés sont refusés.
package mp4sub

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
	"strings"
)

// Cue : une réplique, en millisecondes.
type Cue struct {
	Start, End int64
	Text       string
}

// Segment : Mem (octets en mémoire), sinon Length octets de l'original à partir de From.
type Segment struct {
	From, Length int64
	Mem          []byte
}

// Plan : le fichier virtuel.
type Plan struct {
	Segments []Segment
	Size     int64
}

type box struct {
	typ         string
	start, size int64
	header      int64
}

// File : un MP4 dont l'index a été lu.
type File struct {
	size      int64
	moov      box
	moovBytes []byte
	mdatStart int64
}

var ErrNotPlain = errors.New("MP4 non pris en charge (fragmenté, ou sans index)")

func u32(b []byte, p int) int64 { return int64(binary.BigEndian.Uint32(b[p:])) }
func u64(b []byte, p int) int64 { return int64(binary.BigEndian.Uint64(b[p:])) }

// Open lit les boîtes de premier niveau et l'index.
func Open(r io.ReaderAt, size int64) (*File, error) {
	var boxes []box
	h := make([]byte, 16)
	for pos := int64(0); pos+8 <= size && len(boxes) <= 64; {
		n, err := r.ReadAt(h, pos)
		if n < 8 && err != nil {
			return nil, err
		}
		sz, header := u32(h, 0), int64(8)
		switch sz {
		case 1:
			if n < 16 {
				return nil, ErrNotPlain
			}
			sz, header = u64(h, 8), 16
		case 0:
			sz = size - pos
		}
		if sz < header {
			return nil, ErrNotPlain
		}
		boxes = append(boxes, box{string(h[4:8]), pos, sz, header})
		pos += sz
	}
	f := &File{size: size, mdatStart: -1}
	found := false
	for _, b := range boxes {
		switch b.typ {
		case "moov":
			f.moov, found = b, true
		case "moof":
			return nil, ErrNotPlain
		case "mdat":
			if f.mdatStart < 0 {
				f.mdatStart = b.start
			}
		}
	}
	if !found || f.mdatStart < 0 || f.moov.size > 64<<20 {
		return nil, ErrNotPlain
	}
	f.moovBytes = make([]byte, f.moov.size)
	if _, err := r.ReadAt(f.moovBytes, f.moov.start); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return f, nil
}

// Build rend le fichier virtuel avec ces répliques (lang : code à trois lettres, « fra »).
func (f *File) Build(cues []Cue, lang string) (plan *Plan, err error) {
	defer func() { // un index mal formé ne doit pas faire tomber le programme
		if r := recover(); r != nil {
			plan, err = nil, ErrNotPlain
		}
	}()
	cues = clean(cues)
	probe, err := f.rewrite(0, 0, cues, lang)
	if err != nil {
		return nil, err
	}
	delta := int64(0)
	if f.moov.start < f.mdatStart {
		delta = int64(len(probe)) - f.moov.size
	}
	tail := f.moov.start + f.moov.size
	subOffset := f.moov.start + int64(len(probe)) + (f.size - tail)
	moov, err := f.rewrite(delta, subOffset, cues, lang)
	if err != nil || len(moov) != len(probe) {
		return nil, ErrNotPlain
	}
	p := &Plan{}
	add := func(s Segment) {
		if s.Mem != nil {
			s.Length = int64(len(s.Mem))
		}
		p.Segments = append(p.Segments, s)
		p.Size += s.Length
	}
	if f.moov.start > 0 {
		add(Segment{From: 0, Length: f.moov.start})
	}
	add(Segment{Mem: moov})
	if f.size > tail {
		add(Segment{From: tail, Length: f.size - tail})
	}
	add(Segment{Mem: samples(cues)})
	return p, nil
}

var tags = regexp.MustCompile(`<[^>]+>|\{[^}]*\}`)

// clean : sans balises, sans répliques vides, dans l'ordre.
func clean(in []Cue) []Cue {
	out := make([]Cue, 0, len(in))
	for _, c := range in {
		c.Text = strings.TrimSpace(tags.ReplaceAllString(strings.ReplaceAll(c.Text, "\r", ""), ""))
		if c.Text != "" && c.End > c.Start && c.Start >= 0 {
			out = append(out, c)
		}
	}
	for i := 1; i < len(out); i++ { // déjà presque toujours triées
		for j := i; j > 0 && out[j].Start < out[j-1].Start; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// ---------------------------------------------------------------- réécriture de l'index

type info struct {
	timescale, duration, nextTrack, width, height int64
}

var containers = map[string]bool{"trak": true, "mdia": true, "minf": true, "stbl": true, "edts": true, "dinf": true}

// children appelle f pour chaque boîte fille de b[s:e] : type, début, fin.
func children(b []byte, s, e int, f func(t string, cs, ce int) error) error {
	for p := s; p+8 <= e; {
		size, h := u32(b, p), 8
		if size == 1 && p+16 <= e {
			size, h = u64(b, p+8), 16
		}
		if size == 0 {
			size = int64(e - p)
		}
		if size < int64(h) || int64(p)+size > int64(e) {
			return nil
		}
		if err := f(string(b[p+4:p+8]), p, p+int(size)); err != nil {
			return err
		}
		p += int(size)
	}
	return nil
}

func hdr(b []byte, s int) int {
	if u32(b, s) == 1 {
		return 16
	}
	return 8
}

func (f *File) rewrite(delta, subOffset int64, cues []Cue, lang string) ([]byte, error) {
	b := f.moovBytes
	in := info{timescale: 1000, nextTrack: 1}
	scan(b, int(f.moov.header), len(b), &in)
	var out bytes.Buffer
	err := children(b, int(f.moov.header), len(b), func(t string, s, e int) error {
		switch t {
		case "mvhd":
			out.Write(patchMvhd(b[s:e], in.nextTrack+1))
		case "trak":
			x, err := container(b, s, e, delta)
			if err != nil {
				return err
			}
			out.Write(x)
		case "mvex":
			return ErrNotPlain
		default:
			out.Write(b[s:e])
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Write(textTrak(in, cues, lang, subOffset))
	return mkbox("moov", out.Bytes()), nil
}

// container recopie une boîte et ses enfants ; les tables d'emplacements (stco/co64) sont décalées et passées en 64 bits.
func container(b []byte, s, e int, delta int64) ([]byte, error) {
	t := string(b[s+4 : s+8])
	var out bytes.Buffer
	err := children(b, s+hdr(b, s), e, func(ct string, cs, ce int) error {
		switch {
		case ct == "stco":
			out.Write(offsets(b, cs, 4, delta))
		case ct == "co64":
			out.Write(offsets(b, cs, 8, delta))
		case containers[ct]:
			x, err := container(b, cs, ce, delta)
			if err != nil {
				return err
			}
			out.Write(x)
		default:
			out.Write(b[cs:ce])
		}
		return nil
	})
	return mkbox(t, out.Bytes()), err
}

// offsets : une table stco (4 octets par entrée) ou co64 (8), rendue en co64 décalée de delta.
func offsets(b []byte, s, width int, delta int64) []byte {
	n := int(u32(b, s+12))
	w := new(bytes.Buffer)
	put32(w, 0)
	put32(w, int64(n))
	for i := range n {
		v := int64(0)
		if width == 4 {
			v = u32(b, s+16+i*4)
		} else {
			v = u64(b, s+16+i*8)
		}
		put64(w, v+delta)
	}
	return mkbox("co64", w.Bytes())
}

func nextTrackAt(version byte) int {
	if version == 1 {
		return 4 + 28 + 4 + 2 + 10 + 36 + 24
	}
	return 4 + 16 + 4 + 2 + 10 + 36 + 24
}

func patchMvhd(mvhd []byte, next int64) []byte {
	out := bytes.Clone(mvhd)
	p := 8 + nextTrackAt(mvhd[8])
	binary.BigEndian.PutUint32(out[p:], uint32(next))
	return out
}

// scan relève l'échelle de temps, la durée, le prochain numéro de piste et la taille de l'image.
func scan(b []byte, s, e int, in *info) {
	_ = children(b, s, e, func(t string, cs, ce int) error {
		h := hdr(b, cs)
		switch {
		case t == "mvhd":
			v := b[cs+h]
			p := cs + h + 4
			if v == 1 {
				in.timescale, in.duration = u32(b, p+16), u64(b, p+20)
			} else {
				in.timescale, in.duration = u32(b, p+8), u32(b, p+12)
			}
			in.nextTrack = u32(b, cs+h+nextTrackAt(v))
		case t == "tkhd":
			w, ht := u32(b, ce-8)>>16, u32(b, ce-4)>>16
			if w > in.width {
				in.width, in.height = w, ht
			}
		case containers[t]:
			scan(b, cs+h, ce, in)
		}
		return nil
	})
}

// ---------------------------------------------------------------- piste de sous-titres

func textTrak(in info, cues []Cue, lang string, chunk int64) []byte {
	durMs := in.duration * 1000 / max(1, in.timescale)
	for _, c := range cues {
		durMs = max(durMs, c.End)
	}
	movieDur := durMs * in.timescale / 1000

	w := new(bytes.Buffer)
	for _, v := range []int64{0, 0, in.nextTrack, 0, movieDur} {
		put32(w, v)
	}
	put64(w, 0)
	put16(w, 0)
	put16(w, 0)
	put16(w, 0)
	put16(w, 0)
	for _, m := range []int64{0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000} {
		put32(w, m)
	}
	put32(w, in.width<<16)
	put32(w, in.height<<16)
	tkhd := fullbox("tkhd", 0, 3, w.Bytes())

	w = new(bytes.Buffer)
	put32(w, 0)
	put32(w, 0)
	put32(w, 1000)
	put32(w, durMs)
	put16(w, packLang(lang))
	put16(w, 0)
	mdhd := fullbox("mdhd", 0, 0, w.Bytes())

	w = new(bytes.Buffer)
	put32(w, 0)
	w.WriteString("sbtl")
	put32(w, 0)
	put32(w, 0)
	put32(w, 0)
	w.WriteString("SubtitleHandler\x00")
	hdlr := fullbox("hdlr", 0, 0, w.Bytes())

	w = new(bytes.Buffer)
	put32(w, 1)
	w.Write(fullbox("url ", 0, 1, nil))
	dinf := mkbox("dinf", fullbox("dref", 0, 0, w.Bytes()))

	// Échantillons : un « vide » pour chaque silence, un par réplique.
	var sizes []int64
	var durations []int64
	t := int64(0)
	for _, c := range cues {
		if c.Start > t {
			sizes, durations = append(sizes, 2), append(durations, c.Start-t)
		}
		sizes = append(sizes, int64(2+len(c.Text)))
		durations = append(durations, max(1, c.End-max(c.Start, t)))
		t = max(t, c.End)
	}
	if len(sizes) == 0 {
		sizes, durations = []int64{2}, []int64{max(1, durMs)}
	}

	w = new(bytes.Buffer)
	w.Write(make([]byte, 6))
	put16(w, 1)
	put32(w, 0)
	w.WriteByte(1)
	w.WriteByte(0xFF)
	put32(w, 0)
	put64(w, 0)
	put16(w, 0)
	put16(w, 0)
	put16(w, 1)
	w.WriteByte(0)
	w.WriteByte(18)
	put32(w, 0xFFFFFFFF)
	ft := new(bytes.Buffer)
	put16(ft, 1)
	put16(ft, 1)
	ft.WriteByte(byte(len("Sans-Serif")))
	ft.WriteString("Sans-Serif")
	w.Write(mkbox("ftab", ft.Bytes()))
	tx3g := mkbox("tx3g", w.Bytes())

	w = new(bytes.Buffer)
	put32(w, 1)
	w.Write(tx3g)
	stsd := fullbox("stsd", 0, 0, w.Bytes())

	type run struct{ n, d int64 }
	var runs []run
	for _, d := range durations {
		if len(runs) > 0 && runs[len(runs)-1].d == d {
			runs[len(runs)-1].n++
		} else {
			runs = append(runs, run{1, d})
		}
	}
	w = new(bytes.Buffer)
	put32(w, int64(len(runs)))
	for _, r := range runs {
		put32(w, r.n)
		put32(w, r.d)
	}
	stts := fullbox("stts", 0, 0, w.Bytes())

	w = new(bytes.Buffer)
	put32(w, 1)
	put32(w, 1)
	put32(w, int64(len(sizes)))
	put32(w, 1)
	stsc := fullbox("stsc", 0, 0, w.Bytes())

	w = new(bytes.Buffer)
	put32(w, 0)
	put32(w, int64(len(sizes)))
	for _, s := range sizes {
		put32(w, s)
	}
	stsz := fullbox("stsz", 0, 0, w.Bytes())

	w = new(bytes.Buffer)
	put32(w, 1)
	put64(w, chunk)
	co64 := fullbox("co64", 0, 0, w.Bytes())

	stbl := mkbox("stbl", join(stsd, stts, stsc, stsz, co64))
	minf := mkbox("minf", join(fullbox("nmhd", 0, 0, nil), dinf, stbl))
	mdia := mkbox("mdia", join(mdhd, hdlr, minf))
	return mkbox("trak", join(tkhd, mdia))
}

// samples : le texte des répliques, dans l'ordre de la table ci-dessus.
func samples(cues []Cue) []byte {
	w := new(bytes.Buffer)
	t := int64(0)
	for _, c := range cues {
		if c.Start > t {
			put16(w, 0)
		}
		put16(w, int64(len(c.Text)))
		w.WriteString(c.Text)
		t = max(t, c.End)
	}
	if len(cues) == 0 {
		put16(w, 0)
	}
	return w.Bytes()
}

func packLang(l string) int64 {
	l = strings.ToLower(l)
	ok := len(l) == 3
	for i := 0; ok && i < 3; i++ {
		ok = l[i] >= 'a' && l[i] <= 'z'
	}
	if !ok {
		l = "und"
	}
	return int64(l[0]-'a'+1)<<10 | int64(l[1]-'a'+1)<<5 | int64(l[2]-'a'+1)
}

// ---------------------------------------------------------------- outils

func join(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func mkbox(t string, payload []byte) []byte {
	w := new(bytes.Buffer)
	put32(w, int64(8+len(payload)))
	w.WriteString(t)
	w.Write(payload)
	return w.Bytes()
}

func fullbox(t string, version, flags int64, payload []byte) []byte {
	w := new(bytes.Buffer)
	put32(w, version<<24|flags)
	w.Write(payload)
	return mkbox(t, w.Bytes())
}

func put16(w *bytes.Buffer, v int64) { w.Write(binary.BigEndian.AppendUint16(nil, uint16(v))) }
func put32(w *bytes.Buffer, v int64) { w.Write(binary.BigEndian.AppendUint32(nil, uint32(v))) }
func put64(w *bytes.Buffer, v int64) { w.Write(binary.BigEndian.AppendUint64(nil, uint64(v))) }

// Reader : le fichier virtuel, lu comme un fichier (pour http.ServeContent). src lit l'original ; il est lu par blocs de
// 2 Mo, pour qu'une vidéo d'Internet ou d'un disque réseau ne soit pas demandée par petits morceaux.
func (p *Plan) Reader(src io.ReaderAt) io.ReadSeeker {
	return io.NewSectionReader(&planReader{p: p, src: src}, 0, p.Size)
}

var block int64 = 2 << 20 // variable pour les essais

type planReader struct {
	p   *Plan
	src io.ReaderAt
	at  int64 // début du bloc gardé
	buf []byte
}

// original lit l'original à off, par le bloc gardé.
func (r *planReader) original(b []byte, off int64) (int, error) {
	if r.buf == nil || off < r.at || off >= r.at+int64(len(r.buf)) {
		start := off - off%block
		r.buf = r.buf[:cap(r.buf)]
		if r.buf == nil {
			r.buf = make([]byte, block)
		}
		n, err := r.src.ReadAt(r.buf, start)
		r.at, r.buf = start, r.buf[:n]
		if off >= start+int64(n) {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
	}
	return copy(b, r.buf[off-r.at:]), nil
}

func (r *planReader) ReadAt(b []byte, off int64) (int, error) {
	n := 0
	pos := int64(0)
	for _, s := range r.p.Segments {
		end := pos + s.Length
		for len(b) > 0 && off >= pos && off < end {
			in := off - pos
			k := int(min(int64(len(b)), s.Length-in))
			if s.Mem != nil {
				copy(b[:k], s.Mem[in:in+int64(k)])
			} else {
				var err error
				if k, err = r.original(b[:k], s.From+in); err != nil {
					return n, err
				}
			}
			n, off, b = n+k, off+int64(k), b[k:]
		}
		pos = end
	}
	if len(b) > 0 {
		return n, io.EOF
	}
	return n, nil
}
