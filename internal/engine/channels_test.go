package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/channels"
)

// Un téléphone donne ses chaînes ; elles partent avec lui, et leur adresse n'est jamais écrite dans le journal.
func TestChainesDuTelephone(t *testing.T) {
	e, _, log := start(t)
	pc := pair(t, e)
	var r struct{ Hash string }
	if err := pc.Do("GET", "/v1/channels", nil, &r); err != nil || r.Hash != "" {
		t.Fatal(err, r)
	}
	l := channels.List{Hash: "h1"}
	for range 3 { // bien plus gros que les autres demandes
		l.Channels = append(l.Channels, channels.Channel{Name: "Arte", URL: "https://x.test/secret/" + strings.Repeat("a", 3000), Group: "Culture"})
	}
	for i := range 40 {
		l.Channels = append(l.Channels, channels.Channel{Name: "Autre", URL: "https://x.test/" + strings.Repeat("b", 1000+i)})
	}
	if err := pc.Do("PUT", "/v1/channels", l, nil); err != nil {
		t.Fatal(err)
	}
	if err := pc.Do("GET", "/v1/channels", nil, &r); err != nil || r.Hash != "h1" {
		t.Error(err, r)
	}
	if n, _ := e.Channels.State(); n != 41 {
		t.Error(n, "chaînes")
	}
	if strings.Contains(log.String(), "secret") {
		t.Error("adresse d'une chaîne dans le journal")
	}
	if err := pc.Do("POST", "/v1/play", map[string]string{"id": strings.Repeat("x", 20<<10)}, nil); err == nil {
		t.Error("les autres demandes doivent rester courtes")
	} else {
		code(t, err, apierr.BadRequest)
	}
	if err := e.RemoveDevice(e.Config.Get().Devices[0].ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.Channels.State(); n != 0 {
		t.Error("chaînes gardées après le retrait du téléphone")
	}
	if left, _ := filepath.Glob(filepath.Join(e.Config.Dir(), "chaines", "*.json")); len(left) > 0 {
		t.Error(left)
	}
}
