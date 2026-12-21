package catalog

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
)

// Tout se passe dans des dossiers temporaires créés par le test.
type env struct {
	*testing.T
	root, data string
	c          *Catalog
}

func setup(t *testing.T) *env {
	base := t.TempDir()
	e := &env{T: t, root: filepath.Join(base, "films"), data: filepath.Join(base, "data")}
	for _, d := range []string{e.root, e.data} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *env) open() {
	e.Helper()
	e.c = Open(e.data, slog.New(slog.DiscardHandler))
	e.c.AddFolder("d", "films", e.root, false)
	e.Cleanup(e.c.Close)
	e.until("lecture finie", func(p Page) bool { return !p.Folders[0].Scanning })
}

func (e *env) at(rel string) string { return filepath.Join(e.root, filepath.FromSlash(rel)) }

// file écrit un fichier déjà ancien, comme une copie terminée.
func (e *env) file(rel string, size int) {
	e.Helper()
	p := e.at(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		e.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(p, old, old); err != nil {
		e.Fatal(err)
	}
}

func (e *env) rename(from, to string) {
	e.Helper()
	if err := os.Rename(e.at(from), e.at(to)); err != nil {
		e.Fatal(err)
	}
}

func (e *env) until(what string, ok func(Page) bool) Page {
	e.Helper()
	var p Page
	for end := time.Now().Add(12 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		if p = e.c.Since("", 0); ok(p) {
			return p
		}
	}
	e.Fatalf("jamais arrivé : %s ; %+v", what, p)
	return p
}

func paths(p Page) []string {
	out := []string{}
	for _, it := range p.Items {
		out = append(out, it.Path)
	}
	return out
}

func (e *env) has(want ...string) Page {
	e.Helper()
	return e.until("liste attendue", func(p Page) bool { return slices.Equal(paths(p), want) })
}

func TestLecture(t *testing.T) {
	e := setup(t)
	e.file("Film.mkv", 10)
	e.file("Film.fr.srt", 1)
	e.file("Film.srt", 1)
	e.file("Film 2.srt", 1)
	e.file("Séries/Dark/S01E01.MP4", 10)
	e.file("notes.txt", 10)
	e.file("vide.mkv", 0)
	e.file(".caché.mkv", 10)
	e.file(".dossier/x.mkv", 10)
	e.file("$RECYCLE.BIN/x.mkv", 10)
	e.open()
	p := e.has("Film.mkv", "Séries/Dark/S01E01.MP4")
	if s := p.Items[0].Subtitles; len(s) != 2 || s[0] != (Subtitle{"Film.fr.srt", "fr"}) || s[1] != (Subtitle{"Film.srt", ""}) {
		t.Error(s)
	}
	if p.Items[1].Mime != "video/mp4" || !p.Full {
		t.Error(p)
	}
}

func TestLiensNonSuivis(t *testing.T) {
	e := setup(t)
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "secret.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.file("a.mkv", 1)
	for from, to := range map[string]string{"lien": out, "lien.mkv": filepath.Join(out, "secret.mkv"), "boucle": e.root} {
		if err := os.Symlink(to, e.at(from)); err != nil {
			t.Skip(err)
		}
	}
	e.open()
	e.has("a.mkv")
}

func TestChangementsSuivis(t *testing.T) {
	e := setup(t)
	e.file("a.mkv", 1)
	e.open()
	p := e.has("a.mkv")
	id := p.Items[0].ID

	e.file("neuf/sous/b.mkv", 2)
	q := e.has("a.mkv", "neuf/sous/b.mkv")
	d := e.c.Since(p.Epoch, p.Seq)
	if d.Full || len(d.Items) != 1 || d.Items[0].Path != "neuf/sous/b.mkv" || len(d.Removed) != 0 {
		t.Fatalf("%+v", d)
	}
	// Dans un dossier découvert en route : il est bien surveillé.
	e.file("neuf/sous/c.mkv", 3)
	e.has("a.mkv", "neuf/sous/b.mkv", "neuf/sous/c.mkv")

	// Renommé : même identifiant, donc même reprise de lecture.
	e.rename("a.mkv", "z.mkv")
	r := e.has("neuf/sous/b.mkv", "neuf/sous/c.mkv", "z.mkv")
	if r.Items[2].ID != id {
		t.Error("identifiant perdu au renommage")
	}
	// Un nouveau « a.mkv » ne prend pas l'identifiant de l'ancien.
	e.file("a.mkv", 7)
	r = e.has("a.mkv", "neuf/sous/b.mkv", "neuf/sous/c.mkv", "z.mkv")
	if r.Items[0].ID == id {
		t.Error("identifiant en double")
	}

	// Dossier renommé, puis nouveau fichier dedans : toujours surveillé.
	e.rename("neuf", "vieux")
	r = e.has("a.mkv", "vieux/sous/b.mkv", "vieux/sous/c.mkv", "z.mkv")
	if r.Items[1].ID != q.Items[1].ID {
		t.Error("identifiant perdu au déplacement")
	}
	e.file("vieux/sous/d.mkv", 4)
	before := e.has("a.mkv", "vieux/sous/b.mkv", "vieux/sous/c.mkv", "vieux/sous/d.mkv", "z.mkv")

	// Le dossier quitte le partage.
	if err := os.Rename(e.at("vieux"), filepath.Join(e.data, "ailleurs")); err != nil {
		t.Fatal(err)
	}
	e.has("a.mkv", "z.mkv")
	if d := e.c.Since(before.Epoch, before.Seq); len(d.Removed) != 3 || len(d.Items) != 0 || d.Full {
		t.Errorf("%+v", d)
	}
}

func TestCopieEnCours(t *testing.T) {
	e := setup(t)
	e.open()
	f, err := os.Create(e.at("gros.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if _, err := f.Write(make([]byte, 1000)); err != nil {
			t.Fatal(err)
		}
		if len(e.c.Since("", 0).Items) != 0 {
			t.Fatal("film montré avant la fin de la copie")
		}
	}
	p := e.has("gros.mkv")
	if i, _ := f.Stat(); p.Items[0].Size != i.Size() {
		t.Error("taille fausse", p.Items[0].Size)
	}
}

func TestDisqueDebranche(t *testing.T) {
	e := setup(t)
	e.file("a.mkv", 1)
	e.open()
	id := e.has("a.mkv").Items[0].ID
	away := e.root + "-parti"
	if err := os.Rename(e.root, away); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("Windows refuse de renommer un dossier surveillé")
		}
		t.Fatal(err)
	}
	p := e.until("dossier absent", func(p Page) bool { e.c.Verify(0); return !p.Folders[0].Available })
	if len(p.Items) != 1 || p.Folders[0].Code != apierr.FolderNotFound.Code {
		t.Fatalf("%+v", p)
	}
	if _, _, err := e.c.Find(id); apierr.From(err) != apierr.FolderNotFound {
		t.Fatal(err)
	}
	if err := os.Rename(away, e.root); err != nil {
		t.Fatal(err)
	}
	e.until("dossier revenu", func(p Page) bool { e.c.Verify(0); return p.Folders[0].Available })
	if _, _, err := e.c.Find(id); err != nil {
		t.Fatal(err)
	}
	e.file("b.mkv", 1)
	e.has("a.mkv", "b.mkv")
}

