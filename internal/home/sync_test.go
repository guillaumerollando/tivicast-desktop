package home

import (
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

const tf1 = "http://tv.test/tf1.m3u8"

func newSync(t *testing.T) (*Sync, string, *int) {
	dir := t.TempDir()
	s := OpenSync(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	n := 0
	s.OnOrders = func() { n++ }
	s.ChannelURL = func(id string) string {
		if id == channelID(tf1) {
			return tf1
		}
		return ""
	}
	return s, dir, &n
}

func last(s *Sync) int64 { o := s.Orders(); return o[len(o)-1].At }

func TestClesDuTelephone(t *testing.T) {
	for in, want := range map[string]string{"https://www.Arte.tv/": "arte.tv", "https://otakubinge.com/accueil?x=1#a": "otakubinge.com/accueil",
		"http://site.test:8080": "site.test:8080"} {
		if got := SiteKey(in); got != want {
			t.Errorf("%s : %s, attendu %s", in, got, want)
		}
	}
	if !SitePage("https://arte.tv/fr/") || SitePage("https://arte.tv/videos/123") {
		t.Fatal("page d'accueil mal reconnue")
	}
}

func TestFavorisDuPC(t *testing.T) {
	s, dir, n := newSync(t)
	if err := s.EditSites(func([]Favorite) []Favorite {
		return []Favorite{{URL: "https://www.arte.tv/fr/", Title: "Arte"}, {URL: "https://arte.tv/videos/1", Title: "Un film"}}
	}); err != nil {
		t.Fatal(err)
	}
	// Une page de série n'est pas un favori de l'accueil : seul le site part.
	if o := s.Orders(); len(o) != 1 || o[0].Kind != "site" || o[0].Key != "s:arte.tv/fr" || o[0].Name != "Arte" || *n != 1 {
		t.Fatalf("%+v", o)
	}
	cid := "c:" + channelID(tf1)
	p := Prefs{Order: []string{cid, "s:https://www.arte.tv/fr/", "f:SHARE:nas:-1:Films", "c:inconnue"},
		Styles: map[string]Style{"f:SHARE:nas:-1:Films": {Name: "Films", Icon: "movie", Color: "#FF7043"}}, Hidden: []string{"a:x1"}}
	if err := s.Window(p); err != nil {
		t.Fatal(err)
	}
	by := map[string]Order{}
	for _, o := range s.Orders() {
		by[o.Kind+"|"+o.Key] = o
	}
	if o := by["order|"]; !slices.Equal(o.Keys, []string{"c:" + tf1, "s:arte.tv/fr", "f:SHARE:nas:-1:Films"}) {
		t.Fatalf("ordre : %+v", o.Keys)
	}
	if o := by["style|f:SHARE:nas:-1:Films"]; o.Style == nil || o.Style.Icon != "movie" {
		t.Fatalf("style : %+v", o)
	}
	if _, ok := by["remove|a:x1"]; !ok {
		t.Fatalf("retrait : %+v", by)
	}
	if got := Load(dir); !slices.Equal(got.Order, p.Order) {
		t.Fatalf("réglages non gardés : %+v", got)
	}
	// Rien de changé : pas d'ordre de plus.
	before := *n
	_ = s.Window(p)
	if *n != before {
		t.Fatal("ordre sans changement")
	}
	// Style remis à zéro, site renommé puis retiré.
	p.Styles = map[string]Style{}
	_ = s.Window(p)
	_ = s.EditSites(func(l []Favorite) []Favorite { l[0].Title = "Arte TV"; return l })
	_ = s.EditSites(func(l []Favorite) []Favorite { return l[1:] })
	by = map[string]Order{}
	for _, o := range s.Orders() {
		by[o.Kind+"|"+o.Key] = o
	}
	if o := by["style|f:SHARE:nas:-1:Films"]; o.Style == nil || *o.Style != (Style{}) {
		t.Fatalf("style effacé : %+v", o)
	}
	if o, ok := by["remove|s:arte.tv/fr"]; !ok || o.URL != "https://www.arte.tv/fr/" {
		t.Fatalf("site retiré : %+v", by)
	}
	if _, ok := by["site|s:arte.tv/fr"]; ok {
		t.Fatal("l'ajout et le retrait d'un même site ne font qu'un ordre")
	}
}

func TestFavorisDuTelephone(t *testing.T) {
	s, dir, n := newSync(t)
	_ = s.EditSites(func([]Favorite) []Favorite { return []Favorite{{URL: "https://pc-seul.test/", Title: "PC"}} })
	*n = 0
	folder := Folder{Key: "SHARE:nas:-1:Films", Kind: "SHARE", Host: "nas", Port: -1, Device: "NAS", Ref: "Films", Title: "Films"}
	ph := Phone{
		Order:     []string{"a:x1", "f:SHARE:nas:-1:Films", "c:" + tf1, "s:france.tv"},
		Styles:    map[string]Style{"f:SHARE:nas:-1:Films": {Name: "Mes films", Icon: "movie", Color: "#FF7043"}, "c:" + tf1: {Name: "TF1"}},
		Folders:   []Folder{folder},
		Channels:  []PhoneChannel{{URL: tf1, Name: "TF1"}},
		Sites:     []PhoneSite{{Key: "france.tv", URL: "https://www.france.tv/", Name: "France TV"}},
		Ambiances: []string{"x1"},
	}
	s.FromPhone("tel", ph)
	p := Load(dir)
	cid := "c:" + channelID(tf1)
	if !slices.Equal(p.Order[:4], []string{"a:x1", "f:SHARE:nas:-1:Films", cid, "s:https://www.france.tv/"}) {
		t.Fatalf("ordre du téléphone : %v", p.Order)
	}
	if p.Styles["f:SHARE:nas:-1:Films"].Name != "Mes films" || p.Styles[cid] != (Style{}) {
		t.Fatalf("styles : %+v", p.Styles) // le nom d'origine d'une chaîne n'est pas un nom choisi
	}
	if l := Sites(dir); len(l) != 2 || l[0].URL != "https://www.france.tv/" {
		t.Fatalf("sites : %+v", l)
	}
	// Le site gardé seulement ici part vers le téléphone.
	if o := s.Orders(); *n != 1 || o[len(o)-1].Key != "s:pc-seul.test" {
		t.Fatalf("%d %+v", *n, o)
	}
	if f := s.Folders(); len(f) != 1 || f[0] != folder {
		t.Fatalf("dossiers : %+v", f)
	}

	// Retirés et changés sur le téléphone, qui a vu tous les ordres.
	ph.Seen = last(s)
	ph.Sites, ph.Ambiances = nil, nil
	ph.Order = []string{"c:" + tf1, "f:SHARE:nas:-1:Films"}
	ph.Styles = map[string]Style{"f:SHARE:nas:-1:Films": {Name: "Cinéma", Icon: "movie", Color: "#FF7043"}}
	s.FromPhone("tel", ph)
	p = Load(dir)
	if !slices.Equal(p.Order[:2], []string{cid, "f:SHARE:nas:-1:Films"}) || p.Styles["f:SHARE:nas:-1:Films"].Name != "Cinéma" {
		t.Fatalf("%+v", p)
	}
	if !slices.Contains(p.Hidden, "a:x1") || len(Sites(dir)) != 1 {
		t.Fatalf("retraits : %+v %+v", p.Hidden, Sites(dir))
	}

	// Un changement fait ici que le téléphone n'a pas encore vu l'emporte sur ce qu'il envoie.
	p.Order = []string{"f:SHARE:nas:-1:Films", cid}
	p.Hidden = append(p.Hidden, cid)
	_ = s.Window(p)
	ph.Order = []string{"f:SHARE:nas:-1:Films"} // envoi croisé : sa chaîne retirée ailleurs, son ordre d'avant
	s.FromPhone("tel", Phone{Order: []string{"f:SHARE:nas:-1:Films", "c:" + tf1}, Styles: ph.Styles, Folders: ph.Folders, Channels: ph.Channels, Seen: ph.Seen})
	if p = Load(dir); p.Order[0] != "f:SHARE:nas:-1:Films" || !slices.Contains(p.Hidden, cid) {
		t.Fatalf("ordre du PC perdu : %+v", p)
	}
	// Le téléphone applique le retrait, puis remet la chaîne en favori : elle revient ici.
	seen := last(s)
	s.FromPhone("tel", Phone{Order: []string{"f:SHARE:nas:-1:Films"}, Styles: ph.Styles, Folders: ph.Folders, Seen: seen})
	s.FromPhone("tel", Phone{Order: []string{"c:" + tf1, "f:SHARE:nas:-1:Films"}, Styles: ph.Styles, Folders: ph.Folders, Channels: ph.Channels, Seen: seen})
	if p = Load(dir); slices.Contains(p.Hidden, cid) || p.Order[0] != cid {
		t.Fatalf("chaîne remise : %+v", p)
	}

	s.Devices([]config.Device{{ID: "autre"}})
	if len(s.Folders()) != 0 {
		t.Fatal("téléphone oublié")
	}
	if r := OpenSync(dir, s.log); len(r.Orders()) != len(s.Orders()) {
		t.Fatal("synchro non relue")
	}
}

// Chaînes : mise en favori, retirée, masquée, oubliée, renommée sur le PC, et les ordres qui partent au téléphone.
func TestChainesDuPC(t *testing.T) {
	s, dir, n := newSync(t)
	id := channelID(tf1)
	_ = Save(dir, Prefs{Hidden: []string{"c:" + id}})
	c := channels.Channel{Name: "TF1", URL: tf1, Logo: "http://tv.test/tf1.png", Headers: map[string]string{"Referer": "http://tv.test/"}}
	if err := s.ChannelFav(id, c, true); err != nil {
		t.Fatal(err)
	}
	if p := Load(dir); len(p.Hidden) != 0 {
		t.Error("favori remis mais encore caché", p.Hidden)
	}
	o := s.Orders()
	if len(o) != 1 || o[0].Kind != "channel" || o[0].Key != "c:"+tf1 || o[0].Logo == "" || o[0].Headers["Referer"] == "" || *n != 1 {
		t.Fatalf("%+v", o)
	}
	_ = s.ChannelFav(id, c, false) // le retrait remplace l'ajout
	if o := s.Orders(); len(o) != 1 || o[0].Kind != "remove" || !slices.Contains(Load(dir).Hidden, "c:"+id) {
		t.Errorf("%+v", o)
	}
	s.ChannelOrder("hide", tf1, "")
	s.ChannelOrder("unhide", tf1, "")
	s.ChannelOrder("forget", tf1, "")
	s.ChannelOrder("rename", tf1, "Une")
	kinds := []string{}
	for _, o := range s.Orders() {
		kinds = append(kinds, o.Kind)
	}
	if !slices.Equal(kinds, []string{"remove", "unhide", "forget", "rename"}) || *n != 6 {
		t.Error(kinds, *n)
	}
}

// Étoile d'un dossier du réseau sur le PC : favori ici, ordre pour le téléphone, puis gardé par le téléphone.
func TestDossierFavoriDuPC(t *testing.T) {
	s, dir, n := newSync(t)
	f := Folder{Key: "SHARE:192.168.1.20:-1:Films/Séries", Kind: "SHARE", Host: "192.168.1.20", Port: -1, Device: "NAS", Ref: "Films/Séries", Title: "Séries"}
	if err := s.FolderFav(f, true); err != nil {
		t.Fatal(err)
	}
	if o := s.Orders(); len(o) != 1 || o[0].Kind != "folder" || o[0].Key != "f:"+f.Key || o[0].Folder == nil || o[0].Folder.Ref != f.Ref || *n != 1 {
		t.Fatalf("ordres : %+v", o)
	}
	if got := s.Folders(); len(got) != 1 || got[0].Key != f.Key {
		t.Fatalf("dossiers : %+v", got)
	}
	s.FromPhone("tel", Phone{Folders: []Folder{f}, Seen: last(s)})
	if s.d.Mine != nil && len(s.d.Mine) != 0 {
		t.Fatal("le dossier repris par le téléphone reste noté ici")
	}
	if err := s.FolderFav(f, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(Load(dir).Hidden, "f:"+f.Key) {
		t.Fatal("retiré, mais toujours montré")
	}
	if err := s.FolderFav(f, true); err != nil || slices.Contains(Load(dir).Hidden, "f:"+f.Key) {
		t.Fatal("remis en favori, mais toujours masqué")
	}
}
