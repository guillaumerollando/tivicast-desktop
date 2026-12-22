package sources

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/nas"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
)

const m3u = "#EXTM3U\n#EXTINF:-1 tvg-logo=\"http://x/a.png\" group-title=\"News;Sports\",France 24 (1080p) [Geo-blocked]\n#EXTVLCOPT:http-user-agent=Moi\nhttp://tv.test/f24.m3u8\n" +
	"#EXTINF:-1,Arte\nhttp://tv.test/arte.m3u8\n#EXTINF:-1,Film\nhttp://tv.test/movie/u/p/1.mkv\n#EXTINF:-1,YouTube\nhttps://www.youtube.com/watch?v=1\n"

func store(t *testing.T) (*Store, *sync.Mutex, *[]channels.Channel, *online.List) {
	s := Open(t.TempDir(), slog.New(slog.DiscardHandler))
	var mu sync.Mutex
	var got []channels.Channel
	var lib online.List
	done := make(chan bool, 100)
	s.Channels = func(c []channels.Channel, _ []channels.Guide) { mu.Lock(); got = c; mu.Unlock() }
	s.Library = func(l online.List) { mu.Lock(); lib = l; mu.Unlock(); done <- true }
	s.OnChange, s.OnOrders = func() {}, func() {}
	return s, &mu, &got, &lib
}

func TestLectureM3U(t *testing.T) {
	c := channels.Parse(m3u)
	if len(c) != 3 || c[0].Name != "France 24" || c[0].Group != "News" || c[0].Logo != "http://x/a.png" || c[0].Headers["User-Agent"] != "Moi" {
		t.Fatalf("%+v", c)
	}
	if channels.IsList("#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\na.ts") || !channels.IsList("\uFEFF#EXTM3U\n#EXTINF:-1,A\nhttp://a/b") {
		t.Error("liste HLS prise pour une liste de chaînes, ou l'inverse")
	}
}

func TestAbonnementXtream(t *testing.T) {
	a, ok := XtreamURL("serveur.test:8080/", "moi", "p&s")
	if !ok || !strings.HasPrefix(a, "http://serveur.test:8080/get.php?") {
		t.Fatal(a)
	}
	acc, ok := Account(a)
	if !ok || acc.Base != "http://serveur.test:8080/" || acc.User != "moi" || acc.Pass != "p&s" {
		t.Fatalf("%+v", acc)
	}
	if _, ok := Account("http://x.test/liste.m3u"); ok {
		t.Error("une liste simple n'est pas un abonnement")
	}
	if NameFor("https://guillaumerollando.github.io/tivicast-chaines/countries/fr.m3u") != "Tivicast · FR" || NameFor("http://iptv.exemple.com/get.php?username=a") != "exemple" {
		t.Error(NameFor("https://guillaumerollando.github.io/tivicast-chaines/countries/fr.m3u"), NameFor("http://iptv.exemple.com/get.php?username=a"))
	}
	if FreeURL("GB", "") != "https://guillaumerollando.github.io/tivicast-chaines/countries/uk.m3u" || !strings.HasSuffix(FreeURL("", "fra"), "/languages/fra.m3u") {
		t.Error(FreeURL("GB", ""))
	}
}

