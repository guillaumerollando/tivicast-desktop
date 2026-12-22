package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/profiles"
)

// Les profils de la famille dans la fenêtre : le profil choisi sur ce PC, leur liste dans les réglages, le profil de chaque
// téléphone relié, et l'âge conseillé des titres pour les profils enfants.

// ProfilesState : ce que la fenêtre montre des profils.
type ProfilesState struct {
	List    []profiles.Profile        `json:"list"`    // profils ajoutés ; vide : pas de profils, rien ne change
	Main    profiles.Profile          `json:"main"`    // le profil de départ (nom vide : « Principal » ; couleur 0 : Tivicast)
	Colors  []int64                   `json:"colors"`  // couleurs qu'on peut choisir
	Current string                    `json:"current"` // profil choisi sur ce PC ; vide : celui de départ
	Ages    string                    `json:"ages"`    // change quand des âges conseillés arrivent
	Phones  map[string]profiles.Phone `json:"phones"`  // profil de chaque téléphone relié (choisi, ou demandé par ce PC)
}

func (s *Server) profilesState() ProfilesState {
	p := s.Engine.Profiles
	return ProfilesState{List: p.List(), Main: p.MainProfile(), Colors: profiles.Colors, Current: p.Current(), Ages: s.ageBook.Rev(), Phones: p.Phones()}
}

// fillAges demande à TMDB l'âge des titres reconnus qui n'en ont pas, s'il y a un profil enfant (comme le téléphone).
func (s *Server) fillAges() {
	if !s.Engine.Profiles.AnyKid() || s.titles == nil || !s.titles.Enabled() {
		return
	}
	lang := s.lang()
	list := []profiles.Title{}
	for _, m := range s.titles.Recognized(lang) {
		list = append(list, profiles.Title{ID: m.ID, Series: m.Series})
	}
	s.ageBook.Fill(context.Background(), list, func(ctx context.Context, t profiles.Title) (string, string, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return s.titles.Certs(ctx, lang, t.ID, t.Series)
	})
}

func profileError(err error) error {
	switch {
	case errors.Is(err, profiles.ErrUnknown):
		return apierr.NotFound
	case errors.Is(err, profiles.ErrInvalid):
		return apierr.BadRequest
	}
	return err
}

func (s *Server) profileRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	p := s.Engine.Profiles
	// L'âge conseillé de chaque titre, gardé avec les affiches.
	s.ageBook = profiles.OpenAges(filepath.Join(s.Engine.Config.Dir(), "affiches", "ages.json"))
	s.ageBook.OnChange = s.Engine.Touch
	type form struct {
		Name    string
		Age     *int // absent : adulte
		Unknown bool
		Color   int64 // 0 : la suivante (ajout), la même (modification), celle de Tivicast (profil de départ)
	}
	read := func(r *http.Request) (form, int, error) {
		var q form
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return q, 0, apierr.BadRequest
		}
		age := -1
		if q.Age != nil {
			age = *q.Age
		}
		return q, age, nil
	}
	// Les âges connus ; en demande d'autres en arrière-plan (la fenêtre relit quand « ages » change dans l'état).
	mux.HandleFunc("GET /api/profiles/ages", func(w http.ResponseWriter, _ *http.Request) {
		s.fillAges()
		answer(w, map[string]any{"ages": s.ageBook.All()})
	})
	do("POST /api/profiles", func(r *http.Request) error {
		q, age, err := read(r)
		if err != nil {
			return err
		}
		if _, err := p.Add(q.Name, age, q.Unknown, q.Color); err != nil {
			return profileError(err)
		}
		go s.fillAges()
		return nil
	})
	do("POST /api/profiles/{id}", func(r *http.Request) error {
		q, age, err := read(r)
		if err != nil {
			return err
		}
		if err := p.Edit(r.PathValue("id"), q.Name, age, q.Unknown, q.Color); err != nil {
			return profileError(err)
		}
		go s.fillAges()
		return nil
	})
	// Le profil de départ : nom (vide : « Principal »), couleur, enfant ; il ne se supprime pas.
	do("POST /api/main-profile", func(r *http.Request) error {
		q, age, err := read(r)
		if err != nil {
			return err
		}
		if err := p.Edit(profiles.Main, q.Name, age, q.Unknown, q.Color); err != nil {
			return profileError(err)
		}
		go s.fillAges()
		return nil
	})
	do("DELETE /api/profiles/{id}", func(r *http.Request) error { return profileError(p.Remove(r.PathValue("id"))) })
	// Le profil choisi sur ce PC (vide : celui de départ).
	do("POST /api/profile", func(r *http.Request) error {
		var q struct{ ID string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		return profileError(p.Switch(q.ID))
	})
	// Téléphone relié alors qu'un autre l'était déjà : lui créer son profil (Create, avec le formulaire d'un profil), et il
	// passe dessus ; sinon il garde le sien. Dans les deux cas, ce n'est plus proposé.
	do("POST /api/devices/{id}/offer", func(r *http.Request) error {
		var q struct {
			form
			Create bool
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		id := r.PathValue("id")
		if !slices.ContainsFunc(s.Engine.Config.Get().Devices, func(d config.Device) bool { return d.ID == id }) {
			return apierr.NotFound
		}
		if !q.Create {
			return profileError(p.Decline(id))
		}
		age := -1
		if q.Age != nil {
			age = *q.Age
		}
		if _, err := p.AddFor(id, q.Name, age, q.Unknown, q.Color); err != nil {
			return profileError(err)
		}
		go s.fillAges()
		return nil
	})
	// « Ce téléphone, c'est le profil X » : il passe sur ce profil (vide : celui de départ) au prochain échange.
	do("POST /api/devices/{id}/profile", func(r *http.Request) error {
		var q struct{ Profile string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		id := r.PathValue("id")
		for _, d := range s.Engine.Config.Get().Devices {
			if d.ID == id {
				return profileError(p.Ask(id, q.Profile))
			}
		}
		return apierr.NotFound
	})
}
