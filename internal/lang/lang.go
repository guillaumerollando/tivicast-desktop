// Package lang : les phrases du programme, un fichier par langue, les mêmes langues que l'appli mobile. « {0} » attend une
// valeur ; un objet donne les formes selon le nombre. Une seule langue est lue à la fois.
package lang

import (
	"embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed *.json
var files embed.FS

// Raw rend le fichier d'une langue, ou rien si elle n'est pas traduite.
func Raw(code string) []byte {
	b, _ := files.ReadFile(code + ".json")
	return b
}

// Match rend le code d'une langue traduite pour un réglage du système (« pt_BR.UTF-8 », « zh-Hant-HK »), ou rien.
func Match(system string) string {
	s := strings.ToLower(strings.ReplaceAll(system, "_", "-"))
	s, _, _ = strings.Cut(s, ".")
	base, rest, _ := strings.Cut(s, "-")
	switch base {
	case "zh":
		for _, t := range []string{"hant", "tw", "hk", "mo"} {
			if strings.Contains(rest, t) {
				return "zh-TW"
			}
		}
		return "zh-CN"
	case "in": // ancien code de l'indonésien
		base = "id"
	}
	if Raw(base) == nil {
		return ""
	}
	return base
}

var (
	mu    sync.Mutex
	code  string
	texts map[string]any
)

// Text rend une phrase simple, avec ses valeurs.
func Text(lang, key string, values ...string) string {
	mu.Lock()
	defer mu.Unlock()
	if texts == nil || code != lang {
		texts = nil
		_ = json.Unmarshal(Raw(lang), &texts)
		code = lang
	}
	s, _ := texts[key].(string)
	for i, v := range values {
		s = strings.ReplaceAll(s, "{"+string(rune('0'+i))+"}", v)
	}
	return s
}
