package subs

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"

	"github.com/rollandostudio/tivicast-desktop/internal/inside"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// Segment est un passage à sauter (bouton « Passer l'intro », « Passer le récap », « Passer le générique ») : intro,
// recap ou credits ; End 0 : jusqu'à la fin de la vidéo. En secondes.
type Segment struct {
	Kind  string  `json:"kind"`
	Start float64 `json:"start"`
	End   float64 `json:"end,omitempty"`
}

var (
	reIntro   = regexp.MustCompile(`(?i)^(op|op\s*\d+|opening|intro|introduction|générique( de début)?|generique( de debut)?|title sequence|main title)$`)
	reCredits = regexp.MustCompile(`(?i)^(ed|ed\s*\d+|ending|outro|credits|end credits|générique( de fin)?|generique( de fin)?|fin)$`)
	reRecap   = regexp.MustCompile(`(?i)^(recap|résumé|resume|previously|précédemment|precedemment|avant\s*-?\s*première|preview|next episode|aperçu|apercu)$`)
)

// Skips trouve les passages à sauter d'une vidéo, comme le téléphone (Skips.kt), dans l'ordre : les chapitres du fichier
// (MKV : « Opening », « Ending »…), TheIntroDB (séries, d'après l'identifiant IMDb), AniSkip (animés, d'après
// l'identifiant MyAnimeList trouvé par Kitsu), retenu seulement si la durée de l'épisode concorde. duration : 0 si inconnue.
func (f *Finder) Skips(ctx context.Context, chapters []inside.Chapter, g titles.Guess, duration float64) []Segment {
	if s := fromChapters(chapters); len(s) > 0 {
		return s
	}
	if !g.Series || g.Season <= 0 || g.Episode <= 0 || len([]rune(g.Title)) < 2 {
		return nil
	}
	if s := f.introDB(ctx, g); len(s) > 0 {
		return s
	}
	return f.aniSkip(ctx, g, duration)
}

func fromChapters(ch []inside.Chapter) []Segment {
	var out []Segment
	for i, c := range ch {
		kind := ""
		switch {
		case reIntro.MatchString(c.Name):
			kind = "intro"
		case reCredits.MatchString(c.Name):
			kind = "credits"
		case reRecap.MatchString(c.Name):
			kind = "recap"
		default:
			continue
		}
		end := c.End
		if end == 0 && i+1 < len(ch) {
			end = ch[i+1].Start
		}
		out = append(out, Segment{kind, c.Start, end})
	}
	return out
}

func (f *Finder) introDB(ctx context.Context, g titles.Guess) []Segment {
	m, ok := f.IMDb(ctx, g)
	if !ok {
		return nil
	}
	var r map[string][]struct {
		Start *int64 `json:"start_ms"`
		End   *int64 `json:"end_ms"`
	}
	u := fmt.Sprintf("%s/v2/media?imdb_id=%s&season=%d&episode=%d", or(f.IntroDB, "https://api.theintrodb.org"), url.QueryEscape(m.ID), g.Season, g.Episode)
	if f.get(ctx, u, &r) != nil {
		return nil
	}
	var out []Segment
	for _, k := range [][2]string{{"recap", "recap"}, {"intro", "intro"}, {"credits", "credits"}} {
		for _, s := range r[k[0]] {
			if s.Start == nil || *s.Start < 0 {
				continue
			}
			x := Segment{Kind: k[1], Start: float64(*s.Start) / 1000}
			if s.End != nil {
				x.End = float64(*s.End) / 1000
			}
			out = append(out, x)
		}
	}
	return out
}

func (f *Finder) malID(ctx context.Context, g titles.Guess) (int64, bool) {
	queries := []string{g.Title}
	if g.Season > 1 {
		queries = []string{fmt.Sprintf("%s Season %d", g.Title, g.Season), fmt.Sprintf("%s %d", g.Title, g.Season)}
	}
	for _, q := range queries {
		var r struct {
			Data []struct {
				Attributes struct {
					Canonical   string          `json:"canonicalTitle"`
					Titles      json.RawMessage `json:"titles"`
					Abbreviated json.RawMessage `json:"abbreviatedTitles"`
				} `json:"attributes"`
			} `json:"data"`
			Included []struct {
				Attributes struct {
					Site string `json:"externalSite"`
					ID   string `json:"externalId"`
				} `json:"attributes"`
			} `json:"included"`
		}
		u := or(f.KitsuAPI, "https://kitsu.io") + "/api/edge/anime?filter%5Btext%5D=" + url.QueryEscape(q) + "&page%5Blimit%5D=1&include=mappings"
		if f.get(ctx, u, &r) != nil || len(r.Data) == 0 {
			continue
		}
		a := r.Data[0].Attributes
		if !Similar(g.Title, a.Canonical) && !Similar(g.Title, string(a.Titles)) && !Similar(g.Title, string(a.Abbreviated)) {
			continue
		}
		for _, i := range r.Included {
			if i.Attributes.Site == "myanimelist/anime" {
				if n, err := strconv.ParseInt(i.Attributes.ID, 10, 64); err == nil {
					return n, true
				}
			}
		}
	}
	return 0, false
}

func (f *Finder) aniSkip(ctx context.Context, g titles.Guess, duration float64) []Segment {
	mal, ok := f.malID(ctx, g)
	if !ok {
		return nil
	}
	var r struct {
		Found   bool `json:"found"`
		Results []struct {
			Type     string  `json:"skipType"`
			Length   float64 `json:"episodeLength"`
			Interval struct {
				Start float64 `json:"startTime"`
				End   float64 `json:"endTime"`
			} `json:"interval"`
		} `json:"results"`
	}
	u := fmt.Sprintf("%s/v2/skip-times/%d/%d?types=op&types=ed&types=recap&types=mixed-op&types=mixed-ed&episodeLength=%.3f",
		or(f.AniSkip, "https://api.aniskip.com"), mal, g.Episode, duration)
	if f.get(ctx, u, &r) != nil || !r.Found {
		return nil
	}
	var out []Segment
	for _, x := range r.Results {
		// Durée trop différente : sans doute une autre version, ou un autre animé du même nom.
		if duration > 0 && x.Length > 0 && math.Abs(x.Length-duration) > 45 {
			continue
		}
		kind := map[string]string{"op": "intro", "mixed-op": "intro", "ed": "credits", "mixed-ed": "credits", "recap": "recap"}[x.Type]
		if kind != "" {
			out = append(out, Segment{kind, x.Interval.Start, x.Interval.End})
		}
	}
	return out
}
