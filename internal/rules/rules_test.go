package rules

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// Tout se passe dans des dossiers temporaires créés par le test, avec le vrai catalogue : on vérifie que la vidéo garde
// son identifiant (donc sa reprise et sa coche « vu ») après le rangement.
type bench struct {
	*testing.T
	base string
	cat  *catalog.Catalog
	s    *Service
	dirs map[string]string // dossier partagé → racine

	mu     sync.Mutex
	seen   map[string]bool
	busy   map[string]bool
	movies map[string]titles.Meta // clé du nom de fichier → fiche
	fixed  map[string]bool
	eps    map[string]string
	alias  [][2]string
}

func newBench(t *testing.T, folders ...string) *bench {
	if len(folders) == 0 {
		folders = []string{"films"}
	}
	Quiet = 0
	b := &bench{T: t, base: t.TempDir(), dirs: map[string]string{}, seen: map[string]bool{}, busy: map[string]bool{},
		movies: map[string]titles.Meta{}, fixed: map[string]bool{}, eps: map[string]string{}}
	data := filepath.Join(b.base, "data")
	must(t, os.MkdirAll(data, 0o755))
	b.cat = catalog.Open(data, slog.New(slog.DiscardHandler))
	t.Cleanup(b.cat.Close)
	for _, f := range folders {
		root := filepath.Join(b.base, f)
		must(t, os.MkdirAll(root, 0o755))
		b.dirs[f] = root
	}
	b.s = New(b.env(data))
	return b
}