func TestListesEtOrdres(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pas-une-liste" {
			fmt.Fprint(w, "<html>")
			return
		}
		fmt.Fprint(w, m3u)
	}))
	defer srv.Close()
	s, mu, got, lib := store(t)
	ctx := context.Background()
	if _, err := s.AddURL(ctx, srv.URL+"/pas-une-liste", ""); err != ErrNotList {
		t.Fatal(err)
	}
	xt, _ := XtreamURL(srv.URL, "u", "p")
	l, err := s.AddURL(ctx, xt, "")
	if err != nil || l.Count != 2 || l.ID != ListID(xt) {
		t.Fatal(l, err) // le film de l'abonnement n'est pas une chaîne
	}
	if _, err := s.AddFile("Mes chaînes.m3u", []byte(m3u)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(*got) == 5 && len(lib.Accounts) == 1 })
	if err := s.Rename(l.ID, "Mon abonnement"); err != nil {
		t.Fatal(err)
	}
	o := s.Orders()
	if len(o) != 2 || o[1].ID != l.ID || o[1].Name != "Mon abonnement" || o[1].URL != xt || o[0].At >= o[1].At || !o[0].File {
		t.Fatalf("%+v", o)
	}
	if b, err := s.FileText(o[0].ID); err != nil || string(b) != m3u {
		t.Fatal(err)
	}
	// Tout est gardé dans un fichier réservé à l'utilisateur.
	if i, err := os.Stat(filepath.Join(s.dir, fileName)); err != nil || (runtime.GOOS != "windows" && i.Mode().Perm()&0o077 != 0) {
		t.Fatal(i, err)
	}
	again := Open(s.dir, slog.New(slog.DiscardHandler))
	if v := again.View(nil); len(v.Lists) != 2 || v.Lists[0].Name != "Mes chaînes" || !v.Lists[1].Xtream || strings.Contains(fmt.Sprint(v), "get.php") {
		t.Fatalf("%+v", v)
	}
	if err := s.Remove(l.ID); err != nil {
		t.Fatal(err)
	}
	if o := s.Orders(); !o[len(o)-1].Removed || o[len(o)-1].ID != l.ID {
		t.Fatalf("%+v", o)
	}
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(*got) == 3 && len(lib.Accounts) == 0 })
}

func TestSynchroAvecLeTelephone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, m3u) }))
	defer srv.Close()
	s, _, _, _ := store(t)
	devices := []config.Device{{ID: "tel", Name: "Pixel"}}
	mine, err := s.AddURL(context.Background(), srv.URL+"/a.m3u", "")
	if err != nil {
		t.Fatal(err)
	}
	at := s.Orders()[0].At
	nasH := nas.Host{Host: "192.168.1.9", Name: "NAS", User: "moi", Pass: "secret"}
	phone := []PhoneList{{ID: "p1", Name: "Liste du téléphone", URL: "http://tv.test/b.m3u", Count: 4}, {ID: "p2", Name: "Fichier", Count: 2},
		{ID: "p3", Name: "a", URL: srv.URL + "/a.m3u", PC: mine.ID}}
	roots := []PhoneRoot{{Host: 0, Ref: "Films", Title: "Films"}}
	// Une appli d'avant la synchronisation ne donne rien : rien ne bouge.
	s.FromPhone("tel", "Pixel", nil, nil, nil, 0)
	s.FromPhone("tel", "Pixel", phone, roots, []nas.Host{nasH}, at)
	v := s.View(devices)
	if len(v.Lists) != 3 || v.Lists[1].Phone != "Pixel" || len(v.Shares) != 1 || v.Shares[0].Phone != "Pixel" || len(v.Hosts) != 1 {
		t.Fatalf("%+v", v)
	}
	// Retirée sur le PC : cachée tout de suite, et un ordre attend le téléphone.
	p1 := ListID("http://tv.test/b.m3u")
	if err := s.Remove(p1); err != nil {
		t.Fatal(err)
	}
	if v := s.View(devices); len(v.Lists) != 2 {
		t.Fatalf("%+v", v.Lists)
	}
	o := s.Orders()
	last := o[len(o)-1]
	if last.ID != p1 || !last.Removed || last.Ref != "p1" {
		t.Fatalf("%+v", last)
	}
	// Renommée sur le PC, la liste en fichier du téléphone garde son identifiant à lui.
	p2 := "p" + online.Hash("tel|p2")
	if err := s.Rename(p2, "Renommée"); err != nil {
		t.Fatal(err)
	}
	if v := s.View(devices); v.Lists[len(v.Lists)-1].Name != "Renommée" {
		t.Fatalf("%+v", v.Lists)
	}
	// Le téléphone a appliqué les ordres ; puis il retire la liste venue du PC et le dossier réseau : retirés ici aussi.
	seen := s.Orders()[len(s.Orders())-1].At
	s.FromPhone("tel", "Pixel", phone[1:], roots, []nas.Host{nasH}, seen)
	s.FromPhone("tel", "Pixel", phone[1:2], nil, nil, seen) // roots absent : ignoré
	s.FromPhone("tel", "Pixel", phone[1:2], []PhoneRoot{}, []nas.Host{nasH}, seen)
	v = s.View(devices)
	if len(v.Lists) != 1 || v.Lists[0].ID != p2 || len(v.Shares) != 0 {
		t.Fatalf("%+v", v)
	}
	o = s.Orders()
	if last := o[len(o)-1]; last.ID != mine.ID || !last.Removed {
		t.Fatalf("%+v", o)
	}
	// Remise sur le téléphone après le retrait : elle revient.
	s.FromPhone("tel", "Pixel", phone, []PhoneRoot{}, []nas.Host{nasH}, o[len(o)-1].At)
	if v := s.View(devices); len(v.Lists) != 3 {
		t.Fatalf("%+v", v.Lists)
	}
	// Téléphone retiré : ce qu'il disait part.
	s.Devices(nil)
	if v := s.View(devices); len(v.Lists) != 0 {
		t.Fatalf("%+v", v.Lists)
	}
}

