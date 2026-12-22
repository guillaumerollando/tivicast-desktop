package tv

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

func TestTelephoneQuiPrendLaTele(t *testing.T) {
	changes := 0
	m := &Manager{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), OnChange: func() { changes++ }}
	d := &dlna{location: "http://192.168.1.66:49152/desc.xml"}
	m.devices = map[string]*device{"192.168.1.66": {Device: Device{ID: "192.168.1.66", Name: "Salon", Location: d.location}, dlna: d}}
	stopped := false
	_, cancel := context.WithCancel(context.Background())
	m.now, m.cancel = &Now{TV: "192.168.1.66", Title: "Film du PC", State: Playing}, func() { stopped = true; cancel() }

	// Une autre télé : ce PC garde la sienne.
	if m.Announced("tel", "Redmi", Announce{Playing: true, Title: "France 2", TV: "Chambre", Host: "192.168.1.70"}) || m.Now().Title != "Film du PC" {
		t.Fatal("ce PC a lâché une télé que le téléphone n'a pas prise")
	}
	// La même télé, reconnue à son adresse : ce PC lâche sa vidéo, sans rien envoyer, et montre celle du téléphone comme
	// une des siennes.
	if !m.Announced("tel", "Redmi", Announce{Playing: true, Title: "France 2", State: "loading", Live: true, TV: "PHILIPS", Host: "192.168.1.66"}) || !stopped {
		t.Fatal("ce PC n'a pas lâché la télé")
	}
	n := m.Now()
	if n == nil || n.TV != "192.168.1.66" || n.From != "Redmi" || n.Title != "France 2" || n.State != Loading || !n.Live || n.Via != "DLNA" {
		t.Fatalf("lecture du téléphone mal tenue : %+v", n)
	}
	if !m.fromPhone("192.168.1.66") {
		t.Fatal("la télé n'est pas vue prise par le téléphone")
	}
	// Elle avance : même lecture, nouvel état.
	m.Announced("tel", "Redmi", Announce{Playing: true, Title: "France 2", State: "playing", Pos: 12, Live: true, TV: "PHILIPS", Host: "192.168.1.66"})
	if n = m.Now(); n.State != Playing || n.Pos != 12 {
		t.Fatalf("état du téléphone pas repris : %+v", n)
	}
	m.Announced("tel", "Redmi", Announce{})
	if m.Now() != nil {
		t.Fatal("la fin annoncée par le téléphone n'efface pas sa lecture")
	}
	if changes == 0 {
		t.Fatal("la fenêtre n'est pas prévenue")
	}
}

func TestMemeVideo(t *testing.T) {
	ours := "http://192.168.1.20:44783/v/abc/film.mkv"
	for _, c := range []struct {
		track string
		same  bool
	}{
		{"", true},
		{"pas une adresse", true},
		{ours, true},
		{"http://192.168.1.20:44783/v/abc/film.mkv;CUSTOM_HEADER=x", true},
		{"http://192.168.1.43:8080/ts/r3/stream.ts?start=0", false},
		{"http://192.168.1.20:44783/v/autre/film.mkv", false},
	} {
		if got := sameAddress(c.track, ours); got != c.same {
			t.Errorf("%q : %v, attendu %v", c.track, got, c.same)
		}
	}
}
