package engine

import (
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/history"
	"github.com/rollandostudio/tivicast-desktop/internal/profiles"
)

// Les profils entre le PC et plusieurs téléphones : la liste dans les deux sens, l'historique de chaque profil, le
// téléphone fixé à un profil, et le téléphone d'avant les profils qui ne voit que le profil de départ.
func TestProfilsAvecLesTelephones(t *testing.T) {
	e, _, _ := start(t)
	type reply struct {
		Profiles []profiles.Profile
		Profile  string
		Pinned   bool
	}
	type hist struct {
		Entries []history.Entry `json:"entries"`
		Profile string          `json:"profile,omitempty"`
	}
	now := time.Now().UnixMilli()
	a, b, old := pair(t, e), pair(t, e), pair(t, e)

	// Le téléphone A apporte Léa (enfant) ; le PC ajoute Tom de son côté.
	tom, _ := e.Profiles.Add("Tom", -1, false)
	var r reply
	if err := a.Do("POST", "/v1/profiles", map[string]any{"profiles": []map[string]any{{"id": "lea12345", "name": "Léa", "age": 10, "color": 0xFF4FC3F7, "at": now}},
		"current": "lea12345"}, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Profiles) != 2 || r.Profile != "lea12345" || r.Pinned {
		t.Fatal(r)
	}
	if l := e.Profiles.List(); len(l) != 2 || l[1].ID != "lea12345" || !l[1].Kid() {
		t.Fatal(l)
	}

	// A sur Léa, B sur le profil de départ, l'ancien sans profil : trois historiques bien séparés.
	var back hist
	if err := a.Do("POST", "/v1/history", hist{Entries: []history.Entry{{Key: "pc:dessin-anime", Pos: 300, Dur: 1200, At: now}}, Profile: "lea12345"}, &back); err != nil {
		t.Fatal(err)
	}
	if err := old.Do("POST", "/v1/history", hist{Entries: []history.Entry{{Key: "pc:film-adulte", Pos: 600, Dur: 6000, At: now}}}, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Entries) != 0 {
		t.Fatal("l'ancien téléphone voit l'historique de Léa", back.Entries)
	}
	if err := b.Do("POST", "/v1/history", hist{}, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Entries) != 1 || back.Entries[0].Key != "pc:film-adulte" {
		t.Fatal("B sur le profil de départ", back.Entries)
	}
	// La fenêtre du PC : le profil de départ, puis Léa.
	if e.History.Get("pc:film-adulte").Pos != 600 || e.History.Get("pc:dessin-anime").Pos != 0 {
		t.Fatal("profil de départ du PC")
	}
	if err := e.Profiles.Switch("lea12345"); err != nil {
		t.Fatal(err)
	}
	if e.History.Get("pc:dessin-anime").Pos != 300 || e.History.Get("pc:film-adulte").Pos != 0 {
		t.Fatal("Léa sur le PC")
	}

	// « Ce téléphone, c'est le profil de Tom » : B va dans Tom, quel que soit son propre choix.
	if err := e.Profiles.Pin(b.Device, true, tom.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.Do("POST", "/v1/history", hist{Entries: []history.Entry{{Key: "pc:serie", Pos: 100, Dur: 2000, At: now}}, Profile: "lea12345"}, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Entries) != 0 {
		t.Fatal("B fixé à Tom reçoit Léa", back.Entries)
	}
	if err := b.Do("POST", "/v1/profiles", map[string]any{"profiles": []any{}, "current": "lea12345"}, &r); err != nil || r.Profile != tom.ID || !r.Pinned {
		t.Fatal(r, err)
	}
	newer, _ := e.History.MergeFor(tom.ID, nil)
	if len(newer) != 1 || newer[0].Key != "pc:serie" {
		t.Fatal("Tom", newer)
	}

	// Léa supprimée sur le PC : partout (A la reçoit « gone »), le PC revient au profil de départ.
	sub, _, _, _ := e.Catalog.Hub.Subscribe(-1)
	defer e.Catalog.Hub.Unsubscribe(sub)
	if err := e.Profiles.Remove("lea12345"); err != nil {
		t.Fatal(err)
	}
	next(t, sub.C, "profiles_changed")
	if e.Profiles.Current() != profiles.Main || e.History.Here() != profiles.Main {
		t.Fatal("PC resté sur Léa")
	}
	if err := a.Do("POST", "/v1/profiles", map[string]any{"profiles": []map[string]any{{"id": "lea12345", "name": "Léa", "age": 10, "color": 1, "at": now}},
		"current": "lea12345"}, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Profiles) != 2 || !r.Profiles[1].Gone || len(e.Profiles.List()) != 1 {
		t.Fatal("suppression pas passée", r.Profiles)
	}
	// A n'est pas encore revenu sur le profil de départ : ses relevés de Léa ne vont nulle part.
	if err := a.Do("POST", "/v1/history", hist{Entries: []history.Entry{{Key: "pc:x", Pos: 50, Dur: 100, At: now}}, Profile: "lea12345"}, &back); err != nil || len(back.Entries) != 0 {
		t.Fatal(back, err)
	}
	if newer, _ := e.History.Merge(nil); len(newer) != 1 {
		t.Fatal("relevés d'un profil supprimé repris", newer)
	}
}
