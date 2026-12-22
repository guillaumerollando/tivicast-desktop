package rules

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// Double : le même film (ou le même épisode) en plusieurs fichiers. Seulement signalé : rien n'est jamais supprimé.
type Double struct {
	Title   string       `json:"title"`
	Year    int          `json:"year,omitempty"`
	Episode string       `json:"episode,omitempty"` // S01E02
	Files   []DoubleFile `json:"files"`
}

// DoubleFile : un des fichiers, avec de quoi choisir lequel garder.
type DoubleFile struct {
	ID      string `json:"id"`
	Folder  string `json:"folder"` // nom du dossier partagé
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Quality string `json:"quality,omitempty"` // 2160p, 1080p, 720p… lu dans le nom
}

var reQuality = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(2160p|4k|uhd|1080p|1080i|720p|576p|480p)(?:[^a-z0-9]|$)`)

func quality(name string) string {
	m := reQuality.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	q := strings.ToLower(m[1])
	if q == "4k" || q == "uhd" {
		q = "2160p"
	}
	return q
}

// doubles : seulement les films reconnus (même fiche TMDB), dans les dossiers où l'utilisateur l'a demandé ; les autres
// fichiers du même film, ailleurs sur ce PC, sont montrés avec.
func (s *Service) doubles(items []catalog.Item, local map[string]Folder, asked map[string]bool) []Double {
	out := []Double{}
	if len(asked) == 0 {
		return out
	}
	groups := map[string]*Double{}
	wanted := map[string]bool{}
	var keys []string
	for _, it := range items {
		f, ok := local[it.Folder]
		if !ok {
			continue
		}
		g := titles.Parse(it.Path)
		m, _, known := s.env.Title(g)
		if !known || m.ID == 0 || g.Series && !g.Sure {
			continue
		}
		k := strconv.Itoa(m.ID)
		d := Double{Title: m.Title, Year: m.Year}
		if g.Series {
			code := "S" + two(g.Season) + "E" + two(g.Episode)
			k += "|" + code
			d.Episode, d.Year = code, 0
		} else if m.Series {
			continue
		}
		if groups[k] == nil {
			groups[k] = &d
			keys = append(keys, k)
		}
		groups[k].Files = append(groups[k].Files, DoubleFile{ID: it.ID, Folder: f.Name, Path: it.Path, Size: it.Size, Quality: quality(path.Base(it.Path))})
		if asked[it.Folder] {
			wanted[k] = true
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if d := groups[k]; wanted[k] && len(d.Files) > 1 {
			sort.Slice(d.Files, func(i, j int) bool { return d.Files[i].Size > d.Files[j].Size })
			out = append(out, *d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return fold(out[i].Title) < fold(out[j].Title) })
	return out
}

func two(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}
