package tv

import "bytes"

// Une chaîne arrive en morceaux ; une télé DLNA veut un seul flux continu. Ici, on recolle : horloge continue malgré les
// coupures de publicité, et son servi à part remis avec l'image. Rien n'est réencodé.

const (
	packet  = 188
	clock   = int64(1) << 33 // l'horloge d'un flux MPEG-TS repart à zéro après ce nombre
	ownPID  = 0x1F0
	tsStart = 0x47
)

// syncTS enlève ce que certains serveurs ajoutent avant le flux.
func syncTS(b []byte) []byte {
	for i := 0; i < len(b) && i < 64<<10; i++ {
		if b[i] == tsStart && (i+packet >= len(b) || b[i+packet] == tsStart) && (i+2*packet >= len(b) || b[i+2*packet] == tsStart) {
			return b[i:]
		}
	}
	return b
}

func packets(b []byte) [][]byte {
	b = syncTS(b)
	out := make([][]byte, 0, len(b)/packet)
	for p := 0; p+packet <= len(b); {
		if b[p] != tsStart {
			p++
			continue
		}
		out = append(out, b[p:p+packet])
		p += packet
	}
	return out
}

func pid(p []byte) int { return int(p[1]&0x1F)<<8 | int(p[2]) }

func payload(p []byte) int {
	if p[3]>>4&2 != 0 {
		return 5 + int(p[4])
	}
	return 4
}

func stamp(b []byte) int64 {
	return int64(b[0]&0x0E)<<29 | int64(b[1])<<22 | int64(b[2]&0xFE)<<14 | int64(b[3])<<7 | int64(b[4])>>1
}

// pts rend l'heure d'un paquet qui commence une image ou un son, sinon -1.
func pts(p []byte) int64 {
	q := payload(p)
	if p[1]&0x40 == 0 || p[3]&0x10 == 0 || q+14 > packet || p[q] != 0 || p[q+1] != 0 || p[q+2] != 1 || p[q+7]&0x80 == 0 {
		return -1
	}
	return stamp(p[q+9:])
}

func restamp(b []byte, off int64) {
	t := ((stamp(b)+off)%clock + clock) % clock
	b[0] = b[0]&0xF1 | byte(t>>30&7)<<1
	b[1] = byte(t >> 22)
	b[2] = byte(t>>15&0x7F)<<1 | 1
	b[3] = byte(t >> 7)
	b[4] = byte(t&0x7F)<<1 | 1
}

func shift(p []byte, off int64) {
	q := 4
	if p[3]>>4&2 != 0 {
		n := int(p[4])
		if n >= 7 && p[5]&0x10 != 0 {
			b := p[6:]
			t := int64(b[0])<<25 | int64(b[1])<<17 | int64(b[2])<<9 | int64(b[3])<<1 | int64(b[4])>>7
			t = ((t+off)%clock + clock) % clock
			b[0], b[1], b[2], b[3] = byte(t>>25), byte(t>>17), byte(t>>9), byte(t>>1)
			b[4] = b[4]&0x7F | byte(t&1)<<7
		}
		q = 5 + n
	}
	if p[3]&0x10 == 0 || p[1]&0x40 == 0 || q+14 > packet || p[q] != 0 || p[q+1] != 0 || p[q+2] != 1 {
		return
	}
	if p[q+7]&0x80 != 0 {
		restamp(p[q+9:], off)
	}
	if p[q+7]&0xC0 == 0xC0 && q+19 <= packet {
		restamp(p[q+14:], off)
	}
}

// tsClock garde une seule ligne de temps à travers les coupures.
type tsClock struct{ offset, last, step int64 }

func newClock() *tsClock { return &tsClock{last: -1, step: 3600} }

// run décale un morceau (sur place) pour qu'il suive le précédent. cut : il vient après une coupure.
func (c *tsClock) run(b []byte, cut bool) {
	list := packets(b)
	if cut && c.last >= 0 {
		first := int64(-1)
		for i, p := range list {
			if t := pts(p); t >= 0 && (first < 0 || t < first) {
				first = t
			}
			if i > 400 && first >= 0 {
				break
			}
		}
		if first >= 0 {
			c.offset = c.last + c.step - first
		}
	}
	prev := int64(-1)
	for _, p := range list {
		if c.offset != 0 {
			shift(p, c.offset)
		}
		t := pts(p)
		if t < 0 {
			continue
		}
		if prev >= 0 && t > prev && t-prev < 9000 {
			c.step = (c.step*7 + t - prev) / 8
		}
		prev = t
		if t > c.last || c.last-t > clock/2 {
			c.last = t
		}
	}
}

