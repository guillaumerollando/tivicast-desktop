package profiles

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/history"
)

func open(t *testing.T) (*Store, *history.Store, string) {
	t.Helper()
	dir := t.TempDir()
	h := history.Open(dir)
	return Open(dir, nil, h), h, dir
}

// Sans profil ajouté, rien ne change : le profil de départ, l'historique d'avant.
func TestSansProfil(t *testing.T) {
	s, h, _ := open(t)
	if len(s.List()) != 0 || s.Current() != Main || s.AnyKid() {
		t.Fatal(s.List(), s.Current())
	}
	if _, kid := s.Chosen(); kid {
		t.Fatal("profil choisi sans profil")
	}
	if p, ok := s.ForPhone("tel", ""); p != Main || !ok {
		t.Fatal(p, ok)
	}
	if h.Here() != Main {
		t.Fatal(h.Here())
	}
	var none *Store // téléphone relié à un programme sans profils (tests de l'API)
	if p, ok := none.ForPhone("tel", "abc"); p != Main || !ok || none.Current() != Main {
		t.Fatal("magasin absent")
	}
}

func TestAjoutChangementSuppression(t *testing.T) {
	s, h, dir := open(t)
	lists := 0
	s.OnList = func() { lists++ }
	if _, err := s.Add(" ", -1, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("nom vide accepté")
	}
	if _, err := s.Add("Léa", 9, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("âge hors liste accepté")
	}
	lea, err := s.Add("Léa", 10, true)
	if err != nil || !lea.Kid() || !lea.Unknown || len(lea.ID) != 8 || lea.Color != colors[0] || lea.At == 0 {
		t.Fatal(lea, err)
	}
	papa, _ := s.Add("Papa qui a un prénom beaucoup trop long pour tenir", -1, true)
	if papa.Kid() || papa.Unknown || len([]rune(papa.Name)) != maxName || papa.Color != colors[1] {
		t.Fatal("adulte", papa)
	}
	if lists != 2 || !s.AnyKid() {
		t.Fatal(lists)
	}
	// Choisi sur ce PC : l'historique suit, et c'est gardé.
	if err := s.Switch(lea.ID); err != nil || h.Here() != lea.ID {
		t.Fatal(err, h.Here())
	}
	h.Set(history.Entry{Key: "pc:a", Pos: 100, Dur: 1000})
	h.Flush()
	if p, ok := Open(dir, nil, history.Open(dir)).Chosen(); !ok || p.ID != lea.ID || p.Age != 10 {
		t.Fatal("profil choisi non gardé", p)
	}
	if err := s.Edit(lea.ID, "Léa", 12, false); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Chosen(); p.Age != 12 || p.Unknown {
		t.Fatal(p)
	}
	if s.Switch("inconnu") == nil {
		t.Fatal("profil inconnu choisi")
	}
	// Supprimé : retour au profil de départ, son historique part avec lui, il reste « gone » pour les téléphones.
	if err := s.Remove(lea.ID); err != nil {
		t.Fatal(err)
	}
	if s.Current() != Main || h.Here() != Main || len(s.List()) != 1 {
		t.Fatal(s.Current(), s.List())
	}
	if _, err := os.Stat(filepath.Join(dir, "historique-"+lea.ID+".json")); !os.IsNotExist(err) {
		t.Fatal("historique du profil supprimé gardé")
	}
	all := s.All()
	if len(all) != 2 || !all[0].Gone {
		t.Fatal(all)
	}
	if s.Remove(lea.ID) == nil || s.Edit(lea.ID, "x", -1, false) == nil {
		t.Fatal("profil supprimé encore modifiable")
	}
}

