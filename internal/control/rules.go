package control

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/lang"
	"github.com/rollandostudio/tivicast-desktop/internal/rules"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// startRules lance les règles de rangement de l'onglet Dossiers (seulement les disques de ce PC). Elles tournent avec le
// programme qui partage, même fenêtre fermée.
func (s *Server) startRules(dir string) {
	e := s.Engine
	s.rules = rules.New(rules.Env{
		Dir: dir,
		Log: e.Log,
		Folders: func() []rules.Folder {
			var out []rules.Folder
			for _, f := range e.Config.Get().Folders {
				out = append(out, rules.Folder{ID: f.ID, Name: f.Name, Root: f.Path})
			}
			return out
		},
		Items: func() []catalog.Item { return e.Catalog.Since("", 0).Items },
		Move:  e.Catalog.Move,
		Seen: func(id string) (bool, time.Time) {
			h := e.History.Get(pcKey + id)
			return h.Finished(), time.UnixMilli(h.At)
		},
		Title: func(g titles.Guess) (titles.Meta, bool, bool) { return s.titles.Sure(g.Key) },
		Episode: func(ctx context.Context, show, season, episode int) (string, error) {
			list, err := s.titles.Season(ctx, s.lang(), show, season)
			if err != nil {
				return "", err
			}
			for _, ep := range list {
				if ep.Number == episode {
					return ep.Name, nil
				}
			}
			return "", nil
		},
		Alias: func(from, to string) { s.titles.Alias(s.lang(), from, to) },
		Busy:  s.playingFile,
		Text:  func(key string, v ...string) string { return lang.Text(s.lang(), key, v...) },
		Touch: e.Touch,
		Changed: func() (int64, <-chan struct{}) {
			return e.Changed()
		},
	})
	go s.rules.Run()
}

// playingFile : la vidéo est en cours de lecture sur la télé, ou servie à un téléphone ou une télé en ce moment.
func (s *Server) playingFile(id string, paths []string) bool {
	if now := s.tv.Now(); now != nil && now.Key == pcKey+id && now.State != tv.Stopped {
		return true
	}
	for _, g := range s.Engine.Media.Playing() {
		p := filepath.Join(g.Root, filepath.FromSlash(g.Path))
		for _, x := range paths {
			if strings.EqualFold(p, x) {
				return true
			}
		}
	}
	return false
}

func (s *Server) ruleRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	mux.HandleFunc("GET /api/rules", func(w http.ResponseWriter, _ *http.Request) { answer(w, s.rules.View()) })
	type ask struct {
		Folder string
		Rules  rules.Rules
		Only   string // aperçu d'une seule règle (seen, rename, series), avec les autres cochées
	}
	read := func(r *http.Request) (ask, error) {
		var q ask
		if json.NewDecoder(r.Body).Decode(&q) != nil || q.Folder == "" {
			return q, apierr.BadRequest
		}
		return q, nil
	}
	mux.HandleFunc("POST /api/rules/preview", func(w http.ResponseWriter, r *http.Request) {
		q, err := read(r)
		var p rules.Preview
		if err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			p, err = s.rules.PreviewOf(ctx, q.Folder, q.Rules, q.Only)
			cancel()
		}
		if err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, p)
	})
	do("POST /api/rules", func(r *http.Request) error {
		q, err := read(r)
		if err != nil {
			return err
		}
		return s.rules.Set(q.Folder, q.Rules)
	})
	do("POST /api/rules/undo/{id}", func(r *http.Request) error { return s.rules.Undo(r.PathValue("id")) })
}