func (b *bench) env(data string) Env {
	return Env{
		Dir: data,
		Folders: func() []Folder {
			var out []Folder
			for id, root := range b.dirs {
				out = append(out, Folder{ID: id, Name: id, Root: root})
			}
			slices.SortFunc(out, func(a, c Folder) int { return strings.Compare(a.ID, c.ID) })
			return out
		},
		Items: func() []catalog.Item { return b.cat.Since("", 0).Items },
		Move:  b.cat.Move,
		Seen: func(id string) (bool, time.Time) {
			b.mu.Lock()
			defer b.mu.Unlock()
			return b.seen[id], time.Now().Add(-time.Hour)
		},
		Title: func(g titles.Guess) (titles.Meta, bool, bool) {
			b.mu.Lock()
			defer b.mu.Unlock()
			m, ok := b.movies[g.Key]
			return m, b.fixed[g.Key], ok
		},
		Episode: func(_ context.Context, show, season, ep int) (string, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			t, ok := b.eps[two(season)+two(ep)]
			if !ok {
				return "", errors.New("hors ligne")
			}
			return t, nil
		},
		Alias: func(from, to string) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.alias = append(b.alias, [2]string{from, to})
			if m, ok := b.movies[from]; ok {
				b.movies[to] = m
			}
		},
		Busy: func(id string, _ []string) bool {
			b.mu.Lock()
			defer b.mu.Unlock()
			return b.busy[id]
		},
		Text: func(key string, v ...string) string {
			if key == "rules.seasonFolder" {
				return "Saison " + v[0]
			}
			return ""
		},
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// share partage les dossiers et attend la première lecture.
func (b *bench) share() {
	b.Helper()
	for id, root := range b.dirs {
		b.cat.AddFolder(id, id, root, false)
	}
	b.until("lecture finie", func(p catalog.Page) bool {
		for _, f := range p.Folders {
			if f.Scanning {
				return false
			}
		}
		return len(p.Folders) == len(b.dirs)
	})
}

// file écrit un fichier déjà ancien (copie terminée). Le contenu porte le nom : deux fichiers ne se ressemblent jamais.
func (b *bench) file(folder, rel string, size int) {
	b.Helper()
	p := filepath.Join(b.dirs[folder], filepath.FromSlash(rel))
	must(b.T, os.MkdirAll(filepath.Dir(p), 0o755))
	body := bytes.Repeat([]byte(rel+"|"), size/len(rel+"|")+1)[:size]
	must(b.T, os.WriteFile(p, body, 0o644))
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	must(b.T, os.Chtimes(p, old, old))
}

func (b *bench) exists(folder, rel string) bool {
	_, err := os.Lstat(filepath.Join(b.dirs[folder], filepath.FromSlash(rel)))
	return err == nil
}

func (b *bench) read(folder, rel string) string {
	x, err := os.ReadFile(filepath.Join(b.dirs[folder], filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return string(x)
}

func (b *bench) until(what string, ok func(catalog.Page) bool) catalog.Page {
	b.Helper()
	var p catalog.Page
	for end := time.Now().Add(12 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		if p = b.cat.Since("", 0); ok(p) {
			return p
		}
	}
	b.Fatalf("jamais arrivé : %s ; %+v", what, p.Items)
	return p
}

// id rend l'identifiant de la vidéo à ce chemin.
func (b *bench) id(folder, rel string) string {
	b.Helper()
	var id string
	b.until(rel+" dans le catalogue", func(p catalog.Page) bool {
		for _, it := range p.Items {
			if it.Folder == folder && it.Path == rel {
				id = it.ID
				return true
			}
		}
		return false
	})
	return id
}

// at attend que la vidéo id soit à ce chemin dans le catalogue, et y reste après relecture du dossier par le système.
func (b *bench) at(id, folder, rel string) {
	b.Helper()
	check := func(p catalog.Page) bool {
		n := 0
		for _, it := range p.Items {
			if it.Folder == folder && it.Path == rel {
				if it.ID != id {
					return false
				}
				n++
			}
		}
		return n == 1
	}
	b.until(rel+" garde son identifiant", check)
	time.Sleep(1500 * time.Millisecond) // la surveillance du système relit le dossier
	b.cat.Verify(0)
	time.Sleep(500 * time.Millisecond)
	b.until(rel+" garde son identifiant après relecture", check)
}

func (b *bench) set(folder string, r Rules) {
	b.Helper()
	must(b.T, b.s.Set(folder, r))
}

func (b *bench) actions() []Action { return b.s.View().Actions }

func TestRangerLesVus(t *testing.T) {
	b := newBench(t)
	b.file("films", "Babylon (2022).mkv", 3000)
	b.file("films", "Babylon (2022).srt", 30)
	b.file("films", "Babylon (2022).fr.srt", 31)
	b.file("films", "Babylon (2022).nfo", 32)
	b.file("films", "Babylon (2022)-poster.jpg", 33)
	b.file("films", "Babylon (2022) Bonus.mkv", 2000) // une autre vidéo : elle reste
	b.file("films", "Autre.mkv", 1000)
	b.share()
	id := b.id("films", "Babylon (2022).mkv")
	b.set("films", Rules{Seen: &Seen{Dir: "Vus"}})
	b.s.Pass(context.Background())
	if b.exists("films", "Vus/Babylon (2022).mkv") {
		t.Fatal("rangé sans avoir été vu")
	}
	b.seen[id] = true
	b.s.Pass(context.Background())
	for _, f := range []string{"Babylon (2022).mkv", "Babylon (2022).srt", "Babylon (2022).fr.srt", "Babylon (2022).nfo", "Babylon (2022)-poster.jpg"} {
		if !b.exists("films", "Vus/"+f) || b.exists("films", f) {
			t.Error("pas rangé :", f)
		}
	}
	if !b.exists("films", "Babylon (2022) Bonus.mkv") || !b.exists("films", "Autre.mkv") {
		t.Error("une autre vidéo a bougé")
	}
	b.at(id, "films", "Vus/Babylon (2022).mkv")
	a := b.actions()
	if len(a) != 1 || a[0].Rule != "seen" || len(a[0].Moves) != 1 || len(a[0].Moves[0].Files) != 5 {
		t.Fatalf("journal : %+v", a)
	}
	// Déjà rangée : rien de plus.
	b.s.Pass(context.Background())
	if len(b.actions()) != 1 {
		t.Error("rangée deux fois")
	}
	// Annuler remet tout en place, et la règle n'y touche plus.
	must(t, b.s.Undo(a[0].ID))
	for _, f := range []string{"Babylon (2022).mkv", "Babylon (2022).srt", "Babylon (2022).fr.srt", "Babylon (2022).nfo", "Babylon (2022)-poster.jpg"} {
		if b.exists("films", "Vus/"+f) || !b.exists("films", f) {
			t.Error("pas remis en place :", f)
		}
	}
	b.at(id, "films", "Babylon (2022).mkv")
	b.s.Pass(context.Background())
	if b.exists("films", "Vus/Babylon (2022).mkv") {
		t.Error("reparti après Annuler")
	}
	if !errors.Is(b.s.Undo(a[0].ID), ErrUndo) {
		t.Error("annulé deux fois")
	}
	// Les règles sont gardées sur le disque.
	again := New(b.env(filepath.Join(b.base, "data")))
	if v := again.View(); v.Folders[0].Rules.Seen == nil || len(v.Actions) != 1 || v.Actions[0].Undone == 0 {
		t.Errorf("non gardé : %+v", v)
	}
}

func TestJamaisDEcrasement(t *testing.T) {
	b := newBench(t)
	b.file("films", "Film.mkv", 3000)
	b.file("films", "Film.srt", 30)
	b.file("films", "Vus/Film.mkv", 1234) // un autre fichier, déjà là
	b.share()
	id := b.id("films", "Film.mkv")
	b.seen[id] = true
	b.set("films", Rules{Seen: &Seen{Dir: "Vus"}})
	b.s.Pass(context.Background())
	if !strings.HasPrefix(b.read("films", "Vus/Film.mkv"), "Vus/Film.mkv|") {
		t.Fatal("fichier existant écrasé")
	}
	if !strings.HasPrefix(b.read("films", "Vus/Film (2).mkv"), "Film.mkv|") || !b.exists("films", "Vus/Film (2).srt") {
		t.Fatal("pas rangé sous « Film (2) »")
	}
	if a := b.actions(); len(a) != 1 || !a[0].Moves[0].Numbered {
		t.Errorf("« (2) » non dit : %+v", a)
	}
	b.at(id, "films", "Vus/Film (2).mkv")
	// À l'annulation, si la place d'origine a été reprise entre-temps, rien n'est écrasé et c'est dit.
	b.file("films", "Film.mkv", 999)
	must(t, b.s.Undo(b.actions()[0].ID))
	if !b.exists("films", "Vus/Film (2).mkv") || !strings.HasPrefix(b.read("films", "Film.mkv"), "Film.mkv|") || len(b.read("films", "Film.mkv")) != 999 {
		t.Error("annulation : écrasement")
	}
	if a := b.actions(); a[0].Rule != "undo" || len(a[0].Skipped) == 0 || a[0].Skipped[0].Reason != "taken" {
		t.Errorf("place reprise non dite : %+v", a[0])
	}
}

func TestAutreDisque(t *testing.T) {
	b := newBench(t)
	b.file("films", "Film (2001).mkv", 50000)
	b.file("films", "Film (2001).srt", 30)
	b.share()
	id := b.id("films", "Film (2001).mkv")
	before, _ := os.Stat(filepath.Join(b.dirs["films"], "Film (2001).mkv"))
	copies := 0
	renameFile = func(src, dst string) error {
		if strings.Contains(filepath.Base(src), ".tivicast-") { // fin de la copie, sur le disque d'arrivée
			return rename(src, dst)
		}
		copies++
		return errOtherDisk
	}
	defer func() { renameFile = rename }()
	b.seen[id] = true
	b.set("films", Rules{Seen: &Seen{Dir: "Vus"}})
	b.s.Pass(context.Background())
	after, err := os.Stat(filepath.Join(b.dirs["films"], "Vus", "Film (2001).mkv"))
	if err != nil || after.Size() != 50000 || !after.ModTime().Equal(before.ModTime()) || copies != 2 {
		t.Fatalf("copie : %v %v %d", err, after, copies)
	}
	if b.exists("films", "Film (2001).mkv") || b.exists("films", "Film (2001).srt") {
		t.Error("original resté")
	}
	if !strings.HasPrefix(b.read("films", "Vus/Film (2001).mkv"), "Film (2001).mkv|") {
		t.Error("contenu")
	}
	list, _ := os.ReadDir(filepath.Join(b.dirs["films"], "Vus"))
	for _, e := range list {
		if strings.HasPrefix(e.Name(), ".") {
			t.Error("copie temporaire restée :", e.Name())
		}
	}
	b.at(id, "films", "Vus/Film (2001).mkv")
	must(t, b.s.Undo(b.actions()[0].ID))
	if !b.exists("films", "Film (2001).mkv") || b.exists("films", "Vus/Film (2001).mkv") {
		t.Error("annulation par copie")
	}
}

func TestCopieRateeGardeLOriginal(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "a.mkv"), filepath.Join(dir, "b.mkv")
	must(t, os.WriteFile(src, []byte("film"), 0o644))
	renameFile = func(s, d string) error {
		if strings.Contains(s, ".tivicast-") {
			return errors.New("disque plein")
		}
		return errOtherDisk
	}
	defer func() { renameFile = rename }()
	if moveFile(src, dst) == nil {
		t.Fatal("pas d'erreur")
	}
	if _, err := os.Stat(src); err != nil {
		t.Error("original perdu")
	}
	list, _ := os.ReadDir(dir)
	if len(list) != 1 {
		t.Error("copie inachevée restée :", list)
	}
}

func TestEnLecture(t *testing.T) {
	b := newBench(t)
	b.file("films", "Film.mkv", 3000)
	b.file("films", "Film.srt", 30)
	b.share()
	id := b.id("films", "Film.mkv")
	b.seen[id] = true
	b.busy[id] = true
	b.set("films", Rules{Seen: &Seen{Dir: "Vus"}})
	b.s.Pass(context.Background())
	if b.exists("films", "Vus/Film.mkv") || b.s.View().Waiting != 1 {
		t.Fatal("déplacée pendant la lecture")
	}
	b.busy[id] = false
	if runtime.GOOS == "linux" { // ouverte par un programme (un lecteur vidéo) : on attend aussi
		f, err := os.Open(filepath.Join(b.dirs["films"], "Film.srt"))
		must(t, err)
		b.s.Pass(context.Background())
		f.Close()
		if b.exists("films", "Vus/Film.mkv") {
			t.Fatal("déplacée alors qu'un fichier est ouvert")
		}
	}
	b.s.Pass(context.Background())
	if !b.exists("films", "Vus/Film.mkv") || b.s.View().Waiting != 0 {
		t.Fatal("pas rangée après la lecture")
	}
	// Annuler pendant une lecture : refusé, rien ne bouge.
	b.busy[id] = true
	if !errors.Is(b.s.Undo(b.actions()[0].ID), ErrBusy) || !b.exists("films", "Vus/Film.mkv") {
		t.Error("annulé pendant la lecture")
	}
}

func TestNoms(t *testing.T) {
	cases := []struct{ got, want string }{
		{movieName("Babylon", 2022, Spaces), "Babylon (2022)"},
		{movieName("Babylon", 2022, Dots), "Babylon.2022"},
		{movieName("Le Fabuleux Destin d'Amélie Poulain", 2001, Snake), "le_fabuleux_destin_d_amelie_poulain_2001"},
		{movieName("Le Fabuleux Destin d'Amélie Poulain", 2001, Kebab), "le-fabuleux-destin-d-amelie-poulain-2001"},
		{movieName("Mission: Impossible", 1996, Spaces), "Mission - Impossible (1996)"},
		{movieName(`What? <A> "B" / C\D | E*`, 2000, Spaces), "What A 'B' - C-D - E (2000)"},
		{movieName("Mission: Impossible", 1996, Dots), "Mission.Impossible.1996"},
		{episodeName("Dark", 1, 2, "Mensonges", Spaces), "Dark - S01E02 - Mensonges"},
		{episodeName("Dark", 1, 2, "", Spaces), "Dark - S01E02"},
		{episodeName("The Office", 2, 10, "Christmas Party", Dots), "The.Office.S02E10.Christmas.Party"},
		{episodeName("Grey's Anatomy", 12, 3, "Sur la route", Snake), "grey_s_anatomy_s12e03_sur_la_route"},
		{episodeName("Grey's Anatomy", 12, 3, "Sur la route", Kebab), "grey-s-anatomy-s12e03-sur-la-route"},
		{safeName("CON"), "CON_"},
		{safeName("lpt1.txt"), "lpt1.txt_"},
		{safeName("Fin... "), "Fin"},
		{safeName("a\x00b\tc"), "abc"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%q au lieu de %q", c.got, c.want)
		}
	}
	for _, n := range []string{movieName("Mission: Impossible", 1996, Spaces), episodeName("Dark", 1, 2, `A/B: C?`, Spaces)} {
		if strings.ContainsAny(n, `<>:"/\|?*`) {
			t.Error("caractère interdit par Windows :", n)
		}
	}
	// Chaque format se relit comme le même film ou le même épisode.
	m := titles.Meta{ID: 1, Title: "Blade Runner 2049", Year: 2017}
	g := titles.Guess{}
	for _, f := range Formats {
		if n := movieName(m.Title, m.Year, f) + ".mkv"; !valid(n, g, m) {
			t.Error("relu autrement :", n, titles.Parse(n))
		}
		e := titles.Guess{Series: true, Season: 1, Episode: 2}
		if n := episodeName("Dark", 1, 2, "Mensonges", f) + ".mkv"; !valid(n, e, m) {
			t.Error("épisode relu autrement :", n, titles.Parse(n))
		}
	}
	long := movieName(strings.Repeat("Très long titre ", 30), 2020, Spaces)
	if len(long) > maxName+10 || !strings.HasSuffix(long, ")") && !strings.HasSuffix(long, "(2020)") {
		t.Log("long :", long)
	}
	if len(safeName(strings.Repeat("é", 200))) > maxName {
		t.Error("trop long")
	}
}

func TestRenommer(t *testing.T) {
	b := newBench(t)
	b.file("films", "Babylon.2022.MULTi.1080p.WEB.x264-GROUPE.mkv", 3000)
	b.file("films", "Babylon.2022.MULTi.1080p.WEB.x264-GROUPE.srt", 30)
	b.file("films", "le.voyage.mkv", 2000)               // sans année : pas sûr, laissé tel quel
	b.file("films", "Mission.Impossible.1996.mkv", 2500) // titre officiel avec « : »
	b.share()
	b.movies[titles.Parse("Babylon.2022.MULTi.1080p.WEB.x264-GROUPE.mkv").Key] = titles.Meta{ID: 615777, Title: "Babylon", Year: 2022}
	b.movies[titles.Parse("le.voyage.mkv").Key] = titles.Meta{ID: 9, Title: "Le Voyage", Year: 1999}
	b.movies[titles.Parse("Mission.Impossible.1996.mkv").Key] = titles.Meta{ID: 954, Title: "Mission : Impossible", Year: 1996}
	id := b.id("films", "Babylon.2022.MULTi.1080p.WEB.x264-GROUPE.mkv")
	r := Rules{Rename: &Rename{Format: Spaces}}
	p, err := b.s.Preview(context.Background(), "films", r)
	must(t, err)
	if p.Count != 2 || p.Unsure != 1 || p.Examples[0].From != "Babylon.2022.MULTi.1080p.WEB.x264-GROUPE.mkv" || p.Examples[0].To != "Babylon (2022).mkv" {
		t.Fatalf("aperçu : %+v", p)
	}
	if !b.exists("films", "Babylon.2022.MULTi.1080p.WEB.x264-GROUPE.mkv") {
		t.Fatal("l'aperçu a touché aux fichiers")
	}
	b.set("films", r)
	b.s.Pass(context.Background())
	for _, f := range []string{"Babylon (2022).mkv", "Babylon (2022).srt", "Mission - Impossible (1996).mkv", "le.voyage.mkv"} {
		if !b.exists("films", f) {
			t.Error("manque :", f)
		}
	}
	b.at(id, "films", "Babylon (2022).mkv")
	if len(b.alias) == 0 || b.alias[0][1] != titles.Parse("Babylon (2022).mkv").Key {
		t.Error("fiche non gardée :", b.alias)
	}
	a := b.actions()
	if len(a) != 1 || a[0].Rule != "rename" || len(a[0].Moves) != 2 {
		t.Fatalf("une seule ligne pour tout le renommage : %+v", a)
	}
	// Autre format : snake_case.
	b.set("films", Rules{Rename: &Rename{Format: Snake}})
	b.s.Pass(context.Background())
	if !b.exists("films", "babylon_2022.mkv") || !b.exists("films", "babylon_2022.srt") || !b.exists("films", "mission_impossible_1996.mkv") {
		list, _ := os.ReadDir(b.dirs["films"])
		t.Error("snake_case :", list)
	}
	b.at(id, "films", "babylon_2022.mkv")
}

func TestSeries(t *testing.T) {
	b := newBench(t)
	b.file("films", "dark.s01e02.1080p.mkv", 3000)
	b.file("films", "dark.s01e02.1080p.fr.srt", 30)
	b.file("films", "Séries/Dark/dark.s02e01.mkv", 3100)
	b.file("films", "Dark/Saison 1/Dark.S01E01.mkv", 3200) // déjà rangé
	b.share()
	b.movies[titles.Parse("dark.s01e02.1080p.mkv").Key] = titles.Meta{ID: 70523, Title: "Dark", Series: true}
	b.eps["0102"] = "Mensonges"
	id := b.id("films", "dark.s01e02.1080p.mkv")
	b.set("films", Rules{Series: true})
	b.s.Pass(context.Background())
	for _, f := range []string{"Dark/Saison 1/dark.s01e02.1080p.mkv", "Dark/Saison 1/dark.s01e02.1080p.fr.srt", "Dark/Saison 2/dark.s02e01.mkv", "Dark/Saison 1/Dark.S01E01.mkv"} {
		if !b.exists("films", f) {
			t.Error("manque :", f)
		}
	}
	b.at(id, "films", "Dark/Saison 1/dark.s01e02.1080p.mkv")
	// Avec le renommage : « Série - S01E02 - Titre de l'épisode ». Sans titre d'épisode connu (hors ligne), on attend.
	b.set("films", Rules{Series: true, Rename: &Rename{Format: Spaces}})
	b.s.Pass(context.Background())
	if !b.exists("films", "Dark/Saison 1/Dark - S01E02 - Mensonges.mkv") || !b.exists("films", "Dark/Saison 1/Dark - S01E02 - Mensonges.fr.srt") {
		t.Error("épisode non renommé")
	}
	if !b.exists("films", "Dark/Saison 2/dark.s02e01.mkv") {
		t.Error("épisode sans titre connu renommé quand même")
	}
	b.at(id, "films", "Dark/Saison 1/Dark - S01E02 - Mensonges.mkv")
}

func TestSaisonEntiere(t *testing.T) {
	b := newBench(t)
	b.file("films", "Dark.S01E01.mkv", 3000)
	b.file("films", "Dark.S01E02.mkv", 3100)
	b.file("films", "Dark.S02E01.mkv", 3200)
	b.share()
	e1, e2 := b.id("films", "Dark.S01E01.mkv"), b.id("films", "Dark.S01E02.mkv")
	b.set("films", Rules{Seen: &Seen{Dir: "Vus", Season: true}})
	b.seen[e1] = true
	b.s.Pass(context.Background())
	if b.exists("films", "Vus/Dark.S01E01.mkv") {
		t.Fatal("rangé avant la fin de la saison")
	}
	b.seen[e2] = true
	b.s.Pass(context.Background())
	if !b.exists("films", "Vus/Dark.S01E01.mkv") || !b.exists("films", "Vus/Dark.S01E02.mkv") || b.exists("films", "Vus/Dark.S02E01.mkv") {
		t.Fatal("saison mal rangée")
	}
	if a := b.actions(); len(a) != 1 || len(a[0].Moves) != 2 {
		t.Errorf("une ligne pour la saison : %+v", a)
	}
}

func TestVersUnAutreDossierPartage(t *testing.T) {
	b := newBench(t, "films", "archives")
	b.file("films", "Action/Film (1999).mkv", 3000)
	b.file("films", "Action/Film (1999).srt", 30)
	b.share()
	id := b.id("films", "Action/Film (1999).mkv")
	b.seen[id] = true
	b.set("films", Rules{Seen: &Seen{Folder: "archives", Dir: "Déjà vus"}})
	b.s.Pass(context.Background())
	if !b.exists("archives", "Déjà vus/Action/Film (1999).mkv") || !b.exists("archives", "Déjà vus/Action/Film (1999).srt") {
		t.Fatal("pas rangé dans l'autre dossier")
	}
	b.at(id, "archives", "Déjà vus/Action/Film (1999).mkv") // même identifiant, même dans un autre dossier partagé
	must(t, b.s.Undo(b.actions()[0].ID))
	b.at(id, "films", "Action/Film (1999).mkv")
}

func TestDoublons(t *testing.T) {
	b := newBench(t, "films", "disque")
	b.file("films", "Babylon.2022.1080p.mkv", 3000)
	b.file("disque", "Babylon (2022) 2160p.mkv", 9000)
	b.file("films", "Autre (2001).mkv", 100)
	b.share()
	m := titles.Meta{ID: 615777, Title: "Babylon", Year: 2022}
	b.movies[titles.Parse("Babylon.2022.1080p.mkv").Key] = m
	b.movies[titles.Parse("Babylon (2022) 2160p.mkv").Key] = m
	b.movies[titles.Parse("Autre (2001).mkv").Key] = titles.Meta{ID: 5, Title: "Autre", Year: 2001}
	if len(b.s.View().Doubles) != 0 {
		t.Fatal("doublons signalés sans qu'on le demande")
	}
	b.set("films", Rules{Doubles: true})
	d := b.s.View().Doubles
	if len(d) != 1 || len(d[0].Files) != 2 || d[0].Files[0].Quality != "2160p" || d[0].Files[0].Size != 9000 || d[0].Files[1].Quality != "1080p" {
		t.Fatalf("doublons : %+v", d)
	}
	b.s.Pass(context.Background())
	if !b.exists("films", "Babylon.2022.1080p.mkv") || !b.exists("disque", "Babylon (2022) 2160p.mkv") || len(b.actions()) != 0 {
		t.Error("un doublon a été touché")
	}
}

func TestReglesRefusees(t *testing.T) {
	b := newBench(t, "films", "nas")
	isRemote = func(root string) bool { return strings.HasSuffix(root, "nas") }
	defer func() { isRemote = Remote }()
	if !errors.Is(b.s.Set("nas", Rules{Series: true}), ErrRemote) {
		t.Error("disque réseau accepté")
	}
	for _, d := range []string{"", "../dehors", "a/../../b", ".cache", "/"} {
		if b.s.Set("films", Rules{Seen: &Seen{Dir: d}}) == nil {
			t.Error("dossier accepté :", d)
		}
	}
	if b.s.Set("films", Rules{Seen: &Seen{Dir: "Vus", Folder: "nas"}}) == nil {
		t.Error("destination sur le disque réseau acceptée")
	}
	if b.s.Set("films", Rules{Rename: &Rename{Format: "n'importe"}}) == nil {
		t.Error("format inconnu accepté")
	}
	if v := b.s.View(); v.Folders[1].Local || !v.Folders[0].Local {
		t.Errorf("%+v", v.Folders)
	}
	must(t, b.s.Set("films", Rules{Seen: &Seen{Dir: " Vus/Films: anciens "}}))
	if r := b.s.View().Folders[0].Rules; r.Seen.Dir != "Vus/Films - anciens" {
		t.Error(r.Seen.Dir)
	}
	if remoteKind("ext4") || remoteKind("fuseblk") || !remoteKind("cifs") || !remoteKind("fuse.gvfsd-fuse") || unescape(`/mnt/mes\040films`) != "/mnt/mes films" {
		t.Error("types de disques")
	}
}

func TestCompagnons(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"Film.mkv", "Film.srt", "Film.fr.srt", "Film-poster.jpg", "Film.nfo", "Film.Partie2.mkv", "Film.Partie2.srt", "Film 2.srt", "Filmographie.txt", ".Film.srt"} {
		must(t, os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644))
	}
	got := companions(dir, "Film.mkv")
	slices.Sort(got)
	if want := []string{"Film-poster.jpg", "Film.fr.srt", "Film.nfo", "Film.srt"}; !slices.Equal(got, want) {
		t.Error(got)
	}
	if got := companions(dir, "Film.Partie2.mkv"); !slices.Equal(got, []string{"Film.Partie2.srt"}) {
		t.Error(got)
	}
	_ = path.Base
}