// Mêmes règles que Profiles.mergeJson du téléphone, plus la date : supprimé partout, sinon le plus récent gagne.
func TestFusion(t *testing.T) {
	mine := []Profile{{ID: "a", Name: "Léa", Age: 10, At: 100}, {ID: "b", Name: "Tom", Age: -1, At: 100}, {ID: "c", Name: "Zoé", Age: 6, At: 50}}
	theirs := []Profile{{ID: "a", Name: "Léa (vieux)", Age: 6, At: 90}, {ID: "b", Name: "Tom", Age: -1, Gone: true, At: 10},
		{ID: "c", Name: "Zoé", Age: 12, At: 60}, {ID: "d", Name: "Max", Age: -1, At: 1}}
	out := Combine(mine, theirs)
	want := []string{"a:Léa:10", "b:gone", "c:Zoé:12", "d:Max:-1"}
	var got []string
	for _, p := range out {
		if p.Gone {
			got = append(got, p.ID+":gone")
		} else {
			b, _ := json.Marshal(p.Age)
			got = append(got, p.ID+":"+p.Name+":"+string(b))
		}
	}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	// À égalité (listes d'avant la date), celle du PC.
	if out := Combine([]Profile{{ID: "a", Name: "PC"}}, []Profile{{ID: "a", Name: "Tel"}}); out[0].Name != "PC" {
		t.Fatal(out)
	}
}

func TestFusionDepuisLeTelephone(t *testing.T) {
	s, h, _ := open(t)
	lea, _ := s.Add("Léa", 10, false)
	_ = s.Switch(lea.ID)
	lists := 0
	s.OnList = func() { lists++ }
	// Le téléphone apporte un profil et supprime Léa ; des entrées illisibles sont ignorées.
	all, changed := s.Merge([]Profile{{ID: "tel1", Name: "Max", Age: 16, Color: 0xFF81C784, At: 5}, {ID: lea.ID, Gone: true, At: 1},
		{ID: "../x", Name: "pirate"}, {ID: "vide", Name: "  "}})
	if !changed || lists != 1 || len(all) != 2 {
		t.Fatal(all, changed, lists)
	}
	if s.Current() != Main || h.Here() != Main {
		t.Fatal("PC resté sur un profil supprimé")
	}
	if l := s.List(); len(l) != 1 || l[0].ID != "tel1" || l[0].Age != 16 {
		t.Fatal(l)
	}
	// La même liste une seconde fois : rien ne change, personne n'est prévenu.
	if _, changed := s.Merge(all); changed || lists != 1 {
		t.Fatal("liste identique vue comme un changement")
	}
}

