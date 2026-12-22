package control

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/rules"
)

// De bout en bout : un film vu est rangé dans « Vus » par le programme, il reste dans le catalogue avec sa coche, et
// « Annuler » le remet à sa place.
func TestReglesDeRangement(t *testing.T) {
	rules.Quiet = 0
	s, c, dir := start(t)
	films := filepath.Join(dir, "films")
	if err := os.MkdirAll(films, 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	for name, size := range map[string]int{"Babylon (2022).mkv": 5000, "Babylon (2022).srt": 20} {
		p := filepath.Join(films, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, old, old)
	}
	if code, b := send(t, c, "POST", "/api/folders", `{"path":`+ruleQuote(films)+`}`); code != 204 {
		t.Fatal(code, b)
	}
	folder := s.Engine.Config.Get().Folders[0].ID
	var id string
	ruleWait(t, "film au catalogue", func() bool {
		for _, it := range s.Engine.Catalog.Since("", 0).Items {
			id = it.ID
			return true
		}
		return false
	})
	// Aperçu, sans rien toucher.
	code, b := send(t, c, "POST", "/api/rules/preview", `{"folder":"`+folder+`","rules":{"seen":{"dir":"Vus"}}}`)
	if code != 200 || strings.Contains(b, `"examples":[{`) { // pas encore vu : rien à ranger
		t.Fatal(code, b)
	}
	if code, b := send(t, c, "POST", "/api/rules", `{"folder":"`+folder+`","rules":{"seen":{"dir":"../dehors"}}}`); code != 400 {
		t.Fatal("dossier hors du partage accepté", code, b)
	}
	// La destination est un dossier choisi avec le sélecteur du système : dans un dossier partagé, jamais ailleurs.
	if code, b := send(t, c, "POST", "/api/rules", `{"folder":"`+folder+`","rules":{"seen":{"path":`+ruleQuote(dir)+`}}}`); code != 400 || !strings.Contains(b, "regle_hors_dossiers") {
		t.Fatal("destination hors des dossiers partagés acceptée", code, b)
	}
	if err := os.MkdirAll(filepath.Join(films, "Vus"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, b := send(t, c, "POST", "/api/rules", `{"folder":"`+folder+`","rules":{"seen":{"path":`+ruleQuote(filepath.Join(films, "Vus"))+`}}}`); code != 204 {
		t.Fatal(code, b)
	}
	if code, b := send(t, c, "POST", "/api/seen", `{"ids":["`+id+`"],"done":true}`); code != 204 {
		t.Fatal(code, b)
	}
	s.rules.Kick()
	ruleWait(t, "film rangé", func() bool {
		_, err := os.Stat(filepath.Join(films, "Vus", "Babylon (2022).srt"))
		return err == nil
	})
	ruleWait(t, "même identifiant au nouveau chemin", func() bool {
		it, _, err := s.Engine.Catalog.Find(id)
		return err == nil && it.Path == "Vus/Babylon (2022).mkv"
	})
	if !s.Engine.History.Get(pcKey + id).Finished() {
		t.Error("coche « vu » perdue")
	}
	_, b = send(t, c, "GET", "/api/rules", "")
	var v rules.View
	if err := json.Unmarshal([]byte(b), &v); err != nil || len(v.Actions) != 1 || !v.Folders[0].Local {
		t.Fatal(b)
	}
	if code, b := send(t, c, "POST", "/api/rules/undo/"+v.Actions[0].ID, ""); code != 204 {
		t.Fatal(code, b)
	}
	if _, err := os.Stat(filepath.Join(films, "Babylon (2022).mkv")); err != nil {
		t.Error("pas remis en place")
	}
	if code, _ := send(t, c, "POST", "/api/rules/undo/"+v.Actions[0].ID, ""); code != 409 {
		t.Error("annulé deux fois")
	}
}

func ruleQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func ruleWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("jamais arrivé :", what)
}
