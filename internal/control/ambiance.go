package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rollandostudio/tivicast-desktop/frontend"
	"github.com/rollandostudio/tivicast-desktop/internal/ambiance"
	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/lang"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// L'Ambiance (internal/ambiance) branchée sur la fenêtre et sur les télés : ses réglages, son lancement, sa radio,
// l'aperçu de ce qui passe, et le téléchargement de FFmpeg (seulement après « Télécharger »).

const ambianceKey = "ambiance" // la lecture de l'ambiance, parmi celles que suit tv.Manager

// ambianceLink : la télé, vue de l'ambiance (ou du diaporama fluide de l'album : key, la clé de sa lecture).
type ambianceLink struct {
	s   *Server
	key string
}

func (l ambianceLink) Target() (string, bool, bool, bool) {
	t := l.s.Engine.Config.Get().TV
	if t.ID == "" {
		return "", false, false, false
	}
	dlna, cast := t.Location != "", t.Cast != ""
	if d, ok := l.s.tv.Find(t.ID); ok {
		dlna, cast = d.Location != "", d.Cast != ""
	}
	return t.Name, dlna, cast, true
}

func (l ambianceLink) Send(ctx context.Context, ts, hls, title string) error {
	t := l.s.Engine.Config.Get().TV
	if t.ID == "" {
		return errors.New("aucune télé")
	}
	e := l.s.Engine
	m := tv.Media{Key: l.key, Title: title, Live: true, Quiet: true} // Quiet : un échec de l'ambiance ne prend pas l'écran « En cours »
	if ts != "" {
		// DLNA : la télé lit le flux continu, servi par notre serveur de vidéos (elle ne voit pas l'adresse locale).
		m.Mime, m.Path = "video/mp2t", e.Streams.Open(ts, nil, true, l.key+".ts")
	} else {
		// Google Cast : la liste HLS, servie de même.
		h, err := e.Relay.OpenAt(engine.RelayPath, hls, nil)
		if err != nil {
			return err
		}
		m.Mime, m.HLS = "video/mp2t", h
	}
	return l.s.cast(ctx, t.ID, m)
}

func (l ambianceLink) Status() string {
	n := l.s.tv.Now()
	switch {
	case n == nil:
		return ""
	case n.Key != l.key:
		return "other"
	case n.State == tv.Failed:
		return "stopped"
	}
	return n.State
}

func (l ambianceLink) Stop(ctx context.Context) {
	if n := l.s.tv.Now(); n != nil && n.Key == l.key {
		_ = l.s.tv.Order(ctx, "stop", 0)
	}
}

// ambianceClock : l'heure et la date dans la langue choisie (données du CLDR, dans les fichiers de langue).
func (s *Server) ambianceClock() ambiance.Clock {
	code := s.lang()
	split := func(k string) []string {
		if v := lang.Text(code, k); v != "" {
			return strings.Split(v, "|")
		}
		return nil
	}
	return ambiance.Clock{Time: lang.Text(code, "ambiance.clockTime"), AmPm: split("ambiance.clockAmPm"),
		Days: split("ambiance.days"), Months: split("ambiance.months")}
}

// ambiancePhotos : « Mes photos » : celles choisies dans l'écran Photos (sans les vidéos), en grand.
func (s *Server) ambiancePhotos(ctx context.Context) []string {
	var out []string
	for _, p := range s.photos.Selection() {
		if p.Video {
			continue
		}
		if f, err := s.photos.Full(ctx, p.ID); err == nil {
			out = append(out, f)
		}
		if ctx.Err() != nil {
			break
		}
	}
	return out
}

// colorOf : « #RRGGBB » d'une couleur 0xAARRGGBB (0 : rien).
func colorOf(c uint32) string {
	if c == 0 {
		return ""
	}
	const hex = "0123456789ABCDEF"
	b := []byte{'#', 0, 0, 0, 0, 0, 0}
	for i := 0; i < 6; i++ {
		b[1+i] = hex[(c>>(20-4*i))&0xF]
	}
	return string(b)
}

// parseColor : « #RRGGBB » en 0xFFRRGGBB (0 si vide ou illisible).
func parseColor(s string) uint32 {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return 0
	}
	var v uint32
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			v = v<<4 | uint32(c-'0')
		case c >= 'a' && c <= 'f':
			v = v<<4 | uint32(c-'a'+10)
		case c >= 'A' && c <= 'F':
			v = v<<4 | uint32(c-'A'+10)
		default:
			return 0
		}
	}
	return 0xFF000000 | v
}

