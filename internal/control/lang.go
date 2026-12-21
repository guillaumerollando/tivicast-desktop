package control

import "github.com/rollandostudio/tivicast-desktop/internal/lang"

// Lang rend la langue choisie, sinon celle du système si elle est traduite, sinon l'anglais.
func Lang(chosen string) string {
	for _, l := range []string{chosen, systemLang()} {
		if m := lang.Match(l); m != "" {
			return m
		}
	}
	return "en"
}
