package lang

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var hole = regexp.MustCompile(`\{\d\}`)

func holes(s string) string {
	l := hole.FindAllString(s, -1)
	sort.Strings(l)
	return strings.Join(l, "")
}

// Chaque langue a toutes les phrases, avec les mêmes valeurs à remplir.
func TestLangues(t *testing.T) {
	load := func(b []byte) (m map[string]any) {
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return
	}
	en := load(Raw("en"))
	list, _ := files.ReadDir(".")
	if len(list) != 23 {
		t.Error(len(list), "langues")
	}
	for _, f := range list {
		m := load(Raw(strings.TrimSuffix(f.Name(), ".json")))
		if len(m) != len(en) {
			t.Error(f.Name(), len(m), "phrases au lieu de", len(en))
		}
		for k, v := range en {
			switch w := m[k].(type) {
			case string:
				if s, ok := v.(string); !ok || w == "" || holes(s) != holes(w) {
					t.Error(f.Name(), k, w)
				}
			case map[string]any:
				if o, _ := w["other"].(string); o == "" {
					t.Error(f.Name(), k, "sans forme « other »")
				}
			default:
				t.Error(f.Name(), k, "manque")
			}
		}
	}
}

func TestSysteme(t *testing.T) {
	for in, want := range map[string]string{"fr_FR.UTF-8": "fr", "pt-PT": "pt", "zh_TW.UTF-8": "zh-TW", "zh-Hans-CN": "zh-CN", "zh-Hant-HK": "zh-TW", "in_ID": "id", "en": "en", "C.UTF-8": "", "fi-FI": "", "": "", "../x": ""} {
		if got := Match(in); got != want {
			t.Error(in, got)
		}
	}
	if s := Text("fr", "playing", "Dune"); !strings.HasSuffix(s, "Dune") {
		t.Error(s)
	}
}
