package home

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// SitesFile : les favoris du navigateur (sites et pages), dans le dossier de données.
const SitesFile = "favoris-web.json"

// MaxSites : au plus, dans les favoris du navigateur.
const MaxSites = 200

// Favorite : un site ou une page gardés dans les favoris du navigateur.
type Favorite struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Icon  string `json:"icon,omitempty"`  // logo déclaré par la page
	Image string `json:"image,omitempty"` // image de la page (affiche, vignette d'épisode)
}

var sitesMu sync.Mutex

// Sites lit les favoris du navigateur, le dernier ajouté en premier.
func Sites(dir string) []Favorite {
	sitesMu.Lock()
	defer sitesMu.Unlock()
	return readSites(dir)
}

func readSites(dir string) []Favorite {
	list := []Favorite{}
	if b, err := os.ReadFile(filepath.Join(dir, SitesFile)); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	return list
}

func writeSites(dir string, list []Favorite) error {
	if len(list) > MaxSites {
		list = list[:MaxSites]
	}
	b, _ := json.MarshalIndent(list, "", " ")
	return config.WriteFile(filepath.Join(dir, SitesFile), b) // adresses visitées : réservé à l'utilisateur
}

// homePaths : chemins d'une page d'accueil de site (HOME_PATHS du téléphone et du navigateur).
var homePaths = map[string]bool{"": true, "home": true, "accueil": true, "index.html": true, "index.php": true, "fr": true, "en": true,
	"de": true, "es": true, "it": true, "pt": true, "nl": true, "pl": true, "play": true, "replay": true}

// SitePage dit si l'adresse est l'accueil d'un site (un favori de « Mes favoris »), pas une page de série.
func SitePage(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return true
	}
	return homePaths[strings.ToLower(strings.Trim(u.Path, "/"))]
}

// SiteKey : la clé d'un site sur le téléphone (Bookmark.key, Episodes.seriesKey d'une page sans épisode).
func SiteKey(address string) string {
	u, _, _ := strings.Cut(address, "#")
	u, _, _ = strings.Cut(u, "?")
	if _, rest, ok := strings.Cut(u, "://"); ok {
		u = rest
	}
	return strings.ToLower(strings.TrimRight(strings.TrimPrefix(u, "www."), "/"))
}
