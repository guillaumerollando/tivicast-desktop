package online

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/nas"
)

func TestAbonnement(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("password") != "p&s" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Query().Get("action") {
		case "get_vod_categories":
			fmt.Fprint(w, `[{"category_id":"4","category_name":"Action"}]`)
		case "get_vod_streams":
			fmt.Fprint(w, `[{"stream_id":12,"name":"FR - Dune (2021)","stream_icon":"http://x/a.jpg","rating":"8.1","category_id":"4","container_extension":"mkv","added":"1700000000"},{"stream_id":null,"name":"x"},{"stream_id":"13","name":"1917","rating":7}]`)
		case "get_series_categories":
			fmt.Fprint(w, `[]`)
		case "get_series":
			fmt.Fprint(w, `[{"series_id":7,"name":"Dark","cover":[],"releaseDate":"2017-12-01"}]`)
		case "get_series_info":
			fmt.Fprint(w, `{"info":{},"episodes":{"1":[{"id":"99","episode_num":2,"title":"Dark S01E02","season":1,"info":[]},{"id":"98","episode_num":"1","title":"Secrets","container_extension":"mkv","season":"1","info":{"plot":"P","duration_secs":3000}}]}}`)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	devices := []config.Device{{ID: "tel"}}
	s := Open(dir, devices, slog.New(slog.DiscardHandler))
	if base, _, _ := s.All(); len(base) != 0 {
		t.Fatal("films libres sans les avoir demandés", len(base))
	}
	s.Free = func() bool { return true }
	s.Rebuild()
	base, _, _ := s.All()
	if len(base) < 100 || !base[0].Free {
		t.Fatal("films libres absents", len(base))
	}
	done := make(chan bool, 4)
	s.OnChange = func() { done <- true }
	if err := s.Put("tel", List{Hash: "h", Accounts: []Account{{Base: srv.URL, User: "u", Pass: "p&s"}},
		Hosts: []nas.Host{{Host: "192.168.1.9", Name: "NAS", User: "moi", Pass: "x"}}, Files: []File{{Key: "smb:192.168.1.9/films/Dune.2021.mkv", Path: "films/Dune.2021.mkv"}, {Key: "z", Host: 3, Path: "a"}}}, devices); err != nil {
		t.Fatal(err)
	}
	s.All()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("catalogue jamais arrivé")
	}
	all, files, folders := s.All()
	if len(all) != len(base)+3 || all[0].Title != "Dune" || all[0].Year != 2021 || all[0].Cat != "Action" || all[0].Rating != 8.1 || all[1].Title != "1917" || all[2].Type != "show" || all[2].Year != 2017 {
		t.Fatalf("%+v", all[:3])
	}
	if len(files) != 1 || files[0].Guess.Title != "Dune" || len(folders) != 1 || folders[0].Items != 1 {
		t.Fatalf("%+v %+v", files, folders)
	}
	src, ok := s.Source(context.Background(), all[0].ID)
	if !ok || src.URL != srv.URL+"/movie/u/p&s/12.mkv" || src.Mime != "video/x-matroska" {
		t.Fatalf("%+v", src)
	}
	i, _ := s.Info(context.Background(), all[2].ID)
	if len(i.Episodes) != 2 || i.Episodes[0].Title != "Secrets" || i.Episodes[0].Runtime != 50 || i.Episodes[1].Title != "" {
		t.Fatalf("%+v", i.Episodes)
	}
	if src, ok = s.Source(context.Background(), i.Episodes[0].ID); !ok || src.URL != srv.URL+"/series/u/p&s/98.mkv" || src.Title != "Dark S01E01" {
		t.Fatalf("%+v", src)
	}
	if n, ok := s.Source(context.Background(), files[0].ID); !ok || n.Host == nil || n.Host.Pass != "x" {
		t.Fatal("disque réseau")
	}
	was := calls
	s.All()
	if calls != was {
		t.Fatal("catalogue redemandé")
	}
	s.Remove(nil)
	left, _ := os.ReadDir(dir)
	for _, f := range left {
		if strings.HasPrefix(f.Name(), "appareil") || strings.HasPrefix(f.Name(), "compte") {
			t.Fatal("reste après le retrait du téléphone :", f.Name())
		}
	}
}