func TestDossierReseau(t *testing.T) {
	s, mu, _, lib := store(t)
	h := nas.Host{Host: "192.0.2.1", Port: 1, Name: "NAS", User: "moi", Pass: "secret"}
	if err := s.SaveHost(h); err != nil {
		t.Fatal(err)
	}
	sh, err := s.AddShare(h, "/Films/Action/", "")
	if err != nil || sh.Title != "Action" || sh.ID != ShareID("192.0.2.1", 1, "Films/Action") {
		t.Fatal(sh, err)
	}
	o := s.Orders()
	if o[0].Kind != "share" || o[0].Pass != "secret" || o[0].Ref != "Films/Action" || o[0].Device != "NAS" {
		t.Fatalf("%+v", o)
	}
	// L'appareil ne répond pas : l'inventaire échoue sans rien casser.
	s.Scan(sh.ID)
	s.mu.Lock()
	s.videos[sh.ID] = []nas.Video{{Path: "Films/Action/Dune.2021.mkv", Size: 9}}
	s.give()
	s.mu.Unlock()
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(lib.Files) == 1 && lib.Files[0].Key == "smb:192.0.2.1:1/Films/Action/Dune.2021.mkv" && lib.Hosts[0].Pass == "secret"
	})
	if v := s.View(nil); len(v.Shares) != 1 || len(v.Hosts) != 1 || strings.Contains(fmt.Sprint(v), "secret") {
		t.Fatalf("%+v", v)
	}
	if err := s.Forget(HostID(h)); err != nil {
		t.Fatal(err)
	}
	if v := s.View(nil); len(v.Shares) != 0 || len(v.Hosts) != 0 {
		t.Fatalf("%+v", v)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		ctxSleep()
	}
	t.Fatal("jamais arrivé")
}

func ctxSleep() { time.Sleep(10 * time.Millisecond) }

func TestGuidesDesListes(t *testing.T) {
	if g := XtreamGuide("http://srv.test:8080/get.php?username=u&password=p&type=m3u_plus"); g != "http://srv.test:8080/xmltv.php?username=u&password=p" {
		t.Error(g)
	}
	if XtreamGuide("http://srv.test/liste.m3u") != "" {
		t.Error("pas un abonnement")
	}
	head := "#EXTM3U url-tvg=\"https://g.test/1_FR1.xml,https://g.test/2_DE1.xml,https://g.test/3_IT1.xml,https://g.test/4_ES1.xml\"\n"
	g := Guides(List{Guide: "https://mien.test/g.xml", URL: "http://srv.test/get.php?username=u&password=p"}, head)
	if len(g) != 6 || g[0].URL != "https://mien.test/g.xml" || g[0].ByCountry || !g[2].ByCountry {
		t.Errorf("%+v", g)
	}
}
