package channels

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

func TestChaines(t *testing.T) {
	asked := 0
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path == "/page" {
			_, _ = w.Write([]byte("<html>non</html>"))
			return
		}
		_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	}))
	defer web.Close()
	dir := filepath.Join(t.TempDir(), "chaines")
	a, b := config.Device{ID: "tel-a"}, config.Device{ID: "tel_b"}
	both := []config.Device{a, b}
	s := Open(dir, both)
	err := s.Put(a.ID, List{Hash: "1", Channels: []Channel{
		{Name: "Une", URL: "https://x.test/1.m3u8", Logo: web.URL + "/logo", Headers: map[string]string{"user-agent": "X", "Cookie": "non"}},
		{Name: "Deux", URL: "https://x.test/2.m3u8", Logo: web.URL + "/page", Fav: true},
		{Name: "Fichier", URL: "file:///etc/passwd"}, {Name: "Option", URL: "--intf=http"}, {Name: "", URL: "https://x.test/3"},
	}}, both)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(b.ID, List{Hash: "2", Channels: []Channel{{Name: "Une", URL: "https://x.test/1.m3u8", Fav: true}, {Name: "Trois", URL: "udp://@239.0.0.1:1234"}}}, both); err != nil {
		t.Fatal(err)
	}
	if s.Put("../x", List{}, both) == nil {
		t.Error("nom de fichier dangereux accepté")
	}
	all := s.All()
	if len(all) != 3 || !all[0].Fav || !all[1].Fav || all[2].Name != "Trois" || len(all[0].Headers) != 1 {
		t.Fatalf("%+v", all)
	}
	for range 2 {
		if f, err := s.Logo(t.Context(), all[0].ID()); err != nil {
			t.Error(err)
		} else if _, err := os.Stat(f); err != nil {
			t.Error(err)
		}
		if _, err := s.Logo(t.Context(), all[1].ID()); err == nil {
			t.Error("une page n'est pas un logo")
		}
	}
	if asked != 2 {
		t.Error("logos redemandés :", asked)
	}
	// Relu au lancement suivant ; un téléphone retiré emporte ses chaînes.
	if s = Open(dir, both); s.Hash(a.ID) != "1" || len(s.All()) != 3 {
		t.Error("listes perdues")
	}
	s.Remove([]config.Device{b})
	if n, _ := s.State(); n != 2 || s.Hash(a.ID) != "" {
		t.Error(n)
	}
	if _, err := os.Stat(filepath.Join(dir, "tel-a.json")); err == nil {
		t.Error("liste encore sur le disque")
	}
}

// Choix faits sur ce PC : repris tout de suite, puis laissés au téléphone dès qu'il les a repris.
func TestChoix(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "chaines")
	a := config.Device{ID: "tel-a"}
	devs := []config.Device{a}
	s := Open(dir, devs)
	one, two := Channel{Name: "Une", URL: "https://x.test/1.m3u8", TvgID: "Une.fr", Country: "FR", Label: "  "}, Channel{Name: "Deux", URL: "https://x.test/2.m3u8"}
	put := func(l List) {
		t.Helper()
		if err := s.Put(a.ID, l, devs); err != nil {
			t.Fatal(err)
		}
	}
	put(List{Hash: "1", Channels: []Channel{one, two}, Hidden: []Channel{{Name: "Trois", URL: "https://x.test/3.m3u8"}},
		Guides: []Guide{{URL: "https://guide.test/g.xml"}, {URL: "file:///etc/passwd"}}})
	find := func(u string) Channel {
		for _, c := range s.All() {
			if c.URL == u {
				return c
			}
		}
		t.Fatalf("%s absente", u)
		return Channel{}
	}
	if c := find(one.URL); c.TvgID != "Une.fr" || c.Country != "fr" || c.Label != "" {
		t.Errorf("%+v", c)
	}
	if !find("https://x.test/3.m3u8").Hidden || len(s.Guides()) != 1 {
		t.Error("masquée du téléphone ou guides", s.Guides())
	}
	id1, id3 := one.ID(), Channel{URL: "https://x.test/3.m3u8"}.ID()
	s.SetFav(id1, true, devs)
	s.SetHidden(two.ID(), true, devs)
	s.SetHidden(id3, false, devs) // réaffichée ici, encore masquée sur le téléphone
	s.Rename(id1, "La une", devs)
	if c := find(one.URL); !c.Fav || c.Label != "La une" || !find(two.URL).Hidden || find("https://x.test/3.m3u8").Hidden {
		t.Fatalf("%+v", s.All())
	}
	if s.All()[0].URL != one.URL {
		t.Error("favorite pas en tête")
	}
	// Relu au lancement suivant.
	s = Open(dir, devs)
	if !find(one.URL).Fav || !find(two.URL).Hidden {
		t.Fatal("choix perdus")
	}
	// Le téléphone a repris les choix : ils lui reviennent. Puis il retire le favori et réaffiche la chaîne.
	one.Fav, one.Label = true, "La une"
	put(List{Hash: "2", Channels: []Channel{one}, Hidden: []Channel{two}})
	if len(s.mine.Fav)+len(s.mine.Hidden)+len(s.mine.Labels)+len(s.mine.Shown) != 0 {
		t.Errorf("%+v", s.mine)
	}
	one.Fav = false
	put(List{Hash: "3", Channels: []Channel{one, two}})
	if find(one.URL).Fav || find(two.URL).Hidden {
		t.Error("le téléphone n'a pas le dernier mot")
	}
	// Retirée des récentes : la date du téléphone d'avant est oubliée, une nouvelle lecture la remet.
	one.Seen = 1000
	put(List{Hash: "4", Channels: []Channel{one, two}})
	s.Forget(id1, devs)
	if find(one.URL).Seen != 0 {
		t.Error("encore récente")
	}
	s.Watched(id1, devs)
	if find(one.URL).Seen == 0 {
		t.Error("lecture oubliée")
	}
	if _, ok := s.Rename(id1, "a\nb", devs); ok {
		t.Error("nom sur deux lignes accepté")
	}
}

