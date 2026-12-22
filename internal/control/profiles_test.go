package control

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// Les profils dans la fenêtre : rien sans profil ; ajout d'un profil enfant, choix sur ce PC, profil d'un téléphone, phrases.
func TestProfilsFenetre(t *testing.T) {
	s, c, _ := start(t)
	st := get(t, c, "")
	if len(st.Profiles.List) != 0 || st.Profiles.Current != "" {
		t.Fatal("profils sans en avoir ajouté", st.Profiles)
	}
	if code, body := send(t, c, "POST", "/api/profiles", `{"name":"Léa","age":9}`); code != http.StatusBadRequest {
		t.Fatal("âge hors liste", code, body)
	}
	if code, body := send(t, c, "POST", "/api/profiles", `{"name":"Léa","age":10,"unknown":true}`); code >= 300 {
		t.Fatal(code, body)
	}
	st = get(t, c, "")
	if len(st.Profiles.List) != 1 || st.Profiles.List[0].Age != 10 || !st.Profiles.List[0].Unknown {
		t.Fatal(st.Profiles)
	}
	id := st.Profiles.List[0].ID
	hist := st.History
	if code, body := send(t, c, "POST", "/api/profile", `{"id":"`+id+`"}`); code >= 300 {
		t.Fatal(code, body)
	}
	if st = get(t, c, ""); st.Profiles.Current != id || st.History == hist {
		t.Fatal("profil choisi, ou historique pas relu", st.Profiles.Current)
	}
	if code, _ := send(t, c, "POST", "/api/profiles/"+id, `{"name":"Léa","age":12}`); code >= 300 {
		t.Fatal(code)
	}
	// Le profil d'un téléphone relié ; un téléphone inconnu, non.
	if code, _ := send(t, c, "POST", "/api/devices/tel/profile", `{"profile":"`+id+`"}`); code != http.StatusNotFound {
		t.Fatal("téléphone inconnu", code)
	}
	if err := s.Engine.Config.Update(func(d *config.Data) error { d.Devices = append(d.Devices, config.Device{ID: "tel"}); return nil }); err != nil {
		t.Fatal(err)
	}
	if code, body := send(t, c, "POST", "/api/devices/tel/profile", `{"profile":"`+id+`"}`); code >= 300 {
		t.Fatal(code, body)
	}
	if ph := get(t, c, "").Profiles.Phones["tel"]; !ph.Asked || ph.Want != id || ph.Now() != id {
		t.Fatal(ph)
	}
	// Le profil de départ se modifie aussi (nom, couleur, enfant), et ne se supprime pas.
	if code, body := send(t, c, "POST", "/api/main-profile", `{"name":"Papa","age":16,"color":4283215696}`); code != http.StatusBadRequest {
		t.Fatal("couleur hors liste", code, body)
	}
	if code, body := send(t, c, "POST", "/api/main-profile", `{"name":"Papa","age":16,"color":4283417591}`); code >= 300 {
		t.Fatal(code, body)
	}
	if st = get(t, c, ""); st.Profiles.Main.Name != "Papa" || st.Profiles.Main.Age != 16 || st.Profiles.Main.Color != 4283417591 || len(st.Profiles.Colors) != 7 {
		t.Fatal("profil de départ", st.Profiles.Main)
	}
	// Téléphone relié après un autre : lui créer son profil, qu'il reçoit ; ou refuser.
	if code, _ := send(t, c, "POST", "/api/devices/inconnu/offer", `{"create":false}`); code != http.StatusNotFound {
		t.Fatal("téléphone inconnu", code)
	}
	s.Engine.Profiles.Paired("tel", 1)
	if !get(t, c, "").Profiles.Phones["tel"].Offer {
		t.Fatal("proposition absente")
	}
	if code, body := send(t, c, "POST", "/api/devices/tel/offer", `{"create":true,"name":"Tom","color":4283417591}`); code >= 300 {
		t.Fatal(code, body)
	}
	st = get(t, c, "")
	tom := st.Profiles.List[len(st.Profiles.List)-1]
	if ph := st.Profiles.Phones["tel"]; ph.Offer || ph.Want != tom.ID || tom.Name != "Tom" || tom.Kid() {
		t.Fatal("profil du téléphone", ph, tom)
	}
	_ = s.Engine.Profiles.Remove(tom.ID)
	s.Engine.Profiles.Paired("tel", 1)
	if code, _ := send(t, c, "POST", "/api/devices/tel/offer", `{"create":false}`); code >= 300 || get(t, c, "").Profiles.Phones["tel"].Offer {
		t.Fatal("refus", code)
	}
		// Les âges : sans affiches demandées à TMDB, rien n'est demandé, la réponse est vide.
	if code, body := send(t, c, "GET", "/api/profiles/ages", ""); code != http.StatusOK || !strings.Contains(body, `"ages":{}`) {
		t.Fatal(code, body)
	}
	if code, _ := send(t, c, "DELETE", "/api/profiles/"+id, ""); code >= 300 {
		t.Fatal(code)
	}
	if st = get(t, c, ""); len(st.Profiles.List) != 0 || st.Profiles.Current != "" || st.Profiles.Phones["tel"].Asked {
		t.Fatal("suppression", st.Profiles)
	}
	// Les phrases des profils rejoignent celles de la fenêtre.
	_, body := send(t, c, "GET", "/api/lang/de", "")
	var m map[string]any
	if json.Unmarshal([]byte(body), &m) != nil || m["profiles.add"] == nil || m["title"] == nil {
		t.Fatal("phrases", len(m))
	}
}