// La destination des vus est un dossier choisi avec le sélecteur du système : gardée comme dossier partagé + chemin dedans,
// rendue en chemin complet. Hors des dossiers partagés, ou le dossier lui-même : refusé.
func TestDestinationChoisie(t *testing.T) {
	b := newBench(t, "films", "archives")
	b.file("films", "Film (1999).mkv", 3000)
	b.share()
	id := b.id("films", "Film (1999).mkv")
	vus := filepath.Join(b.dirs["films"], "Déjà vus")
	must(t, os.MkdirAll(vus, 0o755))
	dehors := filepath.Join(b.base, "dehors")
	must(t, os.MkdirAll(dehors, 0o755))
	must(t, os.MkdirAll(filepath.Join(b.dirs["films"], ".cache"), 0o755))
	for p, want := range map[string]error{dehors: ErrOutside, b.dirs["films"]: ErrSame, filepath.Join(vus, "absent"): nil, "Vus": ErrBadRule, filepath.Join(b.dirs["films"], ".cache"): ErrBadRule} {
		err := b.s.Set("films", Rules{Seen: &Seen{Path: p}})
		if err == nil || want != nil && !errors.Is(err, want) {
			t.Error(p, err)
		}
	}
	b.set("films", Rules{Seen: &Seen{Path: vus + string(filepath.Separator)}})
	b.s.mu.Lock()
	got := *b.s.data.Folders["films"].Seen
	b.s.mu.Unlock()
	if got.Folder != "" || got.Dir != "Déjà vus" || got.Path != "" {
		t.Errorf("gardé : %+v", got)
	}
	if s := b.s.View().Folders[1].Rules.Seen; s == nil || s.Path != vus {
		t.Errorf("rendu : %+v", s)
	}
	b.seen[id] = true
	b.s.Pass(context.Background())
	b.at(id, "films", "Déjà vus/Film (1999).mkv")
	// La racine d'un autre dossier partagé.
	must(t, b.s.Undo(b.actions()[0].ID))
	b.set("films", Rules{Seen: &Seen{Path: b.dirs["archives"]}})
	if s := b.s.View().Folders[1].Rules.Seen; s == nil || s.Path != b.dirs["archives"] {
		t.Errorf("autre dossier : %+v", s)
	}
}

