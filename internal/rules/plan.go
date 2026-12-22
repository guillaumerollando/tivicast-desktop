package rules

import (
	"context"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// plan : où une vidéo doit aller, et pourquoi.
type plan struct {
	item     catalog.Item
	toFolder string
	to       string // chemin dans toFolder
	kinds    []string
	rule     string // seen, rename, series, ou mixed si plusieurs
	seen     bool
	group    string // vidéos vues notées ensemble (une saison entière)
}

func dirOf(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}

func under(dir, top string) (rest string, ok bool) {
	if dir == top {
		return "", true
	}
	if r, ok := strings.CutPrefix(dir, top+"/"); ok {
		return r, true
	}
	return "", false
}

// plan calcule ce que les règles feraient des vidéos d'un dossier. preview : sans attendre la fin du générique.
func (s *Service) plan(ctx context.Context, f Folder, r Rules, local map[string]Folder, items []catalog.Item, preview bool) ([]plan, int) {
	s.mu.Lock()
	pinned := map[string]bool{}
	// Aperçu d'une règle pas encore active (ou d'un autre format) : l'activer vaudra aussi pour les vidéos remises en place
	// à la main avant (voir Set), l'aperçu les montre donc.
	old := s.data.Folders[f.ID]
	fresh := map[string]bool{"seen": preview && old.Seen == nil && r.Seen != nil, "series": preview && !old.Series && r.Series,
		"rename": preview && r.Rename != nil && (old.Rename == nil || old.Rename.Format != r.Rename.Format)}
	for k := range s.data.Pinned {
		if i := strings.LastIndexByte(k, '|'); i < 0 || !fresh[k[i+1:]] {
			pinned[k] = true
		}
	}
	s.mu.Unlock()
	mine := []catalog.Item{}
	for _, it := range items {
		if it.Folder == f.ID {
			mine = append(mine, it)
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].Path < mine[j].Path })
	guesses := map[string]titles.Guess{}
	for _, it := range mine {
		guesses[it.ID] = titles.Parse(it.Path)
	}
	seenDest, seenDir := f.ID, ""
	if r.Seen != nil {
		seenDir = r.Seen.Dir
		if r.Seen.Folder != "" {
			seenDest = r.Seen.Folder
		}
	}
	done := func(it catalog.Item) bool {
		ok, at := s.env.Seen(it.ID)
		return ok && (preview || time.Since(at) >= Quiet)
	}
	// Saisons entièrement vues, si l'utilisateur attend la fin de la saison.
	whole := map[string]bool{}
	if r.Seen != nil && r.Seen.Season {
		for _, it := range mine {
			if g := guesses[it.ID]; g.Series {
				k := season(g)
				if _, ok := whole[k]; !ok {
					whole[k] = true
				}
				whole[k] = whole[k] && done(it)
			}
		}
	}
	episodes := map[string]string{}
	var out []plan
	unsure := 0
	for _, it := range mine {
		g := guesses[it.ID]
		dir, name := dirOf(it.Path), path.Base(it.Path)
		base, sub := "", dir
		inSeen := false
		if r.Seen != nil && seenDest == f.ID {
			if rest, ok := under(dir, seenDir); ok {
				base, sub, inSeen = seenDir, rest, true
			}
		}
		p := plan{item: it, toFolder: f.ID}
		meta, fixed, known := s.env.Title(g)
		format := Spaces
		if r.Rename != nil {
			format = r.Rename.Format
		}
		if r.Series && g.Series && g.Sure && !pinned[it.ID+"|series"] {
			show := g.Title
			if known && meta.ID != 0 && meta.Series && sureShow(g, meta, fixed) {
				show = meta.Title
			}
			if dirName := styled(show, format); dirName != "" {
				if want := path.Join(dirName, styled(s.text("rules.seasonFolder", "Saison {0}", strconv.Itoa(g.Season)), format)); want != sub {
					sub = want
					p.kinds = append(p.kinds, "series")
				}
			}
		}
		if r.Rename != nil && !pinned[it.ID+"|rename"] {
			n, ok := s.newName(ctx, g, meta, fixed, known, format, path.Ext(name), episodes)
			if !ok {
				unsure++
			} else if n != name && valid(path.Join(sub, n), g, meta) {
				name = n
				p.kinds = append(p.kinds, "rename")
			} else if n != name {
				unsure++
			}
		}
		if r.Seen != nil && !inSeen && !pinned[it.ID+"|seen"] {
			now := done(it)
			if r.Seen.Season && g.Series {
				now = whole[season(g)]
				p.group = season(g)
			}
			if now {
				base, p.toFolder, p.seen = seenDir, seenDest, true
				p.kinds = append(p.kinds, "seen")
				if p.group == "" {
					p.group = it.ID
				}
			}
		}
		if len(p.kinds) == 0 {
			continue
		}
		p.to = path.Join(base, sub, name)
		if p.toFolder == f.ID && p.to == it.Path {
			continue
		}
		p.rule = p.kinds[0]
		if len(p.kinds) > 1 {
			p.rule = "mixed"
		}
		out = append(out, p)
	}
	return out, unsure
}

func season(g titles.Guess) string { return g.Key + "|" + strconv.Itoa(g.Season) }

// sureShow : la série reconnue est bien celle du nom de fichier.
func sureShow(g titles.Guess, m titles.Meta, fixed bool) bool {
	return fixed || fold(g.Title) == fold(m.Title) || g.Year != 0 && g.Year == m.Year
}

// newName : le nouveau nom d'une vidéo, seulement si elle est reconnue avec certitude. ok faux : laissée telle quelle.
func (s *Service) newName(ctx context.Context, g titles.Guess, m titles.Meta, fixed, known bool, format, ext string, cache map[string]string) (string, bool) {
	if !known || m.ID == 0 || m.Title == "" {
		return "", false
	}
	if !g.Series {
		// Un film : l'année du nom de fichier confirme celui trouvé, sinon il faut que l'utilisateur l'ait choisi.
		if m.Series || m.Year == 0 || !(fixed || g.Year != 0 && g.Year == m.Year) {
			return "", false
		}
		n := movieName(m.Title, m.Year, format)
		return n + ext, n != ""
	}
	if !g.Sure || !m.Series || !sureShow(g, m, fixed) || s.env.Episode == nil {
		return "", false
	}
	k := strconv.Itoa(m.ID) + "|" + strconv.Itoa(g.Season) + "|" + strconv.Itoa(g.Episode)
	t, ok := cache[k]
	if !ok {
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		var err error
		t, err = s.env.Episode(c, m.ID, g.Season, g.Episode)
		cancel()
		if err != nil {
			return "", false // hors ligne : on réessaiera
		}
		cache[k] = t
	}
	n := episodeName(m.Title, g.Season, g.Episode, t, format)
	return n + ext, n != ""
}

// valid : le nouveau nom se relit comme le même film ou le même épisode (sinon la vidéo perdrait sa fiche ailleurs, sur
// le téléphone par exemple).
func valid(rel string, g titles.Guess, m titles.Meta) bool {
	n := titles.Parse(rel)
	if g.Series {
		return n.Series && n.Season == g.Season && n.Episode == g.Episode
	}
	return !n.Series && n.Year == m.Year && fold(n.Title) == fold(m.Title)
}
