package control

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/watchlist"
)

// « À voir » : mis de côté dans la fenêtre, il arrive au téléphone relié ; retiré sur le téléphone, il quitte la fenêtre.
func TestAVoirFenetreEtTelephone(t *testing.T) {
	s, c, _ := start(t)
	before := get(t, c, "").Watchlist
	if code, body := send(t, c, "POST", "/api/watchlist", `{"entry":{"id":"movie:27205","title":"Inception","year":2010,"series":false,"type":"movie","tmdb":27205,"key":"m27205"},"on":true}`); code != 204 {
		t.Fatalf("ajout : %d %s", code, body)
	}
	if after := get(t, c, "").Watchlist; after == before {
		t.Fatal("l'état de la fenêtre n'a pas changé")
	}
	_, body := send(t, c, "GET", "/api/watchlist", "")
	var w struct{ List []watchlist.Entry }
	if json.Unmarshal([]byte(body), &w) != nil || len(w.List) != 1 || w.List[0].ID != "movie:27205" {
		t.Fatalf("liste de la fenêtre : %s", body)
	}

	phone := pairPhone(t, s)
	var back struct{ Lists map[string][]watchlist.Entry }
	if err := phone.Do("POST", "/v1/watchlist", map[string]any{"lists": map[string]any{}}, &back); err != nil {
		t.Fatal(err)
	}
	if l := back.Lists[""]; len(l) != 1 || l[0].Title != "Inception" {
		t.Fatalf("le téléphone ne reçoit pas la liste du PC : %+v", back.Lists)
	}
	// Retiré sur le téléphone, plus tard.
	gone := back.Lists[""][0]
	gone.Gone, gone.At = true, time.Now().UnixMilli()+1000
	if err := phone.Do("POST", "/v1/watchlist", map[string]any{"lists": map[string]any{"": []watchlist.Entry{gone}}}, &back); err != nil {
		t.Fatal(err)
	}
	if l := s.Engine.Watchlist.List(""); len(l) != 0 {
		t.Fatalf("toujours dans la fenêtre : %+v", l)
	}
}
