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
	if _, err := s.Add(" ", -1, false, 0); !errors.Is(err, ErrInvalid) {
		t.Fatal("nom vide accepté")
	}
	if _, err := s.Add("Léa", 9, false, 0); !errors.Is(err, ErrInvalid) {
		t.Fatal("âge hors liste accepté")
	}
	lea, err := s.Add("Léa", 10, true, 0)
	if err != nil || !lea.Kid() || !lea.Unknown || len(lea.ID) != 8 || lea.Color != colors[0] || lea.At == 0 {
		t.Fatal(lea, err)
	}
	papa, _ := s.Add("Papa qui a un prénom beaucoup trop long pour tenir", -1, true, 0)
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
	if err := s.Edit(lea.ID, "Léa", 12, false, 0); err != nil {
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
	if s.Remove(lea.ID) == nil || s.Edit(lea.ID, "x", -1, false, 0) == nil {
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
	lea, _ := s.Add("Léa", 10, false, 0)
	_ = s.Switch(lea.ID)
	lists := 0
	s.OnList = func() { lists++ }
	// Le téléphone apporte un profil et supprime Léa ; des entrées illisibles sont ignorées.
	all, _, changed := s.Merge([]Profile{{ID: "tel1", Name: "Max", Age: 16, Color: 0xFF81C784, At: 5}, {ID: lea.ID, Gone: true, At: 1},
		{ID: "../x", Name: "pirate"}, {ID: "vide", Name: "  "}}, nil)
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
	if _, _, changed := s.Merge(all, nil); changed || lists != 1 {
		t.Fatal("liste identique vue comme un changement")
	}
}

// Plusieurs téléphones : chacun son profil, celui qu'il a choisi ; le PC peut lui demander d'en changer.
func TestProfilDesTelephones(t *testing.T) {
	s, _, dir := open(t)
	lea, _ := s.Add("Léa", 10, false, 0)
	tom, _ := s.Add("Tom", -1, false, 0)
	lists := 0
	s.OnList = func() { lists++ }
	// Celui que le téléphone a choisi, sinon le profil de départ (téléphone d'avant les profils).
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
	// « A, c'est Tom » : demandé au téléphone (les téléphones sont prévenus), montré sur Tom tant qu'il n'y est pas passé.
	if err := s.Ask("a", tom.ID); err != nil || lists != 1 {
		t.Fatal(err, lists)
	}
	if w, ok := s.Asked("a"); !ok || w != tom.ID || s.Phones()["a"].Now() != tom.ID {
		t.Fatal("demande", w, ok)
	}
	if s.Ask("a", "inconnu") == nil {
		t.Fatal("profil inconnu demandé")
	}
	if ph := Open(dir, nil, nil).Phones()["a"]; !ph.Asked || ph.Want != tom.ID || ph.Chosen != lea.ID {
		t.Fatal("demande non gardée", ph)
	}
	// Pas encore passé : ses relevés restent ceux de Léa, la demande attend.
	if p, _ := s.ForPhone("a", lea.ID); p != lea.ID {
		t.Fatal(p)
	}
	if _, ok := s.Asked("a"); !ok {
		t.Fatal("demande oubliée trop tôt")
	}
	// Passé sur Tom : la demande est faite.
	if p, _ := s.ForPhone("a", tom.ID); p != tom.ID {
		t.Fatal(p)
	}
	if _, ok := s.Asked("a"); ok || s.Phones()["a"].Now() != tom.ID {
		t.Fatal("demande pas faite", s.Phones()["a"])
	}
	// Demander le profil où il est déjà : rien n'attend. Vers le profil de départ : possible.
	if err := s.Ask("a", tom.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Asked("a"); ok {
		t.Fatal("demande inutile")
	}
	if err := s.Ask("a", Main); err != nil {
		t.Fatal(err)
	}
	if w, ok := s.Asked("a"); !ok || w != Main {
		t.Fatal("vers le profil de départ", w, ok)
	}
	// Une demande vers un profil supprimé est oubliée.
	_ = s.Ask("b", lea.ID)
	_ = s.Remove(lea.ID)
	if _, ok := s.Asked("b"); ok {
		t.Fatal("demande vers un profil supprimé")
	}
	// Un téléphone resté sur un profil supprimé : ses relevés ne vont nulle part.
	if _, ok := s.ForPhone("c", lea.ID); ok {
		t.Fatal("relevés d'un profil supprimé repris")
	}
	s.Forget("a")
	if _, ok := s.Phones()["a"]; ok {
		t.Fatal("téléphone retiré gardé")
	}
}

// Le profil de départ se modifie comme les autres (nom, couleur, enfant), sans se supprimer ; il passe aux téléphones.
func TestProfilDeDepart(t *testing.T) {
	s, _, dir := open(t)
	if m := s.MainProfile(); m.Name != "" || m.Kid() || m.Color != 0 || m.ID != Main {
		t.Fatal("départ", m)
	}
	lists := 0
	s.OnList = func() { lists++ }
	if s.Edit(Main, "", 9, false, 0) == nil || s.Edit(Main, "", -1, false, 123) == nil {
		t.Fatal("âge ou couleur hors liste")
	}
	if err := s.Edit(Main, " Papa ", 12, true, Colors[2]); err != nil || lists != 1 {
		t.Fatal(err)
	}
	m := s.MainProfile()
	if m.Name != "Papa" || m.Age != 12 || !m.Unknown || m.Color != Colors[2] || m.At == 0 || !s.AnyKid() {
		t.Fatal(m)
	}
	if p, ok := s.Chosen(); ok || p.Age != 12 {
		t.Fatal("profil de départ choisi, enfant", p, ok)
	}
	if got := Open(dir, nil, nil).MainProfile(); got != m {
		t.Fatal("non gardé", got)
	}
	if s.Remove(Main) == nil || len(s.List()) != 0 {
		t.Fatal("profil de départ supprimé")
	}
	// Nom vide : de nouveau « Principal » ; couleur 0 : celle de Tivicast.
	if err := s.Edit(Main, "", -1, false, 0); err != nil || s.MainProfile().Name != "" || s.MainProfile().Color != 0 || s.AnyKid() {
		t.Fatal(err, s.MainProfile())
	}
	// Du téléphone : le plus récent gagne.
	old := Profile{Name: "Ancien", Age: -1, At: 1}
	if _, got, changed := s.Merge(nil, &old); changed || got.Name != "" {
		t.Fatal("plus ancien repris", got)
	}
	fresh := Profile{ID: "nimporte", Name: "Maman", Age: -1, Color: Colors[1], At: now() + 1000, Gone: true}
	if _, got, changed := s.Merge(nil, &fresh); !changed || got.Name != "Maman" || got.ID != Main || got.Gone {
		t.Fatal("plus récent", got)
	}
	// Une couleur choisie pour un profil ajouté.
	if p, err := s.Add("Zoé", -1, false, Colors[0]); err != nil || p.Color != Colors[0] {
		t.Fatal(p, err)
	}
	if err := s.Edit(s.List()[0].ID, "Zoé", -1, false, Colors[3]); err != nil || s.List()[0].Color != Colors[3] {
		t.Fatal(err)
	}
}

// Deuxième téléphone relié : proposer de lui créer son profil ; créé, il le reçoit ; refusé, plus proposé.
func TestProfilDuNouveauTelephone(t *testing.T) {
	s, _, dir := open(t)
	s.Paired("premier", 0)
	if s.Phones()["premier"].Offer {
		t.Fatal("proposé au premier téléphone")
	}
	s.Paired("deuxieme", 1)
	s.Paired("troisieme", 2)
	if !Open(dir, nil, nil).Phones()["deuxieme"].Offer {
		t.Fatal("proposition non gardée")
	}
	p, err := s.AddFor("deuxieme", "Léa", 10, false, 0)
	if err != nil || !p.Kid() {
		t.Fatal(p, err)
	}
	if ph := s.Phones()["deuxieme"]; ph.Offer || !ph.Asked || ph.Want != p.ID {
		t.Fatal("profil créé pas donné", ph)
	}
	if err := s.Decline("troisieme"); err != nil || s.Phones()["troisieme"].Offer {
		t.Fatal("refus", err)
	}
	if _, err := s.AddFor("troisieme", " ", -1, false, 0); !errors.Is(err, ErrInvalid) {
		t.Fatal("nom vide accepté", err)
	}
	var none *Store
	none.Paired("x", 3) // programme sans profils (tests de l'API)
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
