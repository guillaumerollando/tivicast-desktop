package control

import "strings"

// Lang rend la langue choisie, sinon celle du système si elle est traduite, sinon l'anglais.
func Lang(chosen string) string {
	for _, l := range []string{chosen, systemLang()} {
		if len(l) >= 2 {
			if _, ok := Texts[strings.ToLower(l[:2])]; ok {
				return strings.ToLower(l[:2])
			}
		}
	}
	return "en"
}
