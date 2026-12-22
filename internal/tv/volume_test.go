package tv

import (
	"context"
	"net/http/httptest"
	"testing"
)

// La jauge de volume ne reste que si la télé règle vraiment son volume.
func TestVolumeReglable(t *testing.T) {
	for _, c := range []struct {
		name         string
		tv           *fakeTV
		first, after int // volume montré avant et après un réglage à 35
	}{
		{"règle", &fakeTV{udn: "uuid:vol-ok", volume: "20"}, 20, 35},
		{"sans effet", &fakeTV{udn: "uuid:vol-sourde", volume: "20", stuck: true}, 20, -1},
		{"refusé", &fakeTV{udn: "uuid:vol-refus", volume: "20", noVolume: true}, -1, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.tv.state = "NO_MEDIA_PRESENT"
			srv := httptest.NewServer(c.tv)
			defer srv.Close()
			m, _ := manager(t)
			m.Known(Device{ID: "tv", Name: "Salon", Location: srv.URL + "/d.xml"})
			if err := m.Play(context.Background(), "tv", Media{Key: "a", Path: "/m/x/f.mkv", Mime: "video/x-matroska"}); err != nil {
				t.Fatal(err)
			}
			until(t, "lecture", func() bool { n := m.Now(); return n != nil && n.State == Playing })
			until(t, "volume montré", func() bool { return m.Now().Volume == c.first })
			_ = m.Order(context.Background(), "volume", 35)
			until(t, "volume après réglage", func() bool { return m.Now().Volume == c.after })
			if c.after < 0 {
				// Retenu pour cette télé : une nouvelle lecture ne remontre pas la jauge.
				_ = m.Order(context.Background(), "stop", 0)
				if err := m.Play(context.Background(), "tv", Media{Key: "b", Path: "/m/x/g.mkv", Mime: "video/x-matroska"}); err != nil {
					t.Fatal(err)
				}
				until(t, "relecture", func() bool { n := m.Now(); return n != nil && n.Key == "b" && n.State == Playing })
				if v := m.Now().Volume; v != -1 {
					t.Fatal("jauge revenue :", v)
				}
			}
		})
	}
}