// Plusieurs téléphones : chacun son profil (le sien, ou celui fixé sur le PC).
func TestProfilDesTelephones(t *testing.T) {
	s, _, dir := open(t)
	lea, _ := s.Add("Léa", 10, false)
	tom, _ := s.Add("Tom", -1, false)
	// Par défaut : celui que le téléphone a choisi, sinon le profil de départ (téléphone d'avant les profils).
	if p, ok := s.ForPhone("a", lea.ID); p != lea.ID || !ok {
		t.Fatal(p)
	}
	if p, _ := s.ForPhone("b", ""); p != Main {
		t.Fatal(p)
	}
	// Un profil pas encore reçu (la liste arrive en même temps) est pris tel quel ; un identifiant douteux, non.
	if p, _ := s.ForPhone("b", "neuf1234"); p != "neuf1234" {
		t.Fatal(p)
	}
	if p, _ := s.ForPhone("b", "../../x"); p != Main {
		t.Fatal(p)
	}
	// Fixé : ce téléphone va toujours dans Tom, quel que soit son choix.
	if err := s.Pin("a", true, tom.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.ForPhone("a", lea.ID); p != tom.ID {
		t.Fatal(p)
	}
	if s.Pin("a", true, "inconnu") == nil {
		t.Fatal("profil inconnu fixé")
	}
	if err := s.Pin("b", true, Main); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.ForPhone("b", lea.ID); p != Main {
		t.Fatal("fixé au profil de départ", p)
	}
	if ph := Open(dir, nil, nil).Phones()["a"]; !ph.Pinned || ph.Profile != tom.ID || ph.Chosen != lea.ID {
		t.Fatal("réglage non gardé", ph)
	}
	// Tom supprimé : le téléphone revient à son propre choix.
	_ = s.Remove(tom.ID)
	if p, _ := s.ForPhone("a", lea.ID); p != lea.ID || s.Phones()["a"].Pinned {
		t.Fatal(p)
	}
	// Un téléphone resté sur un profil supprimé : ses relevés ne vont nulle part.
	if _, ok := s.ForPhone("c", tom.ID); ok {
		t.Fatal("relevés d'un profil supprimé repris")
	}
	s.Forget("a")
	if _, ok := s.Phones()["a"]; ok {
		t.Fatal("téléphone retiré gardé")
	}
}

func TestAges(t *testing.T) {
	for in, want := range map[string]int{"12": 12, "-12": 12, "FSK 16": 16, "PG-13": 13, "TV-14": 14, "TP": 0, "U": 0, "G": 0, "PG": 7,
		"R": 17, "TV-MA": 17, "X": 18, "NR": -1, "": -1, "  tp ": 0, "99": -1, "Banned": -1} {
		if got := AgeOf(in); got != want {
			t.Errorf("%q : %d", in, got)
		}
	}
	if Strictest("TP", "PG-13") != 13 || Strictest("", "") != -1 || Strictest("12", "") != 12 {
		t.Fatal("le plus strict")
	}
	kid := Profile{Age: 10}
	if !kid.Allows(10) || kid.Allows(12) || kid.Allows(-1) || !(Profile{Age: 10, Unknown: true}).Allows(-1) || !(Profile{Age: -1}).Allows(18) {
		t.Fatal("âges permis")
	}
}

func TestCarnetDesAges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ages.json")
	b := OpenAges(path)
	done := make(chan struct{}, 4)
	b.OnChange = func() { done <- struct{}{} }
	calls := 0
	fetch := func(_ context.Context, t Title) (string, string, error) {
		calls++
		switch t.ID {
		case 1:
			return "TP", "PG-13", nil
		case 2:
			return "", "", nil
		}
		return "", "", errors.New("réseau coupé")
	}
	b.Fill(context.Background(), []Title{{1, false}, {2, true}, {3, false}}, fetch)
	<-done
	if a := b.All(); a["m1"] != 13 || a["s2"] != -1 || len(a) != 2 {
		t.Fatal(a)
	}
	// Gardé ; seul ce qui manque est redemandé.
	b2 := OpenAges(path)
	calls = 0
	b2.Fill(context.Background(), []Title{{1, false}, {2, true}}, fetch)
	if calls != 0 || len(b2.All()) != 2 {
		t.Fatal("redemandé", calls)
	}
}

// Les phrases des profils : les 23 langues, les mêmes clés et les mêmes valeurs à remplir que l'anglais.
func TestPhrases(t *testing.T) {
	list, _ := texts.ReadDir("lang")
	if len(list) != 23 {
		t.Fatal(len(list), "langues")
	}
	read := func(name string) map[string]string {
		b, _ := texts.ReadFile("lang/" + name)
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(name, err)
		}
		return m
	}
	en := read("en.json")
	for _, f := range list {
		m := read(f.Name())
		if len(m) != len(en) {
			t.Error(f.Name(), len(m))
		}
		for k, v := range en {
			if m[k] == "" || (len(v) > 0 && containsHole(v) != containsHole(m[k])) {
				t.Error(f.Name(), k, m[k])
			}
		}
	}
	got := map[string]any{}
	if err := json.Unmarshal(WithTexts("fr", []byte(`{"title":"Tivicast"}`)), &got); err != nil || got["title"] != "Tivicast" || got["profiles.main"] != "Principal" {
		t.Fatal(got, err)
	}
}

func containsHole(s string) bool {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == '{' && s[i+1] == '0' && s[i+2] == '}' {
			return true
		}
	}
	return false
}
