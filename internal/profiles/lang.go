package profiles

import (
	"embed"
	"encoding/json"
)

// Les phrases des profils, reprises du téléphone (plus celles que seul le PC dit), dans les 23 langues. Elles rejoignent
// celles de la fenêtre (GET /api/lang/{code}) sous « profiles. ».
//
//go:embed lang/*.json
var texts embed.FS

// WithTexts ajoute les phrases des profils au fichier d'une langue de la fenêtre (internal/lang). Une langue sans elles :
// celles de l'anglais.
func WithTexts(code string, window []byte) []byte {
	mine, err := texts.ReadFile("lang/" + code + ".json")
	if err != nil {
		mine, _ = texts.ReadFile("lang/en.json")
	}
	var all, add map[string]json.RawMessage
	if json.Unmarshal(window, &all) != nil || json.Unmarshal(mine, &add) != nil {
		return window
	}
	for k, v := range add {
		all[k] = v
	}
	b, err := json.Marshal(all)
	if err != nil {
		return window
	}
	return b
}