// Les règles sont celles d'un dossier : un autre dossier n'est pas touché, et l'aperçu ne montre que ses fichiers.
func TestReglesParDossier(t *testing.T) {
	b := newBench(t, "films", "series")
	b.file("films", "Breaking.Bad.S01E02.720p.mkv", 3000)
	b.file("series", "Breaking.Bad.S01E03.720p.mkv", 3000)
	b.file("series", "The.Office.S02E01.mkv", 3000)
	b.share()
	b.set("series", Rules{Series: true})
	p, err := b.s.Preview(context.Background(), "films", Rules{Series: true})
	must(t, err)
	if p.Count != 1 || p.Examples[0].From != "Breaking.Bad.S01E02.720p.mkv" || p.Examples[0].To != "Breaking Bad/Saison 1/Breaking.Bad.S01E02.720p.mkv" {
		t.Fatalf("aperçu de films : %+v", p)
	}
	b.s.Pass(context.Background())
	if !b.exists("films", "Breaking.Bad.S01E02.720p.mkv") {
		t.Error("le dossier films a été rangé avec les règles de series")
	}
	if !b.exists("series", "Breaking Bad/Saison 1/Breaking.Bad.S01E03.720p.mkv") || !b.exists("series", "The Office/Saison 2/The.Office.S02E01.mkv") {
		t.Error("series pas rangé")
	}
	v := b.s.View()
	if v.Folders[0].Rules.Series || !v.Folders[1].Rules.Series {
		t.Errorf("%+v", v.Folders)
	}
}

