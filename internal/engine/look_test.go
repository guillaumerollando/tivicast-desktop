package engine

import (
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// La personnalisation entre le PC et ses téléphones : celle du téléphone passe au PC (même sans date, c'est la
// référence), la plus récente gagne dans les deux sens, un choix du PC prévient les téléphones, et une couleur
// inconnue laisse celle du PC.
func TestPersonnalisationAvecLesTelephones(t *testing.T) {
	e, _, _ := start(t)
	a, b := pair(t, e), pair(t, e)
	var r config.Look

	// Téléphone d'avant la date : ses choix passent quand même au PC qui n'a rien choisi.
	if err := a.Do("POST", "/v1/look", config.Look{Accent: "mint", Oled: true}, &r); err != nil {
		t.Fatal(err)
	}
	if r != (config.Look{Accent: "mint", Oled: true}) || e.Config.Look() != r {
		t.Fatal("pas repris du téléphone", r)
	}

	// Le PC choisit : sa date passe devant, les téléphones sont prévenus, B (plus ancien) reprend celle du PC.
	sub, _, _, _ := e.Catalog.Hub.Subscribe(-1)
	defer e.Catalog.Hub.Unsubscribe(sub)
	azure := "azure"
	if err := e.Config.SetLook(&azure, nil); err != nil {
		t.Fatal(err)
	}
	e.API.LookChanged()
	next(t, sub.C, "look_changed")
	pc := e.Config.Look()
	if pc.Accent != "azure" || !pc.Oled || pc.At == 0 {
		t.Fatal(pc)
	}
	if err := b.Do("POST", "/v1/look", config.Look{Accent: "rose", At: pc.At - 1}, &r); err != nil || r != pc {
		t.Fatal("le plus ancien a gagné", r, err)
	}

	// B change ensuite sur le téléphone : le PC la reprend et prévient les autres.
	later := time.Now().UnixMilli() + 1000
	if err := b.Do("POST", "/v1/look", config.Look{Accent: "gold", Oled: false, At: later}, &r); err != nil {
		t.Fatal(err)
	}
	if r != (config.Look{Accent: "gold", At: later}) || e.Config.Look() != r {
		t.Fatal("pas repris de B", r)
	}
	next(t, sub.C, "look_changed")

	// Même envoi une deuxième fois : rien ne change (pas de nouvel événement à attendre).
	if ch, err := e.Config.LookFromPhone(r); ch || err != nil {
		t.Fatal("changé pour rien", err)
	}

	// Couleur d'une appli plus récente : le PC garde la sienne, prend le reste.
	if err := a.Do("POST", "/v1/look", config.Look{Accent: "neon", Oled: true, At: later + 1}, &r); err != nil {
		t.Fatal(err)
	}
	if r.Accent != "gold" || !r.Oled || r.At != later+1 {
		t.Fatal(r)
	}
}