func TestRedemarrage(t *testing.T) {
	e := setup(t)
	e.file("a.mkv", 1)
	e.file("b.mkv", 2)
	e.open()
	p := e.has("a.mkv", "b.mkv")
	e.c.Close()
	if err := os.Rename(e.at("a.mkv"), filepath.Join(e.data, "a.mkv")); err != nil {
		t.Fatal(err)
	}
	e.file("c.mkv", 3)
	e.open()
	e.has("b.mkv", "c.mkv")
	d := e.c.Since(p.Epoch, p.Seq)
	if d.Full || !slices.Equal(d.Removed, []string{p.Items[0].ID}) || !slices.Equal(paths(d), []string{"c.mkv"}) {
		t.Fatalf("%+v", d)
	}
	if d.Seq <= p.Seq {
		t.Error("la numérotation a reculé")
	}
	// Numéro venu du futur, ou catalogue refait : tout est relu.
	if !e.c.Since(p.Epoch, d.Seq+1).Full || !e.c.Since("autre", p.Seq).Full {
		t.Error("devrait être complet")
	}
	// Catalogue perdu : les identifiants, eux, sont retrouvés.
	e.c.Close()
	e.data = t.TempDir()
	e.open()
	if q := e.has("b.mkv", "c.mkv"); q.Items[0].ID != p.Items[1].ID || q.Epoch == p.Epoch {
		t.Error("identifiants perdus avec le catalogue")
	}
}

func TestDossierRetire(t *testing.T) {
	e := setup(t)
	e.file("a.mkv", 1)
	e.open()
	p := e.has("a.mkv")
	e.c.RemoveFolder("d")
	if _, _, err := e.c.Find(p.Items[0].ID); apierr.From(err) != apierr.FileNotFound {
		t.Fatal(err)
	}
	if d := e.c.Since(p.Epoch, p.Seq); len(d.Removed) != 1 || len(d.Folders) != 0 {
		t.Fatalf("%+v", d)
	}
}

func TestTropDeDisparus(t *testing.T) {
	e := setup(t)
	e.open()
	e.c.mu.Lock()
	for i := range maxGone + 1 {
		e.c.gone[string(rune(i+1000))] = int64(i + 1)
	}
	e.c.trimGone()
	e.c.mu.Unlock()
	if !e.c.Since(e.c.Epoch(), 10).Full || e.c.Since(e.c.Epoch(), maxGone).Full {
		t.Error("oubli mal signalé")
	}
}

func TestSousTitres(t *testing.T) {
	for _, c := range []struct {
		video, sub, lang string
		ok               bool
	}{
		{"Dune.2021.mkv", "Dune.2021.srt", "", true}, {"Dune.2021.mkv", "dune.2021.FR.forced.srt", "fr.forced", true},
		{"Dune.mkv", "Dune 2.srt", "", false}, {"Dune.mkv", "Dune.Part Two.srt", "", false},
	} {
		if l, ok := subtitleFor(c.video, c.sub); l != c.lang || ok != c.ok {
			t.Error(c, l, ok)
		}
	}
}