func (s *Server) ambianceRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	ambiance.Fonts = frontend.Files
	a := ambiance.New(ambiance.Deps{
		DataDir: s.Engine.Config.Dir(), Version: engine.Version, Link: ambianceLink{s, ambianceKey},
		Photos: s.ambiancePhotos, Clock: s.ambianceClock,
		Title:    func() string { return lang.Text(s.lang(), "ambiance.title") },
		Log:      s.Engine.Log,
		OnChange: s.Engine.Touch,
		// Le pack soutien : seulement celui qu'un téléphone relié a dit avoir acheté (le PC ne le vend pas).
		Pack: s.Engine.Pack.Unlocked,
	})
	// Sans le pack soutien, comme sur le téléphone : les idées toutes faites seulement. Le reste est refusé ici, pas
	// seulement grisé dans la fenêtre.
	packed := func(f func(*http.Request) error) func(*http.Request) error {
		return func(r *http.Request) error {
			if !a.Pack() {
				return apierr.PackLocked
			}
			return f(r)
		}
	}

	type preset struct {
		ambiance.Preset
		Hex     string `json:"hex"`
		Matches bool   `json:"matches"`
	}
	presets := func(set ambiance.Settings) []preset {
		out := []preset{}
		for _, p := range set.Presets {
			out = append(out, preset{p, colorOf(p.Color), set.Matches(p)})
		}
		return out
	}
	mux.HandleFunc("GET /api/ambiance", func(w http.ResponseWriter, _ *http.Request) {
		// Sans le pack : les réglages qui partiront (ceux de l'idée), et pas d'ambiances gardées (ni sur l'accueil).
		pack := a.Pack()
		set := a.Effective()
		name, dlna, cast, ok := ambianceLink{s, ambianceKey}.Target()
		ideas := []map[string]any{}
		for _, i := range ambiance.Ideas {
			ideas = append(ideas, map[string]any{"theme": i.Theme, "mood": i.Mood, "seconds": i.Seconds, "hex": colorOf(i.Color),
				"viz": i.Viz, "on": i.Matches(set.Theme, set.Mood, set.Viz)})
		}
		themes, moods := []string{}, []string{}
		for _, t := range ambiance.Themes {
			themes = append(themes, t.ID)
		}
		for _, m := range ambiance.Moods {
			moods = append(moods, m.ID)
		}
		music := set.Music
		if music == nil {
			music = []ambiance.Track{}
		}
		shown := presets(set)
		if !pack {
			shown = []preset{}
		}
		answer(w, map[string]any{
			"pack": pack,
			"settings": map[string]any{"theme": set.Theme, "mood": set.Mood, "clock": set.Clock, "seconds": set.Seconds, "viz": set.Viz,
				"hidden": set.Hidden, "radios": set.Radios, "radio": set.Radio, "music": music},
			"presets": shown, "ideas": ideas, "themes": themes, "moods": moods, "vizStyles": ambiance.VizStyles,
			"durations": ambiance.Durations, "state": a.Now(), "running": a.Running(), "tool": a.Tool(),
			"tv": map[string]any{"name": name, "ok": ok && (dlna || cast)}, "photos": len(s.photos.Selection()),
		})
	})
	// Réglages : seulement ce qui est donné change.
	do("POST /api/ambiance/settings", packed(func(r *http.Request) error {
		var q struct {
			Theme   *string
			Mood    *string
			Clock   *bool
			Seconds *int
			Viz     []string
			Hidden  []string
			Radio   *string // adresse d'une de « Mes radios » : la choisir (et la musique devient « Mes radios »)
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		a.Update(func(st *ambiance.Settings) {
			if q.Theme != nil {
				st.Theme = *q.Theme
			}
			if q.Mood != nil {
				st.Mood = *q.Mood
			}
			if q.Clock != nil {
				st.Clock = *q.Clock
			}
			if q.Seconds != nil {
				st.Seconds = max(10, min(3600, *q.Seconds))
			}
			if q.Viz != nil {
				st.Viz = q.Viz
			}
			if q.Hidden != nil {
				st.Hidden = q.Hidden
			}
			if q.Radio != nil {
				st.Radio, st.Mood = *q.Radio, "MY_RADIO"
			}
		})
		return nil
	}))
	// Une idée toute faite : ses images, sa musique, ses visualiseurs et sa durée.
	do("POST /api/ambiance/idea/{n}", func(r *http.Request) error {
		i := slices.IndexFunc(ambiance.Ideas, func(x ambiance.Idea) bool { return x.Theme+"-"+x.Mood == r.PathValue("n") })
		if i < 0 {
			return apierr.NotFound
		}
		idea := ambiance.Ideas[i]
		a.Update(func(st *ambiance.Settings) {
			st.Theme, st.Mood, st.Seconds = idea.Theme, idea.Mood, idea.Seconds
			if idea.Viz != nil {
				st.Viz = slices.Clone(idea.Viz)
			}
		})
		return nil
	})
	// Ambiances gardées : garder les réglages du moment, personnaliser, retirer, remettre.
	do("POST /api/ambiance/presets", packed(func(r *http.Request) error {
		var q struct{ Name string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		a.SavePreset(q.Name)
		return nil
	}))
	do("PUT /api/ambiance/presets/{id}", packed(func(r *http.Request) error {
		var q struct{ Name, Icon, Color string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		if !a.CustomizePreset(r.PathValue("id"), q.Name, q.Icon, parseColor(q.Color)) {
			return apierr.NotFound
		}
		return nil
	}))
	do("DELETE /api/ambiance/presets/{id}", packed(func(r *http.Request) error {
		a.DeletePreset(r.PathValue("id"))
		return nil
	}))
	do("POST /api/ambiance/presets/{id}/apply", packed(func(r *http.Request) error {
		if !a.ApplyPreset(r.PathValue("id")) {
			return apierr.NotFound
		}
		return nil
	}))
	// Mes radios : en ajouter une (cherchée dans l'annuaire, ou son adresse), en retirer une.
	do("POST /api/ambiance/radios", packed(func(r *http.Request) error {
		var q ambiance.Station
		if json.NewDecoder(r.Body).Decode(&q) != nil || !strings.HasPrefix(q.URL, "http") {
			return apierr.BadRequest
		}
		if strings.TrimSpace(q.Name) == "" {
			if u, err := url.Parse(q.URL); err == nil && u.Host != "" {
				q.Name = strings.TrimPrefix(u.Hostname(), "www.")
			} else {
				q.Name = q.URL
			}
		}
		a.PickRadio(q)
		return nil
	}))
	do("POST /api/ambiance/radios/forget", packed(func(r *http.Request) error {
		var q struct{ URL string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		a.ForgetRadio(q.URL)
		return nil
	}))
	mux.HandleFunc("GET /api/ambiance/search", func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		list := []ambiance.Station{}
		if len([]rune(q)) >= 2 {
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			list = append(list, a.Search(ctx, q)...)
		}
		answer(w, list)
	})
	// Les radios d'un style (« Écouter » le style), et celles proposées pendant l'ambiance (« Choisir une radio »).
	mux.HandleFunc("GET /api/ambiance/moods/{id}/stations", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		answer(w, append([]ambiance.Station{}, a.MoodStations(ctx, r.PathValue("id"))...))
	})
	mux.HandleFunc("GET /api/ambiance/choices", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		answer(w, append([]ambiance.Station{}, a.RadioChoices(ctx)...))
	})
	do("POST /api/ambiance/switch", func(r *http.Request) error {
		var q ambiance.Station
		if json.NewDecoder(r.Body).Decode(&q) != nil || q.URL == "" {
			return apierr.BadRequest
		}
		a.SwitchRadio(q)
		return nil
	})
	// Ma musique : les fichiers choisis dans la fenêtre du système ; tout retirer.
	do("POST /api/ambiance/music", packed(func(r *http.Request) error {
		var q struct{ Paths []string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		var add []ambiance.Track
		for _, p := range q.Paths {
			if filepath.IsAbs(p) {
				add = append(add, ambiance.Track{Path: p, Name: filepath.Base(p)})
			}
		}
		a.AddMusic(add)
		return nil
	}))
	do("DELETE /api/ambiance/music", packed(func(*http.Request) error {
		a.Update(func(st *ambiance.Settings) { st.Music = nil })
		return nil
	}))
	// Lancer, appliquer, passer, arrêter.
	do("POST /api/ambiance/start", func(*http.Request) error { a.Start(); return nil })
	do("POST /api/ambiance/apply", func(*http.Request) error { a.Apply(); return nil })
	do("POST /api/ambiance/skip", func(*http.Request) error { a.Skip(); return nil })
	do("POST /api/ambiance/stop", func(r *http.Request) error { a.Stop(r.Context()); return nil })
	// « Arrêter » de l'écran de lecture : l'ambiance aussi s'arrête (sinon elle relancerait la télé).
	do("POST /api/cast/stop", func(r *http.Request) error {
		if n := s.tv.Now(); a.Running() && (n == nil || n.Key == ambianceKey) {
			a.Stop(r.Context())
			return nil
		}
		_ = s.tv.Order(r.Context(), "stop", 0)
		return nil
	})
	// FFmpeg : télécharger (après « Télécharger » dans la fenêtre), ou arrêter le téléchargement.
	do("POST /api/ambiance/ffmpeg", func(*http.Request) error { a.Fetch(); return nil })
	do("DELETE /api/ambiance/ffmpeg", func(*http.Request) error { a.CancelFetch(); return nil })
	// L'aperçu de ce qui passe sur la télé.
	mux.HandleFunc("GET /api/ambiance/preview.jpg", func(w http.ResponseWriter, _ *http.Request) {
		b := a.Preview()
		if b == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	})
	// Écouter une radio sur le PC avant de la choisir (le son de la radio, tel quel).
	mux.HandleFunc("GET /api/ambiance/listen", func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("u")
		if !strings.HasPrefix(u, "http") {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		wrote := false
		err := a.Listen(r.Context(), ambiance.Station{Name: r.URL.Query().Get("n"), URL: u}, &flushWriter{w: w, wrote: &wrote}, func(kind int) {
			mime := "audio/mpeg"
			if kind == 0x0F {
				mime = "audio/aac"
			}
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Cache-Control", "no-store")
		})
		if err != nil && !wrote {
			w.WriteHeader(http.StatusBadGateway)
		}
	})
}

// flushWriter : le son part au fur et à mesure.
type flushWriter struct {
	w     http.ResponseWriter
	wrote *bool
}

func (f *flushWriter) Write(b []byte) (int, error) {
	*f.wrote = true
	n, err := f.w.Write(b)
	if fl, ok := f.w.(http.Flusher); ok {
		fl.Flush()
	}
	return n, err
}

var _ io.Writer = (*flushWriter)(nil)
