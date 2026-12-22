package control

import (
	"context"
	"errors"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// Tailles des images de TMDB données aux téléphones : la carte de « Reprendre » y fait 16:9 sur environ 660 points.
const (
	artWide = "w780"
	artTall = "w342"
)

// cardArt rend l'image de la carte « Reprendre » de cette vidéo telle que la fenêtre la dessine (frontend/library.js,
// goingCard), en adresse qu'un téléphone relié peut charger : l'image de fond TMDB du titre reconnu, sinon son affiche
// TMDB, sinon l'affiche de son abonnement ou l'image de sa source ouverte. Vide : la carte prend l'image du relevé (vidéo
// d'un site, lien), ou une image tirée du fichier (fichier de ce PC sans image TMDB : POST /v1/poster avec sa clé).
func (s *Server) cardArt(key string) string {
	e := s.Engine
	tmdb := func(m titles.Meta) string {
		if m.Backdrop != "" {
			return s.titles.URL(artWide, m.Backdrop)
		}
		if m.Poster != "" {
			return s.titles.URL(artTall, m.Poster)
		}
		return ""
	}
	known := func(g titles.Guess) (titles.Meta, bool) {
		m, ok := s.titles.Known(g.Key)
		return m, ok && m.ID != 0
	}
	if id, ok := strings.CutPrefix(key, pcKey); ok {
		it, _, err := e.Catalog.Find(id)
		if err != nil {
			return ""
		}
		if m, ok := known(titles.Parse(it.Path)); ok && m.Backdrop != "" {
			return s.titles.URL(artWide, m.Backdrop)
		}
		return "" // l'image tirée du fichier passe avant l'affiche
	}
	if id, ok := e.Online.ByKey(key); ok {
		c, ok := e.Online.CardOf(id)
		if !ok {
			return ""
		}
		if c.Guess != nil {
			// Comme la fenêtre : un fichier d'un disque réseau prend sa fiche TMDB, un film libre seulement celle d'un film.
			if m, ok := known(*c.Guess); ok && (c.File || !m.Series) {
				if a := tmdb(m); a != "" {
					return a
				}
			}
		}
		if strings.HasPrefix(c.Poster, "http") {
			return c.Poster
		}
		return ""
	}
	if id, ok := s.services.ByKey(key); ok {
		t, ok := s.services.Find(id)
		if !ok {
			return ""
		}
		if t.TMDB != 0 {
			if a := tmdb(titles.Meta{Poster: t.Poster, Backdrop: t.Backdrop}); a != "" {
				return a
			}
		}
		if strings.HasPrefix(t.Image, "http") {
			return t.Image
		}
	}
	return ""
}

var errNoStill = errors.New("pas un fichier de ce PC")

// cardStill rend l'image tirée d'un fichier de ce PC (« pc:<identifiant> »), celle de sa carte quand TMDB n'a pas
// d'image de fond.
func (s *Server) cardStill(ctx context.Context, key string) (string, error) {
	id, ok := strings.CutPrefix(key, pcKey)
	if !ok {
		return "", errNoStill
	}
	return s.thumbs.File(ctx, id)
}