// L'aperçu de « Ranger les films vus » avant d'avoir choisi la destination : les vidéos vues, vers « …/ ».
func TestApercuSansDestination(t *testing.T) {
	b := newBench(t)
	b.file("films", "Babylon (2022).mkv", 3000)
	b.file("films", "Autre.mkv", 1000)
	b.share()
	b.seen[b.id("films", "Babylon (2022).mkv")] = true
	p, err := b.s.Preview(context.Background(), "films", Rules{Seen: &Seen{}})
	must(t, err)
	if p.Count != 1 || p.Examples[0].From != "Babylon (2022).mkv" || p.Examples[0].To != "…/Babylon (2022).mkv" {
		t.Fatalf("%+v", p)
	}
	if b.s.Set("films", Rules{Seen: &Seen{}}) == nil {
		t.Error("règle sans destination enregistrée")
	}
	p, err = b.s.Preview(context.Background(), "films", Rules{Seen: &Seen{Path: b.dirs["films"] + "/Vus"}})
	if !errors.Is(err, apierr.FolderNotFound) {
		t.Error("destination absente :", err, p)
	}
}

// Un fichier de règles d'avant le sélecteur (version 1, sous-dossier écrit en texte) se relit tel quel : même rangement,
// destination rendue en chemin complet.
func TestAncienFichierDeRegles(t *testing.T) {
	b := newBench(t, "films", "archives")
	b.file("films", "Film (1999).mkv", 3000)
	b.file("archives", "Autre (2001).mkv", 3000)
	b.share()
	id := b.id("films", "Film (1999).mkv")
	data := filepath.Join(b.base, "data")
	must(t, os.WriteFile(filepath.Join(data, "rangement.json"), []byte(`{"version":1,"folders":{"films":{"seen":{"dir":"Vus","season":true}},"archives":{"seen":{"folder":"films","dir":"Vus/Archives"}}},"actions":[]}`), 0o600))
	s := New(b.env(data))
	b.s = s
	v := s.View()
	if f := v.Folders[1].Rules.Seen; f == nil || f.Path != filepath.Join(b.dirs["films"], "Vus") || !f.Season {
		t.Errorf("films : %+v", f)
	}
	if f := v.Folders[0].Rules.Seen; f == nil || f.Path != filepath.Join(b.dirs["films"], "Vus", "Archives") {
		t.Errorf("archives : %+v", f)
	}
	b.seen[id] = true
	s.Pass(context.Background())
	b.at(id, "films", "Vus/Film (1999).mkv")
}

