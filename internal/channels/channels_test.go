package channels

import (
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
