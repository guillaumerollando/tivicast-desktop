package titles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// La même clé que l'appli Android : publique volontairement (comme Kodi ou Jellyfin), pour que toute version construite
// depuis les sources l'ait. La variable TMDB_API_KEY la remplace.
const defaultKey = "ae132d1b142a59e71dc6fe9d87890b69"

var errNotFound = errors.New("inconnu de TMDB")

// locales : langue des textes et pays des âges conseillés.
var locales = map[string][2]string{"en": {"en-US", "US"}, "fr": {"fr-FR", "FR"}, "es": {"es-ES", "ES"}, "de": {"de-DE", "DE"}, "it": {"it-IT", "IT"},
	"nl": {"nl-NL", "NL"}, "pt": {"pt-BR", "BR"}, "cs": {"cs-CZ", "CZ"}, "id": {"id-ID", "ID"}, "pl": {"pl-PL", "PL"}, "ro": {"ro-RO", "RO"},
	"sv": {"sv-SE", "SE"}, "tr": {"tr-TR", "TR"}, "vi": {"vi-VN", "VN"}, "ru": {"ru-RU", "RU"}, "uk": {"uk-UA", "UA"}, "ar": {"ar-SA", "SA"},
	"hi": {"hi-IN", "IN"}, "th": {"th-TH", "TH"}, "ja": {"ja-JP", "JP"}, "ko": {"ko-KR", "KR"}, "zh-CN": {"zh-CN", "CN"}, "zh-TW": {"zh-TW", "TW"}}

// Mêmes codes que l'appli ; la fenêtre les traduit.
var genres = map[int]string{28: "action", 12: "adventure", 16: "animation", 35: "comedy", 80: "crime", 99: "documentary", 18: "drama",
	10751: "family", 14: "fantasy", 36: "history", 27: "horror", 10402: "music", 9648: "mystery", 10749: "romance", 878: "scifi",
	53: "thriller", 10752: "war", 37: "western", 10759: "action", 10762: "family", 10765: "scifi", 10768: "war"}

// Meta est ce que montre une affiche. ID vaut 0 si TMDB ne connaît pas ce titre.
type Meta struct {
	ID       int      `json:"id"`
	Series   bool     `json:"series,omitempty"`
	Title    string   `json:"title,omitempty"`
	Year     int      `json:"year,omitempty"`
	Poster   string   `json:"poster,omitempty"`
	Backdrop string   `json:"backdrop,omitempty"`
	Rating   float64  `json:"rating,omitempty"`
	Genres   []string `json:"genres,omitempty"`
}

// Person est un acteur, ou la personne qui a réalisé le film ou créé la série (Job).
type Person struct {
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Job   string `json:"job,omitempty"` // director, creator
	Photo string `json:"photo,omitempty"`
}

// Detail est la fiche complète d'un film ou d'une série.
type Detail struct {
	Meta
	Overview string   `json:"overview,omitempty"`
	Tagline  string   `json:"tagline,omitempty"`
	Logo     string   `json:"logo,omitempty"`
	Runtime  int      `json:"runtime,omitempty"` // minutes ; d'un épisode pour une série
	Age      string   `json:"age,omitempty"`
	Seasons  int      `json:"seasons,omitempty"`
	Episodes int      `json:"episodes,omitempty"`
	Cast     []Person `json:"cast,omitempty"`
}

// Episode d'une saison.
type Episode struct {
	Number   int    `json:"number"`
	Name     string `json:"name,omitempty"`
	Overview string `json:"overview,omitempty"`
	Still    string `json:"still,omitempty"`
	Runtime  int    `json:"runtime,omitempty"`
}

type image struct {
	Path string `json:"file_path"`
	Lang string `json:"iso_639_1"`
}

type apiGenre struct{ ID int }

// apiTitle : un film (title, release_date) ou une série (name, first_air_date), d'une recherche ou d'une fiche.
type apiTitle struct {
	ID            int
	Title, Name   string
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"`
	Released      string  `json:"release_date"`
	Aired         string  `json:"first_air_date"`
	Poster        string  `json:"poster_path"`
	Backdrop      string  `json:"backdrop_path"`
	Vote          float64 `json:"vote_average"`
	GenreIDs      []int   `json:"genre_ids"`
	Genres        []apiGenre
}

