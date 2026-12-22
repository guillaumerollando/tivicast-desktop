package engine

import (
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/history"
	"github.com/rollandostudio/tivicast-desktop/internal/profiles"
)

// Les profils entre le PC et plusieurs téléphones : la liste dans les deux sens, l'historique de chaque profil, le
// téléphone qu'on met sur un profil depuis le PC, et le téléphone d'avant les profils qui ne voit que le profil de départ.
func TestProfilsAvecLesTelephones(t *testing.T) {
	e, _, _ := start(t)
	type reply struct {
		Profiles []profiles.Profile
		Main     profiles.Profile
		Profile  string
		Switch   *string
	}
	type hist struct {
		Entries []history.Entry `json:"entries"`
		Profile string          `json:"profile,omitempty"`
	}
	now := time.Now().UnixMilli()
	a, b, old := pair(t, e), pair(t, e), pair(t, e)

	// Le téléphone A apporte Léa (enfant) ; le PC ajoute Tom de son côté.
	tom, _ := e.Profiles.Add("Tom", -1, false, 0)
	var r reply
	if err := a.Do("POST", "/v1/profiles", map[string]any{"profiles": []map[string]any{{"id": "lea12345", "name": "Léa", "age": 10, "color": 0xFF4FC3F7, "at": now}},
		"current": "lea12345"}, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Profiles) != 2 || r.Profile != "lea12345" || r.Switch != nil {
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

	// « B, c'est Tom » depuis le PC : B est prévenu, et passe sur Tom au prochain échange ; d'ici là, ses relevés vont dans
	// le profil où il est (Léa), sans rien mêler.
	sub0, _, _, _ := e.Catalog.Hub.Subscribe(-1)
	if err := e.Profiles.Ask(b.Device, tom.ID); err != nil {
		t.Fatal(err)
	}
	next(t, sub0.C, "profiles_changed")
	e.Catalog.Hub.Unsubscribe(sub0)
	if err := b.Do("POST", "/v1/profiles", map[string]any{"profiles": []any{}, "current": profiles.Main}, &r); err != nil || r.Switch == nil || *r.Switch != tom.ID {
		t.Fatal("demande pas reçue", r, err)
	}
	r = reply{} // champs absents de la réponse : pas ceux de la précédente
	if err := b.Do("POST", "/v1/profiles", map[string]any{"profiles": []any{}, "current": tom.ID}, &r); err != nil || r.Switch != nil || r.Profile != tom.ID {
		t.Fatal("demande pas faite", r, err)
	}
	if err := b.Do("POST", "/v1/history", hist{Entries: []history.Entry{{Key: "pc:serie", Pos: 100, Dur: 2000, At: now}}, Profile: tom.ID}, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Entries) != 0 {
		t.Fatal("B sur Tom reçoit autre chose", back.Entries)
	}
	newer, _ := e.History.MergeFor(tom.ID, nil)
	if len(newer) != 1 || newer[0].Key != "pc:serie" {
		t.Fatal("Tom", newer)
	}
	// Le profil de départ, renommé et passé enfant sur le téléphone A : il arrive sur le PC et chez B.
	main := map[string]any{"name": "Papa", "age": 16, "color": profiles.Colors[1], "at": now + 5}
	if err := a.Do("POST", "/v1/profiles", map[string]any{"profiles": []any{}, "main": main, "current": "lea12345"}, &r); err != nil || r.Main.Name != "Papa" {
		t.Fatal(r, err)
	}
	if m := e.Profiles.MainProfile(); m.Name != "Papa" || m.Age != 16 || !e.Profiles.AnyKid() {
		t.Fatal(m)
	}
	if err := b.Do("POST", "/v1/profiles", map[string]any{"profiles": []any{}, "current": tom.ID}, &r); err != nil || r.Main.Name != "Papa" || r.Main.Age != 16 {
		t.Fatal("B", r.Main, err)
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

// Deux téléphones reliés au même PC, chacun son profil : chacun ne reçoit que l'historique (le « Reprendre ») du sien, la
// fenêtre montre celui du profil choisi sur le PC, et changer le profil d'un téléphone depuis le PC lui fait suivre
// l'autre historique. Le profil enfant et le profil de départ modifié arrivent à tous les téléphones.
func TestDeuxTelephones(t *testing.T) {
	e, _, _ := start(t)
	type reply struct {
		Profiles []profiles.Profile
		Main     profiles.Profile
		Profile  string
		Switch   *string
	}
	type hist struct {
		Entries []history.Entry `json:"entries"`
		Profile string          `json:"profile,omitempty"`
	}
	exchange := func(pc interface {
		Do(string, string, any, any) error
	}, current string) reply {
		t.Helper()
		var r reply
		if err := pc.Do("POST", "/v1/profiles", map[string]any{"profiles": []any{}, "current": current}, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	share := func(pc interface {
		Do(string, string, any, any) error
	}, profile string, sent ...history.Entry) []string {
		t.Helper()
		var back hist
		if err := pc.Do("POST", "/v1/history", hist{Entries: sent, Profile: profile}, &back); err != nil {
			t.Fatal(err)
		}
		keys := []string{}
		for _, x := range back.Entries {
			keys = append(keys, x.Key)
		}
		return keys
	}
	window := func() []string { // ce que montre « Reprendre » dans la fenêtre (GET /api/history lit History.All)
		keys := []string{}
		for _, h := range e.History.All() {
			keys = append(keys, h.Key)
		}
		return keys
	}
	now := time.Now().UnixMilli()
	lea, _ := e.Profiles.Add("Léa", 10, false, 0)
	tom, _ := e.Profiles.Add("Tom", -1, false, 0)
	a, b := pair(t, e), pair(t, e)
	if a.Device == b.Device {
		t.Fatal("même identité d'appareil")
	}
	// Le premier téléphone relié garde le profil de départ ; au deuxième, la fenêtre propose de lui créer son profil.
	if ph := e.Profiles.Phones(); ph[a.Device].Offer || !ph[b.Device].Offer {
		t.Fatal("proposition de profil", ph)
	}
	_ = e.Profiles.Decline(b.Device)

	// A est Léa (enfant, jusqu'à 10 ans), B est Tom : les deux reçoivent la liste avec l'âge de Léa.
	if r := exchange(a, lea.ID); r.Profile != lea.ID || len(r.Profiles) != 2 || r.Profiles[0].Age != 10 || r.Switch != nil {
		t.Fatal("A", r)
	}
	if r := exchange(b, tom.ID); r.Profile != tom.ID || r.Profiles[0].Age != 10 {
		t.Fatal("B", r)
	}
	// Chacun regarde quelque chose : rien ne passe chez l'autre.
	if got := share(a, lea.ID, history.Entry{Key: "pc:dessin-anime", Pos: 300, Dur: 1200, At: now}); len(got) != 0 {
		t.Fatal(got)
	}
	if got := share(b, tom.ID, history.Entry{Key: "pc:film-adulte", Pos: 900, Dur: 6000, At: now}); len(got) != 0 {
		t.Fatal("B reçoit l'historique de Léa", got)
	}
	// A, qui n'envoie rien, reçoit le sien (Léa), pas celui de Tom.
	if got := share(a, lea.ID); len(got) != 1 || got[0] != "pc:dessin-anime" {
		t.Fatal("A reçoit l'historique de Tom", got)
	}
	// La fenêtre : « Reprendre » du profil choisi sur le PC.
	if got := window(); len(got) != 0 {
		t.Fatal("profil de départ du PC", got)
	}
	_ = e.Profiles.Switch(lea.ID)
	if got := window(); len(got) != 1 || got[0] != "pc:dessin-anime" || e.History.Get("pc:dessin-anime").Resume() <= 0 {
		t.Fatal("Léa sur le PC", got)
	}
	_ = e.Profiles.Switch(tom.ID)
	if got := window(); len(got) != 1 || got[0] != "pc:film-adulte" {
		t.Fatal("Tom sur le PC", got)
	}
	// Les réglages du PC : qui est sur quel profil.
	if ph := e.Profiles.Phones(); ph[a.Device].Now() != lea.ID || ph[b.Device].Now() != tom.ID {
		t.Fatal(ph)
	}

	// Depuis le PC : « A, c'est Tom ». A le reçoit à son prochain échange, y passe, et reçoit le « Reprendre » de Tom.
	if err := e.Profiles.Ask(a.Device, tom.ID); err != nil {
		t.Fatal(err)
	}
	if ph := e.Profiles.Phones()[a.Device]; ph.Now() != tom.ID || !ph.Asked {
		t.Fatal("demande pas montrée", ph)
	}
	if r := exchange(a, lea.ID); r.Switch == nil || *r.Switch != tom.ID {
		t.Fatal("A ne reçoit pas la demande", r)
	}
	if r := exchange(a, tom.ID); r.Switch != nil || r.Profile != tom.ID {
		t.Fatal("A passé sur Tom", r)
	}
	if got := share(a, tom.ID); len(got) != 1 || got[0] != "pc:film-adulte" {
		t.Fatal("A sur Tom ne reçoit pas son historique", got)
	}
	if r := exchange(b, tom.ID); r.Switch != nil {
		t.Fatal("B reçoit la demande faite à A", r)
	}
	// B mis sur le profil de départ, devenu « Papa », enfant jusqu'à 16 ans, depuis la fenêtre.
	if err := e.Profiles.Edit(profiles.Main, "Papa", 16, false, profiles.Colors[3]); err != nil {
		t.Fatal(err)
	}
	if err := e.Profiles.Ask(b.Device, profiles.Main); err != nil {
		t.Fatal(err)
	}
	r := exchange(b, tom.ID)
	if r.Switch == nil || *r.Switch != profiles.Main || r.Main.Name != "Papa" || r.Main.Age != 16 || r.Main.Color != profiles.Colors[3] {
		t.Fatal("B", r)
	}
	if got := share(b, profiles.Main); len(got) != 0 {
		t.Fatal("profil de départ vide", got)
	}
	if ph := e.Profiles.Phones(); ph[b.Device].Now() != profiles.Main || ph[b.Device].Asked || ph[a.Device].Now() != tom.ID {
		t.Fatal(ph)
	}
	if r := exchange(a, tom.ID); r.Main.Name != "Papa" {
		t.Fatal("A ne reçoit pas le profil de départ", r.Main)
	}
}
