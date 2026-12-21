package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/rollandostudio/tivicast-desktop/internal/api"
	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/client"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
)

type journal struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (j *journal) Write(p []byte) (int, error) { j.mu.Lock(); defer j.mu.Unlock(); return j.b.Write(p) }
func (j *journal) String() string              { j.mu.Lock(); defer j.mu.Unlock(); return j.b.String() }

func start(t *testing.T) (*Engine, string, *journal) {
	t.Helper()
	films := filepath.Join(t.TempDir(), "films")
	if err := os.MkdirAll(films, 0o755); err != nil {
		t.Fatal(err)
	}
	addFile(t, films, "Film.mkv")
	addFile(t, films, "Film.fr.srt")
	log := &journal{}
	e, err := Start(Options{Dir: t.TempDir(), Log: slog.New(slog.NewTextHandler(log, nil)), NoAnnounce: true, AnyPort: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	if err := e.AddFolder(films); err != nil {
		t.Fatal(err)
	}
	return e, films, log
}

func addFile(t *testing.T, dir, name string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(strings.Repeat(name, 1000)), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
}

func pair(t *testing.T, e *Engine) *client.PC {
	t.Helper()
	link := e.PairLink(e.Pairing.Start())
	// Le test passe par ce PC lui-même : une machine de test n'a pas toujours de réseau local.
	i, j := strings.Index(link, "&a="), strings.Index(link, "&p=")
	pc, err := client.PairLink(link[:i]+"&a=127.0.0.1"+link[j:], "Essai")
	if err != nil {
		t.Fatal(err)
	}
	return pc
}

func waitItems(t *testing.T, pc *client.PC, n int) {
	t.Helper()
	for range 200 {
		c, err := pc.Catalog("", 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Items) == n {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("jamais %d vidéos", n)
}

func next(t *testing.T, ch <-chan events.Event, typ string) events.Event {
	t.Helper()
	limit := time.After(10 * time.Second)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatalf("connexion coupée avant %s", typ)
			}
			if e.Type == typ {
				return e
			}
		case <-limit:
			t.Fatalf("pas de %s", typ)
		}
	}
}

func code(t *testing.T, err error, want *apierr.Error) {
	t.Helper()
	if e, ok := err.(*apierr.Error); !ok || e.Code != want.Code || e.Status != want.Status {
		t.Fatalf("attendu %s, reçu %v", want.Code, err)
	}
}

func status(t *testing.T, url string) int {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestParcoursComplet(t *testing.T) {
	e, films, log := start(t)
	pc := pair(t, e)
	waitItems(t, pc, 1)
	cat, err := pc.Catalog("", 0)
	if err != nil {
		t.Fatal(err)
	}
	evs, stop, err := pc.Events(context.Background(), cat.Seq)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if h := next(t, evs, events.Hello); h.Epoch != cat.Epoch || h.Paused == nil || *h.Paused {
		t.Fatalf("%+v", h)
	}
	addFile(t, films, "Nouveau.mp4")
	var got []string
	for len(got) == 0 {
		next(t, evs, events.CatalogChanged)
		d, err := pc.Catalog(cat.Epoch, cat.Seq)
		if err != nil || d.Full {
			t.Fatalf("%+v %v", d, err)
		}
		for _, it := range d.Items {
			got = append(got, it.Path)
		}
	}
	if !slices.Equal(got, []string{"Nouveau.mp4"}) {
		t.Fatal(got)
	}

	p, err := pc.Play(cat.Items[0].ID)
	if err != nil || len(p.Subtitles) != 1 || p.Subtitles[0].Lang != "fr" {
		t.Fatalf("%+v %v", p, err)
	}
	r, _ := http.NewRequest("GET", p.URL, nil)
	r.Header.Set("Range", "bytes=4000-")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || int64(len(b)) != p.Size-4000 {
		t.Fatal(res.Status, len(b))
	}
	if len(e.Media.Playing()) != 1 {
		t.Error("lecture non vue")
	}

	// Pause : liens coupés, catalogue refusé, événements gardés.
	if err := e.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	next(t, evs, events.SharingPaused)
	if s := status(t, p.URL); s != 404 {
		t.Error("lien encore ouvert en pause", s)
	}
	_, err = pc.Catalog("", 0)
	code(t, err, apierr.Paused)
	if err := e.SetPaused(false); err != nil {
		t.Fatal(err)
	}
	next(t, evs, events.SharingResumed)

	// Retrait : tout est coupé tout de suite.
	if p, err = pc.Play(cat.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := e.RemoveDevice(pc.Device); err != nil {
		t.Fatal(err)
	}
	next(t, evs, events.DeviceRemoved)
	if _, ok := <-evs; ok {
		t.Error("événement après le retrait")
	}
	if s := status(t, p.URL); s != 404 {
		t.Error("lien encore ouvert après le retrait", s)
	}
	_, err = pc.Catalog("", 0)
	code(t, err, apierr.DeviceRemoved)

	e.Close()
	token := p.URL[strings.Index(p.URL, "/m/")+3:][:20]
	if strings.Contains(log.String(), pc.Key) || strings.Contains(log.String(), token) {
		t.Error("secret écrit dans le journal")
	}
}

func TestRattrapageApresCoupure(t *testing.T) {
	e, films, _ := start(t)
	pc := pair(t, e)
	waitItems(t, pc, 1)
	cat, _ := pc.Catalog("", 0)
	addFile(t, films, "Pendant.mkv")
	waitItems(t, pc, 2)
	evs, stop, err := pc.Events(context.Background(), cat.Seq)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	next(t, evs, events.Hello)
	next(t, evs, events.CatalogChanged)
	evs, stop2, err := pc.Events(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer stop2()
	next(t, evs, events.Resync)
}

func TestCodeTape(t *testing.T) {
	e, _, _ := start(t)
	s := e.Pairing.Start()
	addr := fmt.Sprintf("127.0.0.1:%d", e.APIPort)
	_, err := client.PairCode(addr, "AAAA-AAAA", "Essai")
	code(t, err, apierr.PairingWrong)
	pc, err := client.PairCode(addr, strings.ToLower(s.Code[:4]+"-"+s.Code[4:]), "Essai")
	if err != nil {
		t.Fatal(err)
	}
	waitItems(t, pc, 1)
}

func TestRefus(t *testing.T) {
	e, _, _ := start(t)
	pc := pair(t, e)
	good := pc.Key
	pc.Key = ""
	for _, rt := range api.Routes {
		if rt.Path == "/v1/info" || rt.Path == "/v1/pair" && rt.Method == "POST" {
			continue
		}
		code(t, pc.Do(rt.Method, rt.Path, nil, nil), apierr.AuthRequired)
	}
	pc.Key = "faux"
	code(t, pc.Do("GET", "/v1/catalog", nil, nil), apierr.DeviceRemoved)
	pc.Key = good
	code(t, pc.Do("GET", "/v1/catalog?since=abc", nil, nil), apierr.BadRequest)
	code(t, pc.Do("GET", "/v1/autre", nil, nil), apierr.NotFound)
	code(t, pc.Do("POST", "/v1/play", map[string]string{"id": "../../secret.mkv"}, nil), apierr.FileNotFound)
	if err := pc.Do("DELETE", "/v1/pair", nil, nil); err != nil {
		t.Fatal(err)
	}
	code(t, pc.Do("GET", "/v1/catalog", nil, nil), apierr.DeviceRemoved)
	r, _ := http.NewRequest("GET", "https://"+pc.Addr+"/v1/catalog", nil)
	r.Header.Set("Tivicast-Api", "0")
	res, err := pc.HTTP.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUpgradeRequired {
		t.Fatal(res.Status)
	}
}

func TestMauvaisCertificat(t *testing.T) {
	a, _, _ := start(t)
	b, _, _ := start(t)
	link := a.PairLink(a.Pairing.Start())
	i, j := strings.Index(link, "&a="), strings.Index(link, "&f=")
	// Le lien de A, mais l'adresse de B : le client doit refuser avant d'envoyer le secret.
	_, err := client.PairLink(fmt.Sprintf("%s&a=127.0.0.1&p=%d%s", link[:i], b.APIPort, link[j:]), "Essai")
	if err == nil || !strings.Contains(err.Error(), "bon PC") {
		t.Fatal(err)
	}
}

func TestDossiersRefuses(t *testing.T) {
	e, films, _ := start(t)
	sub := filepath.Join(films, "sous")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]*apierr.Error{
		films: apierr.FolderShared, sub: apierr.FolderShared, filepath.Dir(films): apierr.FolderShared,
		"relatif": apierr.BadRequest, filepath.Join(films, "absent"): apierr.FolderNotFound, filepath.Join(films, "Film.mkv"): apierr.FolderNotFound,
	} {
		if err := e.AddFolder(dir); apierr.From(err) != want {
			t.Errorf("%s : %v", dir, err)
		}
	}
	if !tooBroad(filepath.VolumeName(films)+string(filepath.Separator)) && os.Getenv("SystemDrive") == "" {
		t.Error("racine du système acceptée")
	}
}

// Le contrat openapi.yaml et le programme doivent dire la même chose.
func TestContrat(t *testing.T) {
	raw, err := os.ReadFile("../../openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	type prop struct {
		Enum       []string
		Properties map[string]struct{ Enum []string }
	}
	var doc struct {
		Paths      map[string]map[string]any
		Components struct {
			Schemas map[string]struct {
				Required   []string
				Properties map[string]prop
			}
		}
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var want, got []string
	for p, ops := range doc.Paths {
		for m := range ops {
			if strings.HasPrefix(p, "/v1/") {
				want = append(want, strings.ToUpper(m)+" "+p)
			}
		}
	}
	for _, r := range api.Routes {
		got = append(got, r.Method+" "+r.Path)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(want, got) {
		t.Errorf("adresses\ncontrat   %v\nprogramme %v", want, got)
	}
	s := doc.Components.Schemas
	inSource := func(file string, list []string, marker string) {
		t.Helper()
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if !strings.Contains(string(src), `"`+c+`"`) {
				t.Errorf("%s absent de %s", c, file)
			}
		}
		if n := strings.Count(string(src), marker); marker != "" && n != len(list) {
			t.Errorf("%s : %d dans le programme, %d dans le contrat", file, n, len(list))
		}
	}
	inSource("../apierr/apierr.go", s["Error"].Properties["error"].Properties["code"].Enum, "= add(")
	inSource("../events/events.go", s["Event"].Properties["type"].Enum, "")

	// Vraies réponses comparées aux schémas : champs obligatoires présents, aucun champ inconnu.
	e, _, _ := start(t)
	pc := pair(t, e)
	waitItems(t, pc, 1)
	check := func(schema string, v map[string]any) {
		t.Helper()
		for _, k := range s[schema].Required {
			if _, ok := v[k]; !ok {
				t.Errorf("%s : %s manque", schema, k)
			}
		}
		for k := range v {
			if _, ok := s[schema].Properties[k]; !ok {
				t.Errorf("%s : %s n'est pas dans le contrat", schema, k)
			}
		}
	}
	var info, cat, play, ev map[string]any
	for path, v := range map[string]*map[string]any{"/v1/info": &info, "/v1/catalog": &cat} {
		if err := pc.Do("GET", path, nil, v); err != nil {
			t.Fatal(err)
		}
	}
	check("Info", info)
	check("Catalog", cat)
	item := cat["items"].([]any)[0].(map[string]any)
	check("Item", item)
	check("Folder", cat["folders"].([]any)[0].(map[string]any))
	if err := pc.Do("POST", "/v1/play", map[string]any{"id": item["id"]}, &play); err != nil {
		t.Fatal(err)
	}
	check("PlayReply", play)
	var cast map[string]any
	if err := pc.Do("GET", "/v1/cast", nil, &cast); err != nil || cast["playing"] != false {
		t.Fatal(cast, err)
	}
	check("Cast", cast)
	if err := pc.Do("POST", "/v1/cast/toggle", nil, nil); err == nil {
		t.Fatal("ordre accepté sans rien sur la télé")
	}
	paused := false
	b, _ := json.Marshal(events.Event{Type: "hello", Folder: "x", Code: "x", Epoch: "x", Paused: &paused})
	if err := json.Unmarshal(b, &ev); err != nil {
		t.Fatal(err)
	}
	check("Event", ev)
}