func (a apiTitle) meta(series bool) Meta {
	m := Meta{ID: a.ID, Series: series, Title: a.Title + a.Name, Poster: clean(a.Poster), Backdrop: clean(a.Backdrop), Rating: a.Vote}
	if d := a.Released + a.Aired; len(d) >= 4 {
		m.Year, _ = strconv.Atoi(d[:4])
	}
	for _, g := range a.Genres {
		a.GenreIDs = append(a.GenreIDs, g.ID)
	}
	for _, id := range a.GenreIDs {
		if g := genres[id]; g != "" && !contains(m.Genres, g) {
			m.Genres = append(m.Genres, g)
		}
	}
	return m
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func clean(p string) string { return strings.TrimPrefix(p, "/") }

func kind(series bool) string {
	if series {
		return "tv"
	}
	return "movie"
}

// get interroge TMDB. Les erreurs ne contiennent jamais l'adresse demandée : elle porte le titre du film.
func (s *Store) get(ctx context.Context, path string, q url.Values, out any) error {
	q.Set("api_key", s.key)
	r, err := http.NewRequestWithContext(ctx, "GET", s.base+"/3/"+path+"?"+q.Encode(), nil)
	if err != nil {
		return errors.New("demande impossible")
	}
	res, err := s.http.Do(r)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("TMDB : %s", res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out)
}

func (s *Store) search(ctx context.Context, title string, year int, series bool, locale string) ([]apiTitle, error) {
	q := url.Values{"query": {title}, "language": {locale}}
	if year > 0 {
		q.Set(map[bool]string{true: "first_air_date_year", false: "year"}[series], strconv.Itoa(year))
	}
	var r struct{ Results []apiTitle }
	err := s.get(ctx, "search/"+kind(series), q, &r)
	return r.Results, err
}

// identify cherche le film ou la série. TMDB répond presque toujours quelque chose : mieux vaut pas d'affiche qu'une fausse.
func (s *Store) identify(ctx context.Context, g Guess, lang string) (Meta, error) {
	if len([]rune(g.Title)) < 2 {
		return Meta{}, nil
	}
	loc := locales[lang][0]
	type try struct {
		title  string
		year   int
		locale string
	}
	tries := []try{}
	if g.Year > 0 {
		tries = append(tries, try{g.Title, g.Year, loc})
	}
	tries = append(tries, try{g.Title, 0, loc})
	if !g.Series && lang != "en" {
		tries = append(tries, try{g.Title, 0, "en-US"}) // titre anglais d'un film dont le titre original est dans une autre langue
	}
	for _, t := range tries {
		list, err := s.search(ctx, t.title, t.year, g.Series, t.locale)
		if err != nil {
			return Meta{}, err
		}
		if a := choose(g, list, t.year > 0); a != nil {
			if t.locale == loc {
				return a.meta(g.Series), nil
			}
			d, err := s.fetch(ctx, a.ID, g.Series, lang)
			if errors.Is(err, errNotFound) {
				return Meta{}, nil
			}
			return d.Meta, err
		}
	}
	if g.Year > 0 && !g.Series { // le nombre fait partie du titre : « Wonder Woman 1984 »
		return s.identify(ctx, Guess{Title: g.Title + " " + strconv.Itoa(g.Year)}, lang)
	}
	return Meta{}, nil
}

// choose garde le résultat qui correspond vraiment, ou rien.
func choose(g Guess, list []apiTitle, yearAsked bool) *apiTitle {
	want := fold(g.Title)
	var best *apiTitle
	score := 0.0
	for i := range list[:min(len(list), 10)] {
		a := &list[i]
		like := max(likeness(want, fold(a.Title+a.Name)), likeness(want, fold(a.OriginalTitle+a.OriginalName)))
		same := want == fold(a.Title+a.Name) || want == fold(a.OriginalTitle+a.OriginalName)
		m := a.meta(g.Series)
		off := 0
		if g.Year > 0 && m.Year > 0 {
			off = max(m.Year-g.Year, g.Year-m.Year)
		}
		ok := same && off <= 1
		if g.Year > 0 && !g.Series {
			// Un nom de fichier de film avec la bonne année : TMDB a pu le reconnaître par un titre d'un autre pays.
			ok = ok || off <= 1 && m.Year > 0 && (like >= .5 || g.release && yearAsked && off == 0)
		} else if g.Series {
			ok = off <= 1 && (same || like >= .5 || (g.Sure || g.release) && i == 0)
		}
		if !ok {
			continue
		}
		sc := like - float64(off)*.2 - float64(i)*.03
		if same {
			sc++
		}
		if best == nil || sc > score {
			best, score = a, sc
		}
	}
	return best
}

// fetch demande la fiche complète.
func (s *Store) fetch(ctx context.Context, id int, series bool, lang string) (Detail, error) {
	loc := locales[lang]
	ages := map[bool]string{true: "content_ratings", false: "release_dates"}[series]
	path := kind(series) + "/" + strconv.Itoa(id)
	var a struct {
		apiTitle
		Overview, Tagline string
		Runtime           int
		EpisodeRunTime    []int `json:"episode_run_time"`
		Seasons           int   `json:"number_of_seasons"`
		Episodes          int   `json:"number_of_episodes"`
		CreatedBy         []struct {
			Name  string
			Photo string `json:"profile_path"`
		} `json:"created_by"`
		Images  struct{ Logos, Backdrops []image }
		Credits struct {
			Cast []struct {
				Name, Character string
				Photo           string `json:"profile_path"`
			}
			Crew []struct {
				Name, Job string
				Photo     string `json:"profile_path"`
			}
		}
		Ratings struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Rating  string
			}
		} `json:"content_ratings"`
		Releases struct {
			Results []struct {
				Country string                           `json:"iso_3166_1"`
				Dates   []struct{ Certification string } `json:"release_dates"`
			}
		} `json:"release_dates"`
	}
	err := s.get(ctx, path, url.Values{"language": {loc[0]}, "append_to_response": {"images,credits," + ages},
		"include_image_language": {loc[0][:2] + ",null,en"}}, &a)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Meta: a.meta(series), Overview: a.Overview, Tagline: a.Tagline, Runtime: a.Runtime, Seasons: a.Seasons, Episodes: a.Episodes}
	if len(a.EpisodeRunTime) > 0 {
		d.Runtime = a.EpisodeRunTime[0]
	}
	if d.Overview == "" && lang != "en" { // mieux vaut un résumé en anglais que rien
		var e struct{ Overview string }
		if s.get(ctx, path, url.Values{"language": {"en-US"}}, &e) == nil {
			d.Overview = e.Overview
		}
	}
	d.Logo = pick(a.Images.Logos, loc[0][:2], "en", "")
	if b := pick(a.Images.Backdrops, ""); b != "" { // un fond sans texte
		d.Backdrop = b
	}
	age := map[string]string{}
	for _, r := range a.Ratings.Results {
		age[r.Country] = r.Rating
	}
	for _, r := range a.Releases.Results {
		for _, x := range r.Dates {
			if x.Certification != "" && age[r.Country] == "" {
				age[r.Country] = x.Certification
			}
		}
	}
	if d.Age = age[loc[1]]; d.Age == "" {
		d.Age = age["US"]
	}
	for _, p := range a.CreatedBy[:min(2, len(a.CreatedBy))] {
		d.Cast = append(d.Cast, Person{Name: p.Name, Job: "creator", Photo: clean(p.Photo)})
	}
	n := 0
	for _, p := range a.Credits.Crew {
		if p.Job == "Director" && !series && n < 2 {
			d.Cast = append(d.Cast, Person{Name: p.Name, Job: "director", Photo: clean(p.Photo)})
			n++
		}
	}
	for _, p := range a.Credits.Cast[:min(10, len(a.Credits.Cast))] {
		d.Cast = append(d.Cast, Person{Name: p.Name, Role: p.Character, Photo: clean(p.Photo)})
	}
	return d, nil
}