func TestGuidesDeLaListe(t *testing.T) {
	l := "#EXTM3U x-tvg-url=\"https://g.test/a.xml.gz, https://g.test/b.xml\"\n" +
		"#EXTINF:-1 tvg-id=\"Arte.fr@SD\" tvg-logo=\"https://l.test/a.png\",Arte\nhttps://s.test/arte.m3u8\n" +
		"#EXTINF:-1 tvg-id=\"Bbc.uk\" tvg-country=\"GB;FR\",BBC\nhttps://s.test/bbc.m3u8\n"
	c := Parse(l)
	if len(c) != 2 || c[0].TvgID != "Arte.fr" || c[0].Country != "fr" || c[1].Country != "gb" {
		t.Errorf("%+v", c)
	}
	if g := GuideURLs(l); len(g) != 2 || g[1] != "https://g.test/b.xml" {
		t.Error(g)
	}
}

// La chaîne en cours sur la télé garde le logo de ses tuiles (détouré), qu'elle vienne de ce PC (identifiant) ou d'un
// téléphone (adresse du logo, nom) ; une chaîne hors de la liste aussi.
func TestLogoDeLaLecture(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	img.Set(20, 10, color.NRGBA{R: 230, A: 255}) // un point rouge, le reste transparent
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(b.Bytes()) }))
	defer web.Close()
	a := config.Device{ID: "tel-a"}
	s := Open(filepath.Join(t.TempDir(), "chaines"), []config.Device{a})
	if err := s.Put(a.ID, List{Hash: "1", Channels: []Channel{
		{Name: "AB1", URL: "https://x.test/ab1.ts", Logo: web.URL + "/ab1.png"},
		{Name: "Autre", URL: "https://x.test/2.ts", Logo: web.URL + "/autre.png"},
	}}, []config.Device{a}); err != nil {
		t.Fatal(err)
	}
	ab1 := s.All()[0]
	for _, q := range [][3]string{{ab1.ID(), "", ""}, {"", web.URL + "/ab1.png", "AB1"}, {"", "", "ab1"}, {"", web.URL + "/ailleurs.png", "Inconnue"}} {
		if q[2] != "Inconnue" {
			if c, ok := s.ForCast(q[0], q[1], q[2]); !ok || c.ID() != ab1.ID() {
				t.Errorf("%q : %+v", q, c)
			}
		}
		file, err := s.CastLogo(t.Context(), q[0], q[1], q[2])
		if err != nil {
			t.Fatal(q, err)
		}
		raw, _ := os.ReadFile(file)
		got, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(q, err)
		}
		if _, _, _, al := got.At(0, 0).RGBA(); al != 0 {
			t.Errorf("%q : fond du logo rempli (alpha %d)", q, al)
		}
	}
	if _, err := s.CastLogo(t.Context(), "", "", "Inconnue"); err == nil {
		t.Error("ni chaîne ni logo : rien à montrer")
	}
}