// L'aperçu d'une seule règle tient compte des autres cochées : un épisode déjà rangé dans « Vus » n'en ressort pas, et
// le renommage se voit dans l'aperçu des séries.
func TestApercuDUneRegle(t *testing.T) {
	b := newBench(t)
	b.file("films", "Vus/Dark/Saison 1/dark.s01e01.mkv", 3000)
	b.file("films", "dark.s01e02.mkv", 3000)
	b.file("films", "Film (1999).mkv", 3000)
	b.share()
	b.movies[titles.Parse("dark.s01e02.mkv").Key] = titles.Meta{ID: 70523, Title: "Dark", Series: true}
	b.eps["0102"] = "Mensonges"
	r := Rules{Seen: &Seen{Dir: "Vus"}, Series: true, Rename: &Rename{Format: Spaces}}
	p, err := b.s.PreviewOf(context.Background(), "films", r, "series")
	must(t, err)
	if p.Count != 1 || p.Unsure != 0 || p.Examples[0].From != "dark.s01e02.mkv" || p.Examples[0].To != "Dark/Saison 1/Dark - S01E02 - Mensonges.mkv" {
		t.Fatalf("séries : %+v", p)
	}
	p, err = b.s.PreviewOf(context.Background(), "films", Rules{Series: true}, "series")
	must(t, err)
	if p.Count != 2 {
		t.Errorf("sans la règle des vus, l'épisode de « Vus » est rangé : %+v", p)
	}
	p, err = b.s.PreviewOf(context.Background(), "films", r, "seen")
	must(t, err)
	if p.Count != 0 {
		t.Errorf("rien de vu : %+v", p)
	}
}

// Après « Annuler », la règle active ne retouche plus la vidéo, et son aperçu ne la montre pas ; désactivée puis cochée
// à nouveau, la règle vaudra aussi pour elle (Set) : l'aperçu la montre.
func TestApercuApresAnnuler(t *testing.T) {
	b := newBench(t)
	b.file("films", "Film (1999).mkv", 3000)
	b.share()
	id := b.id("films", "Film (1999).mkv")
	b.seen[id] = true
	r := Rules{Seen: &Seen{Dir: "Vus"}}
	b.set("films", r)
	b.s.Pass(context.Background())
	must(t, b.s.Undo(b.actions()[0].ID))
	if p, _ := b.s.Preview(context.Background(), "films", r); p.Count != 0 {
		t.Errorf("règle active : %+v", p)
	}
	b.set("films", Rules{})
	if p, _ := b.s.Preview(context.Background(), "films", r); p.Count != 1 {
		t.Errorf("règle cochée à nouveau : %+v", p)
	}
}
