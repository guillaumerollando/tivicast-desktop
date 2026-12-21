package system

import (
	"slices"
	"testing"
)

func TestChaineDansUnLecteur(t *testing.T) {
	h := map[string]string{"User-Agent": "X", "Referer": "https://a.test/"}
	for name, want := range map[string][]string{
		"VLC":      {"u", ":http-user-agent=X", ":http-referrer=https://a.test/"},
		"mpv":      {"u", "--user-agent=X", "--referrer=https://a.test/"},
		"Un autre": {"u"},
	} {
		if got := streamArgs(name, "u", h); !slices.Equal(got, want) {
			t.Error(name, got)
		}
	}
	list := []Player{{"wmp", "Windows Media Player"}, {"vlc", "VLC"}, {ID: SystemPlayer}}
	for id, want := range map[string]string{"": "vlc", "wmp": "wmp", SystemPlayer: "vlc", "parti": "vlc"} {
		if p, err := streamPlayer(list, id); err != nil || p.ID != want {
			t.Error(id, p, err)
		}
	}
	if _, err := streamPlayer(list[2:], ""); err != ErrNoPlayer {
		t.Error(err)
	}
}

func TestRelaisNecessaire(t *testing.T) {
	h := map[string]string{"Referer": "https://a.test/"}
	for _, c := range []struct {
		player, address string
		headers         map[string]string
		want            bool
	}{
		{"/snap/bin/vlc --started-from-file %U", "https://a.test/x", nil, true},
		{"/snap/bin/vlc %U", "udp://239.0.0.1:1234", nil, false},
		{"/usr/bin/vlc %U", "https://a.test/x", h, false},
		{"/usr/bin/totem %U", "https://a.test/x", nil, false},
		{"/usr/bin/totem %U", "https://a.test/x", h, true},
	} {
		if needsRelay(c.player, c.address, c.headers) != c.want {
			t.Error(c)
		}
	}
}