// pick prend la première image dans l'ordre des langues ("" : sans texte). Les dessins SVG sont laissés de côté.
func pick(l []image, langs ...string) string {
	for _, want := range langs {
		for _, i := range l {
			if i.Lang == want && !strings.HasSuffix(i.Path, ".svg") {
				return clean(i.Path)
			}
		}
	}
	return ""
}

func (s *Store) fetchSeason(ctx context.Context, id, n int, lang string) ([]Episode, error) {
	var a struct {
		Episodes []struct {
			Number         int `json:"episode_number"`
			Name, Overview string
			Still          string `json:"still_path"`
			Runtime        int
		}
	}
	if err := s.get(ctx, fmt.Sprintf("tv/%d/season/%d", id, n), url.Values{"language": {locales[lang][0]}}, &a); err != nil {
		return nil, err
	}
	out := []Episode{}
	for _, e := range a.Episodes {
		out = append(out, Episode{e.Number, e.Name, e.Overview, clean(e.Still), e.Runtime})
	}
	return out, nil
}

// API interroge TMDB pour un autre paquet (catalogue des services gratuits, internal/open), avec la même clé.
func (s *Store) API(ctx context.Context, path string, q url.Values, out any) error {
	if !s.Enabled() {
		return ErrOff
	}
	return s.get(ctx, path, q, out)
}

// Locale : la langue des textes de TMDB pour une langue de l'appli (« fr » → « fr-FR »), vide si elle n'en a pas.
func Locale(lang string) string { return locales[lang][0] }

// Country : le pays qui va d'habitude avec une langue (« fr » → « FR »).
func Country(lang string) string { return locales[lang][1] }

// Genre : le code d'un genre de TMDB (le même que l'appli), vide s'il n'est pas montré.
func Genre(id int) string { return genres[id] }
