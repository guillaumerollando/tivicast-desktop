package control

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// L'écran Ambiance sans le pack soutien : refusé côté programme, pas seulement grisé ; ouvert par un téléphone relié.
func TestAmbianceSansPack(t *testing.T) {
	s, c, _ := start(t)
	state := func() (pack bool, presets int) {
		t.Helper()
		code, body := send(t, c, "GET", "/api/ambiance", "")
		if code != http.StatusOK {
			t.Fatalf("GET %d %s", code, body)
		}
		var d struct {
			Pack    bool
			Presets []any
		}
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			t.Fatal(err)
		}
		return d.Pack, len(d.Presets)
	}
	if p, _ := state(); p {
		t.Fatal("pack ouvert")
	}
	for _, q := range [][3]string{
		{"POST", "/api/ambiance/settings", `{"theme":"MINE"}`},
		{"POST", "/api/ambiance/presets", `{"name":"x"}`},
		{"POST", "/api/ambiance/radios", `{"name":"r","url":"http://r.test/"}`},
		{"POST", "/api/ambiance/music", `{"paths":["/a.mp3"]}`},
	} {
		if code, body := send(t, c, q[0], q[1], q[2]); code != http.StatusForbidden || !strings.Contains(body, "pack_soutien") {
			t.Fatalf("%s %s : %d %s", q[0], q[1], code, body)
		}
	}
	if code, body := send(t, c, "POST", "/api/ambiance/idea/MUSEUM-CLASSICAL", ""); code >= 300 {
		t.Fatalf("idée refusée : %d %s", code, body)
	}
	// Un téléphone relié dit avoir le pack (comme le ferait PUT /v1/library).
	e := s.Engine
	if err := e.Config.Update(func(d *config.Data) error { d.Devices = append(d.Devices, config.Device{ID: "tel"}); return nil }); err != nil {
		t.Fatal(err)
	}
	e.Pack.FromPhone("tel", true)
	if p, _ := state(); !p {
		t.Fatal("pack pas ouvert")
	}
	if code, body := send(t, c, "POST", "/api/ambiance/presets", `{"name":"x"}`); code >= 300 {
		t.Fatalf("garder refusé avec le pack : %d %s", code, body)
	}
	if _, n := state(); n != 1 {
		t.Fatal("ambiance gardée absente")
	}
	if err := e.RemoveDevice("tel"); err != nil {
		t.Fatal(err)
	}
	if p, n := state(); p || n != 0 {
		t.Fatal("pack toujours ouvert, ou ambiances gardées montrées, après l'oubli")
	}
}
