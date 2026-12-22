package control

import (
	"encoding/json"
	"net/http"
	"testing"
)

// Profil enfant : aucune source ouverte, à aucune page. Ni titres ni état, la page suivante n'est pas demandée et la
// recherche tapée n'interroge aucune source (comme les abonnements et les films libres).
func TestSourcesOuvertesEnfant(t *testing.T) {
	_, c, _ := start(t)
	if code, body := send(t, c, "POST", "/api/profiles", `{"name":"Léa","age":10}`); code >= 300 {
		t.Fatal(code, body)
	}
	id := get(t, c, "").Profiles.List[0].ID
	if code, body := send(t, c, "POST", "/api/profile", `{"id":"`+id+`"}`); code >= 300 {
		t.Fatal(code, body)
	}
	for _, code := range []string{"ARCHIVE", "PEERTUBE"} {
		if c, body := send(t, c, "POST", "/api/services/"+code, `{"on":true}`); c >= 300 {
			t.Fatal(c, body)
		}
	}
	_, body := send(t, c, "GET", "/api/services", "")
	var v struct {
		On     []string
		Titles []any
		State  []any
	}
	if json.Unmarshal([]byte(body), &v) != nil || len(v.On) != 2 || len(v.Titles) != 0 || len(v.State) != 0 {
		t.Error("profil enfant :", body)
	}
	if code, body := send(t, c, "POST", "/api/services/more", `{"sources":["ARCHIVE","PEERTUBE"]}`); code != http.StatusOK || body != `{"asked":false}`+"\n" && body != `{"asked":false}` {
		t.Error("suite demandée pour un enfant :", code, body)
	}
	var f struct{ Titles, Searched, Failed []string }
	if _, body := send(t, c, "GET", "/api/services/search?q=nosferatu", ""); json.Unmarshal([]byte(body), &f) != nil || len(f.Titles)+len(f.Searched)+len(f.Failed) != 0 {
		t.Error("recherche pour un enfant :", body)
	}
	if code, _ := send(t, c, "POST", "/api/services/more", `{"sources":["ARCHIVE"],"type":"tout"}`); code != http.StatusBadRequest {
		t.Error("type inconnu", code)
	}
}
