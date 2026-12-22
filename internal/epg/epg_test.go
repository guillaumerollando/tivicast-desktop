package epg

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// guide : un petit guide d'essai, autour de maintenant.
func guide(now time.Time) string {
	f := func(t time.Time) string { return t.UTC().Format("20060102150405 +0000") }
	h := now.Truncate(time.Hour)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><tv>
<channel id="Essai1.zz"><display-name>Chaîne d'Essai</display-name><url>https://essai.test/x</url></channel>
<channel id="Deux.zz"><display-name>Deux &amp; Co</display-name></channel>`)
	for i := -2; i < 4; i++ {
		fmt.Fprintf(&b, `<programme start="%s" stop="%s" channel="Essai1.zz"><title lang="fr">Émission %d</title><desc>…</desc></programme>`,
			f(h.Add(time.Duration(i)*time.Hour)), f(h.Add(time.Duration(i+1)*time.Hour)), i)
	}
	// Un long bloc « soirée » qui recouvre deux émissions : retiré de la grille.
	fmt.Fprintf(&b, `<programme start="%s" stop="%s" channel="Essai1.zz"><title>Soirée</title></programme>`, f(h), f(h.Add(2*time.Hour)))
	fmt.Fprintf(&b, `<programme start="%s" stop="%s" channel="Deux.zz"><title>Le journal</title></programme></tv>`, f(h.Add(-time.Hour)), f(h.Add(3*time.Hour)))
	return b.String()
}

func TestParse(t *testing.T) {
	now := time.Now()
	idx, err := Parse(strings.NewReader(guide(now)), time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"id:essai1.zz", "essai1", "chainedessai", "deuxco", "id:deux.zz"} {
		if len(idx[k]) == 0 {
			t.Errorf("%s absent : %v", k, idx)
		}
	}
	cur, next, ok := Pick(idx["chainedessai"], now.UnixMilli())
	if !ok || cur.Title != "Émission 0" || next == nil || next.Title != "Émission 1" {
		t.Errorf("%+v %+v", cur, next)
	}
	if g := WithoutBlocks(idx["essai1"]); len(g) != 6 {
		t.Errorf("bloc gardé : %+v", g)
	}
	if _, err := Parse(strings.NewReader("pas un guide"), time.UTC, now); err == nil {
		t.Error("texte accepté")
	}
}

func TestHeures(t *testing.T) {
	paris, _ := time.LoadLocation("Europe/Paris")
	at := time.Date(2026, 12, 22, 20, 0, 0, 0, paris).UnixMilli()
	for title, want := range map[string]int{"Journal 20h00": 0, "Le 19h": 1, "Le 21 h 30": -1} {
		if g, ok := HourGap(title, at, paris); !ok || g != want {
			t.Errorf("%s : %d %v", title, g, ok)
		}
	}
	if _, ok := HourGap("Météo 2/20h", at, paris); ok {
		t.Error("date prise pour une heure")
	}
	if _, ok := HourGap("Les 20hommes", at, paris); ok {
		t.Error("mot pris pour une heure")
	}
	if SourceShift([]int{1, 1, 1, 1, 1, 1, 0, 1}) != 1 || SourceShift([]int{1, 1}) != 0 || SourceShift([]int{1, 0, 1, 0, 1, 0, 1, 0}) != 0 {
		t.Error("décalage")
	}
	if Key("Canal+ Sport") != "canalplussport" || Key("Télé-Québec") != "telequebec" {
		t.Error(Key("Canal+ Sport"), Key("Télé-Québec"))
	}
}

func TestGuides(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path == "/absent.xml" {
			http.NotFound(w, r)
			return
		}
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = io.WriteString(z, guide(time.Now()))
		_ = z.Close()
		_, _ = w.Write(b.Bytes())
	}))
	defer srv.Close()
	dir := t.TempDir()
	s := Open(dir, slog.New(slog.DiscardHandler))
	s.Fallback = nil
	s.Guides = func() []Guide {
		return []Guide{{URL: srv.URL + "/absent.xml"}, {URL: srv.URL + "/guide_FR1.xml.gz", ByCountry: true}, {URL: srv.URL + "/guide_ZZ1.xml.gz", ByCountry: true}}
	}
	s.Country = func() string { return "zz" }
	cur, next, ok := s.NowNext(t.Context(), "Chaîne d'essai", "", "")
	if !ok || cur.Title != "Émission 0" || next == nil {
		t.Fatalf("%+v %v", cur, ok)
	}
	if asked != 2 { // le guide d'un autre pays n'est pas lu
		t.Error("demandés :", asked)
	}
	if _, _, ok := s.NowNext(t.Context(), "Inconnue", "", "essai1.zz"); !ok {
		t.Error("identifiant de guide non reconnu")
	}
	if _, _, ok := s.NowNext(t.Context(), "Inconnue", "", ""); ok {
		t.Error("chaîne inventée")
	}
	if g := s.Schedule(t.Context(), "Deux & Co", "zz", ""); len(g) != 1 {
		t.Error(g)
	}
	if asked != 2 {
		t.Error("guide relu :", asked) // gardé en mémoire ; le guide absent n'est pas redemandé tout de suite
	}
	// Relu de son fichier au lancement suivant.
	files, _ := filepath.Glob(filepath.Join(dir, "*"+cacheName))
	if len(files) != 1 {
		t.Fatal(files)
	}
	s2 := Open(dir, slog.New(slog.DiscardHandler))
	s2.Fallback, s2.Guides, s2.Country = nil, s.Guides, s.Country
	if _, _, ok := s2.NowNext(t.Context(), "Chaîne d'essai", "", ""); !ok || asked != 3 {
		t.Error("fichier non relu", asked)
	}
	if b, _ := os.ReadFile(files[0]); !bytes.Contains(b, []byte("Émission 0")) {
		t.Error("résumé incomplet")
	}
}
