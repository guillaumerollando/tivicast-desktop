package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

var errSame = errors.New("rien de changé")

// Accents : les couleurs proposées, celles du téléphone (Look.Accent, en minuscules) ; « amber », l'ambre d'origine.
var Accents = []string{"amber", "coral", "mint", "azure", "lavender", "rose", "flame", "turquoise", "gold"}

// Look : la personnalisation (couleur et noir intégral), la même sur ce PC et les téléphones reliés.
type Look struct {
	Accent string `json:"accent"`
	Oled   bool   `json:"oled"`
	At     int64  `json:"at"` // quand elle a été choisie (millisecondes depuis 1970), 0 : jamais
}

// Look rend la personnalisation de ce PC (« amber » si rien n'est choisi).
func (s *Store) Look() Look {
	c := s.Get()
	a := c.Accent
	if !slices.Contains(Accents, a) {
		a = "amber"
	}
	return Look{a, c.Oled, c.LookAt}
}

// SetLook : choisie dans la fenêtre. Sa date passe après toutes celles déjà vues, pour qu'elle gagne partout.
func (s *Store) SetLook(accent *string, oled *bool) error {
	return s.Update(func(c *Data) error {
		if accent != nil {
			c.Accent = *accent
		}
		if oled != nil {
			c.Oled = *oled
		}
		c.LookAt = max(time.Now().UnixMilli(), c.LookAt+1)
		return nil
	})
}

// LookFromPhone reprend celle d'un téléphone relié si elle est au moins aussi récente (le téléphone l'emporte à égalité,
// et quand aucun des deux n'a de date : c'est lui la référence). Une couleur inconnue ici (appli plus récente) laisse
// celle du PC. Rend vrai si quelque chose a changé.
func (s *Store) LookFromPhone(l Look) (bool, error) {
	changed := false
	err := s.Update(func(c *Data) error {
		if l.At < c.LookAt {
			return errSame // la sienne est plus ancienne : le téléphone reprendra celle du PC
		}
		if slices.Contains(Accents, l.Accent) && l.Accent != c.Accent && !(l.Accent == "amber" && c.Accent == "") {
			c.Accent, changed = l.Accent, true
		}
		if l.Oled != c.Oled {
			c.Oled, changed = l.Oled, true
		}
		if l.At != c.LookAt {
			c.LookAt, changed = l.At, true
		}
		if !changed {
			return errSame // rien à réécrire
		}
		return nil
	})
	if err == errSame {
		err = nil
	}
	return changed, err
}

// Read lit la configuration sans rien créer ni écrire (fenêtre, au démarrage) ; vide si elle manque ou est illisible.
func Read(dir string) Data {
	var d Data
	if b, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil {
		_ = json.Unmarshal(b, &d)
	}
	return d
}
