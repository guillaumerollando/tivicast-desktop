package control

import "testing"

// Ce que « Coller un lien » reconnaît, comme le téléphone (Iptv.isChannelList).
func TestSniffKind(t *testing.T) {
	for _, c := range []struct{ ctype, head, want string }{
		{"", "\xef\xbb\xbf#EXTM3U\n#EXTINF:-1,France 2\nhttp://x/1.m3u8\n", "list"},
		{"", "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg.ts\n", "hls"},
		{"", "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nlow.m3u8\n", "hls"},
		{"application/vnd.apple.mpegurl", "", "hls"},
		{"text/html; charset=utf-8", "<p>", "page"},
		{"", "  <!DOCTYPE html><html>", "page"},
		{"video/mp4", "\x00\x00\x00\x20ftyp", "video"},
	} {
		if got := sniffKind(c.ctype, []byte(c.head)); got != c.want {
			t.Errorf("%q %q : %s, attendu %s", c.ctype, c.head, got, c.want)
		}
	}
}
