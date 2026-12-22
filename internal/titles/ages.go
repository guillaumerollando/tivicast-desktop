package titles

import (
	"context"
	"errors"
	"net/url"
	"strconv"
)

// Recognized rend les films et séries reconnus par TMDB, pour demander leur âge conseillé (profils enfants).
func (s *Store) Recognized(lang string) []Meta {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(lang)
	seen := map[[2]int]bool{}
	out := []Meta{}
	for _, k := range s.index {
		key := [2]int{k.ID, map[bool]int{true: 1}[k.Series]}
		if k.ID != 0 && !seen[key] {
			seen[key] = true
			out = append(out, k.Meta)
		}
	}
	return out
}

// Certs rend la classification d'âge d'un film ou d'une série dans le pays de la langue, et aux États-Unis.
func (s *Store) Certs(ctx context.Context, lang string, id int, series bool) (here, us string, err error) {
	if !s.Enabled() {
		return "", "", ErrOff
	}
	country := locales[lang][1]
	if country == "" {
		country = "US"
	}
	var a struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string
			Dates   []struct{ Certification string } `json:"release_dates"`
		}
	}
	path := "movie/" + strconv.Itoa(id) + "/release_dates"
	if series {
		path = "tv/" + strconv.Itoa(id) + "/content_ratings"
	}
	if err := s.get(ctx, path, url.Values{}, &a); errors.Is(err, errNotFound) {
		return "", "", nil // plus chez TMDB : âge inconnu
	} else if err != nil {
		return "", "", err
	}
	age := map[string]string{}
	for _, r := range a.Results {
		if r.Rating != "" {
			age[r.Country] = r.Rating
		}
		for _, x := range r.Dates {
			if x.Certification != "" && age[r.Country] == "" {
				age[r.Country] = x.Certification
			}
		}
	}
	return age[country], age["US"], nil
}