// tsMerge réunit une image et un son servis à part.
type tsMerge struct {
	video, audio, pcr    int
	videoType, audioType byte
	count                [2]byte
}

func (m *tsMerge) run(video, audio []byte) []byte {
	if m.video == 0 {
		pcr, list := streams(video)
		for _, s := range list {
			if bytes.IndexByte([]byte{0x01, 0x02, 0x10, 0x1B, 0x24}, s.kind) >= 0 {
				m.video, m.videoType, m.pcr = s.pid, s.kind, pcr
				break
			}
		}
	}
	if m.audio == 0 {
		_, list := streams(audio)
		for _, s := range list {
			if bytes.IndexByte([]byte{0x03, 0x04, 0x0F, 0x11, 0x81, 0x87}, s.kind) >= 0 {
				m.audio, m.audioType = s.pid, s.kind
				break
			}
		}
	}
	if m.video == 0 || m.audio == 0 {
		return video
	}
	if m.pcr <= 0 || m.pcr == 0x1FFF {
		m.pcr = m.video
	}
	var v, a [][]byte
	for _, p := range packets(video) {
		if n := pid(p); n == m.video || n == m.pcr {
			v = append(v, p)
		}
	}
	for _, p := range packets(audio) {
		if pid(p) == m.audio {
			p[1], p[2] = p[1]&0xE0|byte(ownPID>>8), byte(ownPID&0xFF)
			a = append(a, p)
		}
	}
	out := make([]byte, 0, len(video)+len(audio)+2*packet)
	out = append(out, m.table(0, []byte{0, 0xB0, 0x0D, 0, 1, 0xC1, 0, 0, 0, 1, 0xF0, 0}, 0)...)
	out = append(out, m.table(0x1000, []byte{2, 0xB0, 0x17, 0, 1, 0xC1, 0, 0, 0xE0 | byte(m.pcr>>8), byte(m.pcr), 0xF0, 0,
		m.videoType, 0xE0 | byte(m.video>>8), byte(m.video), 0xF0, 0, m.audioType, 0xE0 | byte(ownPID>>8), byte(ownPID & 0xFF), 0xF0, 0}, 1)...)
	tv, ta := int64(-1), int64(-1)
	for i, j := 0, 0; i < len(v) || j < len(a); {
		if i < len(v) {
			if t := pts(v[i]); t >= 0 {
				tv = t
			}
		}
		if j < len(a) {
			if t := pts(a[j]); t >= 0 {
				ta = t
			}
		}
		if j >= len(a) || i < len(v) && tv <= ta { // celui qui est en retard passe d'abord
			out = append(out, v[i]...)
			i++
		} else {
			out = append(out, a[j]...)
			j++
		}
	}
	return out
}

func (m *tsMerge) table(id int, body []byte, n int) []byte {
	crc := ^uint32(0)
	for _, b := range body {
		crc ^= uint32(b) << 24
		for range 8 {
			if crc&(1<<31) != 0 {
				crc = crc<<1 ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	p := bytes.Repeat([]byte{0xFF}, packet)
	copy(p, []byte{tsStart, 0x40 | byte(id>>8), byte(id), 0x10 | m.count[n], 0})
	m.count[n] = (m.count[n] + 1) & 15
	copy(p[5:], append(append([]byte{}, body...), byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc)))
	return p
}

type track struct {
	kind byte
	pid  int
}

// streams lit la table d'un flux : quelle piste porte l'horloge, et la liste des pistes.
func streams(b []byte) (int, []track) {
	table := -1
	for _, p := range packets(b) {
		if p[1]&0x40 == 0 {
			continue
		}
		q := payload(p)
		if q >= packet {
			continue
		}
		q += 1 + int(p[q])
		if q+12 >= packet {
			continue
		}
		switch id := pid(p); {
		case id == 0 && table < 0:
			table = int(p[q+10]&0x1F)<<8 | int(p[q+11])
		case id == table && p[q] == 2:
			end := min(packet, q+3+(int(p[q+1]&0x0F)<<8|int(p[q+2]))-4)
			var out []track
			for e := q + 12 + (int(p[q+10]&0x0F)<<8 | int(p[q+11])); e+5 <= end; {
				out = append(out, track{p[e], int(p[e+1]&0x1F)<<8 | int(p[e+2])})
				e += 5 + (int(p[e+3]&0x0F)<<8 | int(p[e+4]))
			}
			return int(p[q+8]&0x1F)<<8 | int(p[q+9]), out
		}
	}
	return 0, nil
}
