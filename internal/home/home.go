// Package home garde les réglages de « Mes favoris » de l'accueil : leur ordre, le nom, l'icône et la couleur choisis pour
// chacun, les favoris retirés sur ce PC et les suggestions écartées. Un seul fichier, accueil.json, dans le dossier de
// données. Lu et écrit par la fenêtre (GET/POST /api/home) et, pour les garder pareils sur le PC et le téléphone, par
// la liaison avec le téléphone (Load, Save, Update).
//
// Les clés des favoris sont celles du téléphone (Library.favOrder, orderedFavorites) :
//   - « f:<id> » dossier ou disque du réseau (sur le PC : l'id du disque dans /api/online, « n… »),
//   - « c:<id> » chaîne (id de /api/channels),
//   - « s:<adresse> » site (adresse de la page d'accueil gardée dans favoris-web.json),
//   - « a:<id> » ambiance.
package home

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// File est le nom du fichier dans le dossier de données.
const File = "accueil.json"

// Limites : ce que la fenêtre ou le téléphone peuvent envoyer au plus.
const (
	MaxKeys      = 2000
	MaxDismissed = 200
	MaxName      = 120
)

// Prefs : les réglages de « Mes favoris ».
type Prefs struct {
	Order     []string         `json:"order"`     // clés, de gauche à droite ; un favori absent un moment (disque éteint) y garde sa place
	Styles    map[string]Style `json:"styles"`    // nom, icône, couleur choisis (« Personnaliser », « Renommer »)
	Hidden    []string         `json:"hidden"`    // favoris retirés sur ce PC (chaînes, disques, ambiances venues d'ailleurs)
	Dismissed []string         `json:"dismissed"` // cartes « À découvrir » écartées (« free-tv », « free-films ») ; les sites le sont dans favoris-web
}

// Style : nom, icône (« folder », « movie », « series », « videos », « kids », « music », « photo », « sport », « star »,
// « ambiance », comme FolderStyle.icons du téléphone) et couleur (« #RRGGBB », la palette du téléphone). Vide : celui d'origine.
type Style struct {
	Name  string `json:"name,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Color string `json:"color,omitempty"`
}

var mu sync.Mutex

// Load lit les réglages du dossier de données dir (vides s'il n'y en a pas).
func Load(dir string) Prefs {
	mu.Lock()
	defer mu.Unlock()
	return load(dir)
}

func load(dir string) Prefs {
	p := Prefs{}
	if b, err := os.ReadFile(filepath.Join(dir, File)); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p.clean()
}

// Valid dit si des réglages reçus restent dans les limites.
func (p Prefs) Valid() bool {
	if len(p.Order) > MaxKeys || len(p.Styles) > MaxKeys || len(p.Hidden) > MaxKeys || len(p.Dismissed) > MaxDismissed {
		return false
	}
	for _, st := range p.Styles {
		if len(st.Icon) > 32 || len(st.Color) > 16 {
			return false
		}
	}
	return true
}

// clean : jamais de liste nulle (la fenêtre attend des tableaux), des noms raccourcis.
func (p Prefs) clean() Prefs {
	for _, l := range []*[]string{&p.Order, &p.Hidden, &p.Dismissed} {
		if *l == nil {
			*l = []string{}
		}
	}
	styles := map[string]Style{}
	for k, st := range p.Styles {
		if n := []rune(strings.TrimSpace(st.Name)); len(n) > MaxName {
			st.Name = string(n[:MaxName])
		}
		styles[k] = st
	}
	p.Styles = styles
	return p
}

// Save écrit les réglages (lisibles par l'utilisateur seul).
func Save(dir string, p Prefs) error {
	mu.Lock()
	defer mu.Unlock()
	return save(dir, p)
}

func save(dir string, p Prefs) error {
	b, err := json.MarshalIndent(p.clean(), "", " ")
	if err != nil {
		return err
	}
	return config.WriteFile(filepath.Join(dir, File), b)
}

// Update change les réglages d'un coup (lecture, changement, écriture), sans qu'un autre envoi s'intercale.
func Update(dir string, change func(*Prefs)) (Prefs, error) {
	mu.Lock()
	defer mu.Unlock()
	p := load(dir)
	change(&p)
	return p.clean(), save(dir, p)
}
