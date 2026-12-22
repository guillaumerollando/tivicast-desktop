package engine

import (
	"testing"
)

// Le pack soutien n'est appris que d'un téléphone relié (PUT /v1/library) ; il reste ouvert tant qu'un téléphone
// encore relié l'a dit, et se referme quand le dernier qui l'a dit est oublié.
func TestPackDuTelephone(t *testing.T) {
	e, _, _ := start(t)
	if e.Pack.Unlocked() {
		t.Fatal("pack ouvert sans téléphone")
	}
	lib := func(pack any) map[string]any {
		m := map[string]any{"hash": "x", "accounts": []any{}, "hosts": []any{}, "files": []any{}}
		if pack != nil {
			m["pack"] = pack
		}
		return m
	}
	a := pair(t, e)
	if err := a.Do("PUT", "/v1/library", lib(true), nil); err != nil {
		t.Fatal(err)
	}
	if !e.Pack.Unlocked() {
		t.Fatal("pack pas ouvert par le téléphone")
	}
	// Une appli d'avant (sans « pack ») ne change rien.
	if err := a.Do("PUT", "/v1/library", lib(nil), nil); err != nil {
		t.Fatal(err)
	}
	if !e.Pack.Unlocked() {
		t.Fatal("pack refermé par un envoi sans « pack »")
	}
	b := pair(t, e)
	if err := b.Do("PUT", "/v1/library", lib(false), nil); err != nil {
		t.Fatal(err)
	}
	if !e.Pack.Unlocked() {
		t.Fatal("un autre téléphone sans pack l'a refermé")
	}
	// Le téléphone qui l'a acheté se délie : refermé.
	if err := a.Do("DELETE", "/v1/pair", nil, nil); err != nil {
		t.Fatal(err)
	}
	if e.Pack.Unlocked() {
		t.Fatal("pack toujours ouvert après l'oubli du téléphone")
	}
	// Sans clé valable, personne ne peut l'ouvrir.
	if err := a.Do("PUT", "/v1/library", lib(true), nil); err == nil || e.Pack.Unlocked() {
		t.Fatal("téléphone oublié écouté")
	}
}
