package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/inside"
	"github.com/rollandostudio/tivicast-desktop/internal/media"
	"github.com/rollandostudio/tivicast-desktop/internal/mp4sub"
	"github.com/rollandostudio/tivicast-desktop/internal/nas"
	"github.com/rollandostudio/tivicast-desktop/internal/safefs"
	"github.com/rollandostudio/tivicast-desktop/internal/subs"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
	"golang.org/x/text/language"
)

// L'écran « En cours » propose, comme celui du téléphone (PlayerScreen.kt, PlayerOptions.kt, SkipSegment.kt) : la langue
// (les voix du fichier, à choisir avec la télécommande de la télé), les sous-titres (ceux posés à côté de la vidéo, ceux
// trouvés en ligne, un fichier ajouté ; leur décalage), « Passer l'intro / le récap / le générique », « Épisode suivant ».

var badSubtitle = &apierr.Error{Status: http.StatusUnprocessableEntity, Code: "sous_titres_illisibles", Message: "Impossible de lire ces sous-titres."}

// castSub : des sous-titres au choix. Un seul de file, url, cues est donné.
type castSub struct {
	Lang string     `json:"lang,omitempty"` // « fr », « eng »…
	Name string     `json:"name,omitempty"` // nom du fichier ajouté
	file string     // fichier posé à côté de la vidéo, ou ajouté
	url  string     // trouvé en ligne
	cues []subs.Cue // déjà lus
}

// castNext : l'épisode suivant, dans la collection de ce PC.
type castNext struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// castSession : la vidéo envoyée à la télé depuis ce PC et ce que l'écran en propose.
type castSession struct {
	key, tv string
	media   tv.Media // tel qu'envoyé, sans les sous-titres
	open    func(context.Context) (io.ReaderAt, int64, func(), error)
	name    string // nom du fichier, pour la recherche en ligne et les génériques
	size    int64

	subs      []castSub
	sub       int     // -1 : aucun
	delay     float64 // secondes ; positif : les sous-titres arrivent plus tard
	inVideo   []string
	voices    []inside.Voice
	chapters  []inside.Chapter
	skips     []subs.Segment
	next      *castNext
	searching bool // recherche en ligne en cours
	held      bool // mise en pause pour un réglage, à relancer quand il se referme
	timer     *time.Timer
	mp4       *mp4sub.File // index du MP4, lu une fois pour y intégrer les sous-titres (télés DLNA)
	noMP4     bool         // ce MP4 ne s'y prête pas
}

// castMore : ce que la fenêtre montre sur l'écran « En cours » (voir tv.js).
type castMore struct {
	Subs      []castSub      `json:"subs"`
	Sub       int            `json:"sub"`
	Delay     float64        `json:"delay"`
	InVideo   []string       `json:"inVideo"`
	Voices    []inside.Voice `json:"voices"`
	Skips     []subs.Segment `json:"skips"`
	Next      *castNext      `json:"next,omitempty"`
	Searching bool           `json:"searching,omitempty"`
}

type castState struct {
	mu   sync.Mutex
	now  *castSession
	find subs.Finder
}

// more rend ce que montre l'écran pour la vidéo qui passe, ou rien si elle ne vient pas de cette fenêtre.
func (s *Server) castMore(now *tv.Now) *castMore {
	c := &s.casting
	c.mu.Lock()
	defer c.mu.Unlock()
	x := c.now
	if now == nil || x == nil || x.key != now.Key || x.tv != now.TV || now.Live {
		return nil
	}
	out := &castMore{Subs: []castSub{}, Sub: x.sub, Delay: x.delay, Skips: x.skips, Next: x.next, Searching: x.searching}
	// Langues en code court (« fre » → « fr ») : la fenêtre les nomme dans la sienne.
	for _, sub := range x.subs {
		out.Subs = append(out.Subs, castSub{Lang: subs.Norm(sub.Lang), Name: sub.Name})
	}
	out.InVideo, out.Voices = []string{}, []inside.Voice{}
	for _, l := range x.inVideo {
		out.InVideo = append(out.InVideo, subs.Norm(l))
	}
	for _, v := range x.voices {
		v.Lang = subs.Norm(v.Lang)
		out.Voices = append(out.Voices, v)
	}
	if out.Skips == nil {
		out.Skips = []subs.Segment{}
	}
	return out
}

// preferred : la langue de la fenêtre, puis l'anglais (comme le téléphone, avec la sienne).
func (s *Server) preferred() []string {
	l := subs.Norm(s.lang())
	if l == "" || strings.HasPrefix(l, "en") {
		return []string{"en"}
	}
	return []string{l, strings.SplitN(l, "-", 2)[0], "en"}
}

// fileReader : un fichier de ce PC ou d'un disque réseau, lu par morceaux.
type seekReader struct {
	mu sync.Mutex
	r  io.ReadSeeker
}

func (s *seekReader) ReadAt(p []byte, off int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.r.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	return io.ReadFull(s.r, p)
}

// httpReader lit une vidéo d'Internet par plages.
type httpReader struct {
	ctx     context.Context
	address string
}

func (h httpReader) ReadAt(p []byte, off int64) (int, error) {
	q, err := http.NewRequestWithContext(h.ctx, http.MethodGet, h.address, nil)
	if err != nil {
		return 0, err
	}
	q.Header.Set("User-Agent", "VLC/3.0.21 LibVLC/3.0.21")
	q.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+int64(len(p))-1))
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return 0, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusPartialContent && !(r.StatusCode == http.StatusOK && off == 0) {
		return 0, errors.New(r.Status)
	}
	return io.ReadFull(r.Body, p)
}

func httpSize(ctx context.Context, address string) int64 {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0
	}
	q.Header.Set("User-Agent", "VLC/3.0.21 LibVLC/3.0.21")
	q.Header.Set("Range", "bytes=0-0")
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return 0
	}
	r.Body.Close()
	var n int64
	if _, err := fmt.Sscanf(r.Header.Get("Content-Range")[strings.LastIndex(r.Header.Get("Content-Range"), "/")+1:], "%d", &n); err == nil {
		return n
	}
	return 0
}

// session prépare ce que l'écran proposera pour cette vidéo : sous-titres posés à côté, ce que contient le fichier,
// l'épisode suivant. Les sous-titres en ligne sont cherchés aussi, quelques secondes au plus, comme le téléphone avant
// d'envoyer la vidéo.
func (s *Server) session(ctx context.Context, v video, m tv.Media, tvID string) *castSession {
	x := &castSession{key: m.Key, tv: tvID, media: m, sub: -1, name: v.title}
	switch {
	case v.root != "":
		x.name, x.size = v.item.Path, v.item.Size
		root, rel := v.root, v.item.Path
		x.open = func(context.Context) (io.ReaderAt, int64, func(), error) {
			f, info, err := safefs.Open(root, rel)
			if err != nil {
				return nil, 0, nil, err
			}
			return f, info.Size(), func() { f.Close() }, nil
		}
		for _, sub := range v.item.Subtitles {
			if catalog.SubtitleMime(sub.Path) != "" {
				x.subs = append(x.subs, castSub{Lang: sub.Lang, file: filepath.Join(root, filepath.FromSlash(sub.Path))})
			}
		}
	case v.src.Host != nil:
		h, p := *v.src.Host, v.src.Path
		x.name = or(v.src.Name, v.title)
		x.open = func(ctx context.Context) (io.ReaderAt, int64, func(), error) {
			f, err := nas.Open(ctx, h, p)
			if err != nil {
				return nil, 0, nil, err
			}
			n, _ := f.Seek(0, io.SeekEnd)
			return &seekReader{r: f}, n, func() { f.Close() }, nil
		}
	case v.src.URL != "":
		address := v.src.URL
		x.name = or(v.src.Name, v.title)
		x.open = func(ctx context.Context) (io.ReaderAt, int64, func(), error) {
			n := httpSize(ctx, address)
			if n <= 0 {
				return nil, 0, nil, errors.New("taille inconnue")
			}
			return httpReader{ctx, address}, n, func() {}, nil
		}
	}
	if v.root != "" {
		x.next = s.nextEpisode(v.item)
	}
	return x
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// probe lit ce que contient le fichier (voix, sous-titres intégrés, chapitres), quelques secondes au plus.
func (x *castSession) probe() {
	if x.open == nil {
		return
	}
	done := make(chan inside.Found, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	go func() {
		defer cancel()
		r, n, closer, err := x.open(ctx)
		if err != nil {
			done <- inside.Found{}
			return
		}
		defer closer()
		done <- inside.Probe(r, n, x.name, x.media.Mime)
	}()
	select {
	case f := <-done:
		x.inVideo, x.voices, x.chapters = f.Subs, f.Voices, f.Chapters
		if x.size == 0 {
			x.size = -1
		}
	case <-time.After(6 * time.Second):
	}
}

// choose : la langue de la fenêtre, sinon l'anglais ; rien si la vidéo a ses propres sous-titres (ils se choisissent sur
// la télé, comme sur le téléphone).
func (x *castSession) choose(preferred []string) {
	if len(x.inVideo) > 0 {
		x.sub = -1
		return
	}
	for _, p := range preferred {
		for i, sub := range x.subs {
			if subs.Norm(sub.Lang) == p {
				x.sub = i
				return
			}
		}
	}
	// Un seul fichier posé à côté de la vidéo, sans langue dans son nom : c'est celui de ce film.
	if len(x.subs) > 0 && x.subs[0].file != "" && x.subs[0].Lang == "" {
		x.sub = 0
	}
}

// load lit les sous-titres choisis ; rien si aucun.
func (s *Server) load(ctx context.Context, sub *castSub) ([]subs.Cue, error) {
	if sub.cues != nil {
		return sub.cues, nil
	}
	var b []byte
	var err error
	switch {
	case sub.file != "":
		var f *os.File
		if f, err = os.Open(sub.file); err == nil {
			b, err = io.ReadAll(io.LimitReader(f, 20<<20))
			f.Close()
		}
	case sub.url != "":
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		var q *http.Request
		if q, err = http.NewRequestWithContext(ctx, http.MethodGet, sub.url, nil); err == nil {
			var r *http.Response
			if r, err = http.DefaultClient.Do(q); err == nil {
				if r.StatusCode != http.StatusOK {
					err = errors.New(r.Status)
				} else {
					b, err = io.ReadAll(io.LimitReader(r.Body, 20<<20))
				}
				r.Body.Close()
			}
		}
	}
	if err != nil {
		return nil, err
	}
	cues := subs.Parse(b)
	if len(cues) == 0 {
		return nil, badSubtitle
	}
	sub.cues = cues
	return cues, nil
}

// withSubtitles : la vidéo telle qu'on l'envoie, avec les sous-titres choisis et leur décalage.
func (s *Server) withSubtitles(ctx context.Context, x *castSession) tv.Media {
	m := x.media
	var cues []subs.Cue
	if x.sub >= 0 && x.sub < len(x.subs) {
		var err error
		if cues, err = s.load(ctx, &x.subs[x.sub]); err != nil {
			s.Engine.Log.Warn("sous-titres illisibles", "err", err)
			x.sub = -1
		}
	}
	m.Subtitle, m.SubtitleVTT = s.Engine.Texts.Set(cues, int64(x.delay*1000))
	if x.sub >= 0 {
		m.SubtitleLang = subs.Norm(x.subs[x.sub].Lang)
		m.SubtitleName = or(x.subs[x.sub].Name, m.SubtitleLang)
	}
	if p, caption := s.embed(ctx, x, cues, m); p != "" {
		m.Path, m.Mime, m.Retype = p, "video/mp4", nil
		if old := m.Caption; old != nil { // aussi pour le lien de la vidéo de ce PC, s'il est encore lu
			m.Caption = func(u string) { old(u); caption(u) }
		} else {
			m.Caption = caption
		}
	}
	return m
}

// embed : pour une télé DLNA, le MP4 avec les sous-titres choisis intégrés (piste de texte ajoutée sans réencodage,
// comme le réglage « Sous-titres intégrés » du téléphone) : bien des télés ignorent les sous-titres séparés. Rend le
// chemin de ce MP4, vide si la vidéo ne s'y prête pas (autre format, fragmentée, chaîne en direct, Google Cast…).
func (s *Server) embed(ctx context.Context, x *castSession, cues []subs.Cue, m tv.Media) (string, func(string)) {
	if len(cues) == 0 || x.open == nil || x.noMP4 || m.Live || s.Engine.Config.Get().NoEmbedSubs || !isMP4(m.Mime, x.name) {
		return "", nil
	}
	if d, ok := s.tv.Find(x.tv); !ok || d.Location == "" { // DLNA passe en premier (Google Cast, en secours, lit aussi ce MP4)
		return "", nil
	}
	open := x.open
	if x.mp4 == nil {
		r, n, done, err := open(ctx)
		if err == nil {
			x.mp4, err = mp4sub.Open(r, n)
			done()
		}
		if err != nil {
			s.Engine.Log.Info("sous-titres non intégrés", "err", err)
			x.noMP4 = true
			return "", nil
		}
	}
	shift := int64(x.delay * 1000)
	list := make([]mp4sub.Cue, 0, len(cues))
	for _, c := range cues {
		if c.End+shift > 0 {
			list = append(list, mp4sub.Cue{Start: max(0, c.Start+shift), End: c.End + shift, Text: c.Text})
		}
	}
	lang := "und"
	if x.sub >= 0 {
		if t, err := language.Parse(subs.Norm(x.subs[x.sub].Lang)); err == nil {
			if b, _ := t.Base(); b.ISO3() != "" {
				lang = b.ISO3()
			}
		}
	}
	plan, err := x.mp4.Build(list, lang)
	if err != nil {
		s.Engine.Log.Info("sous-titres non intégrés", "err", err)
		x.noMP4 = true
		return "", nil
	}
	name := strings.TrimSuffix(path.Base(x.name), path.Ext(x.name)) + ".mp4"
	return s.Engine.Streams.OpenEmbedded(func(ctx context.Context) (io.ReaderAt, func(), error) {
		r, _, done, err := open(ctx)
		return r, done, err
	}, plan, name)
}

// isMP4 : une vidéo MP4 (ou M4V, MOV), d'après son format ou son nom.
func isMP4(mime, name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".mp4", ".m4v", ".mov":
		return true
	}
	return strings.Contains(mime, "mp4") || mime == "video/quicktime"
}

// castVideo envoie une vidéo de la fenêtre à la télé, avec ce que l'écran « En cours » proposera.
func (s *Server) castVideo(ctx context.Context, v video, m tv.Media, tvID string, g *media.Grant) error {
	x := s.session(ctx, v, m, tvID)
	if g != nil {
		x.media.Caption = g.Caption
	}
	x.probe()
	pref := s.preferred()
	x.choose(pref)
	// Rien de posé à côté dans la bonne langue : ceux d'OpenSubtitles, s'ils arrivent vite (le téléphone attend aussi).
	if len(x.inVideo) == 0 && !s.Engine.Config.Get().NoTitles && (x.sub < 0 || subs.Norm(x.subs[x.sub].Lang) != pref[0]) {
		s.online(ctx, x, 5*time.Second)
		if x.sub < 0 {
			x.choose(pref)
		}
	}
	c := &s.casting
	c.mu.Lock()
	if c.now != nil && c.now.timer != nil {
		c.now.timer.Stop()
	}
	c.now = x
	send := s.withSubtitles(ctx, x)
	c.mu.Unlock()
	err := s.cast(ctx, tvID, send)
	if err == nil {
		go s.findSkips(x)
	}
	return err
}

// online ajoute les sous-titres trouvés en ligne.
func (s *Server) online(ctx context.Context, x *castSession, wait time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	size := x.size
	if size < 0 {
		size = 0
	}
	found, err := s.casting.find.Find(ctx, x.name, size, s.preferred())
	if err != nil {
		s.Engine.Log.Info("sous-titres en ligne introuvables", "err", err)
	}
	for _, f := range found {
		x.subs = append(x.subs, castSub{Lang: f.Lang, url: f.URL})
	}
}

// findSkips cherche les génériques et le récapitulatif une fois la durée connue (AniSkip la compare à celle de l'épisode).
func (s *Server) findSkips(x *castSession) {
	dur := 0.0
	for range 40 {
		if n := s.tv.Now(); n == nil || n.Key != x.key {
			return
		} else if n.Dur > 0 {
			dur = n.Dur
			break
		}
		time.Sleep(time.Second)
	}
	g := titles.Parse(x.name)
	if s.Engine.Config.Get().NoTitles { // rien en ligne : les chapitres du fichier seulement
		g = titles.Guess{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	found := s.casting.find.Skips(ctx, x.chapters, g, dur)
	s.Engine.Log.Info("passages à sauter", "nombre", len(found), "vidéo", path.Base(x.name))
	s.casting.mu.Lock()
	x.skips = found
	s.casting.mu.Unlock()
	if len(found) > 0 {
		s.Engine.Touch()
	}
}

// nextEpisode : l'épisode qui suit dans la collection de ce PC (même série, épisode suivant, ou premier de la saison
// suivante).
func (s *Server) nextEpisode(it catalog.Item) *castNext {
	g := titles.Parse(it.Path)
	if !g.Series || g.Episode <= 0 {
		return nil
	}
	type ep struct {
		it   catalog.Item
		s, e int
	}
	var list []ep
	for _, o := range s.Engine.Catalog.Since("", 0).Items {
		if o.ID == it.ID || o.Kind != "video" && o.Kind != "" {
			continue
		}
		h := titles.Parse(o.Path)
		if h.Series && h.Key == g.Key && (h.Season > g.Season || h.Season == g.Season && h.Episode > g.Episode) {
			list = append(list, ep{o, h.Season, h.Episode})
		}
	}
	if len(list) == 0 {
		return nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].s < list[j].s || list[i].s == list[j].s && list[i].e < list[j].e })
	n := list[0]
	v, err := s.find(context.Background(), n.it.ID)
	if err != nil {
		return nil
	}
	return &castNext{ID: n.it.ID, Title: v.title}
}

// position : où en est la vidéo sur la télé.
func position(n *tv.Now) float64 {
	p := n.Pos
	if n.State == tv.Playing {
		p += float64(time.Now().UnixMilli()-n.At) / 1000
	}
	if n.Dur > 0 {
		p = min(p, n.Dur)
	}
	return max(0, p)
}

// current : la séance de la vidéo qui passe (verrou pris).
func (s *Server) current() (*castSession, *tv.Now, error) {
	n := s.tv.Now()
	x := s.casting.now
	if n == nil || x == nil || x.key != n.Key || x.tv != n.TV {
		return nil, nil, apierr.NotFound
	}
	return x, n, nil
}

// hold met la vidéo en pause pendant un réglage, comme le téléphone : elle attend au bon endroit, et repart quand le
// réglage se referme (verrou pris).
func (s *Server) hold(x *castSession, n *tv.Now) {
	if x.held || n.State != tv.Playing {
		return
	}
	x.held = true
	go func() { _ = s.tv.Order(context.Background(), "toggle", 0) }() // sans attendre la télé, verrou pris
}

// resend renvoie la vidéo là où elle en est, avec les sous-titres choisis (verrou pris).
func (s *Server) resend(ctx context.Context, x *castSession, n *tv.Now) error {
	m := s.withSubtitles(ctx, x)
	m.Start = position(n)
	m.Hold = func() bool { s.casting.mu.Lock(); defer s.casting.mu.Unlock(); return x.held }
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if err := s.cast(ctx, x.tv, m); err != nil {
			s.Engine.Log.Warn("vidéo non renvoyée avec ses sous-titres", "err", err)
		}
	}()
	return nil
}

func decode(r *http.Request, v any) error {
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(v) != nil {
		return apierr.BadRequest
	}
	return nil
}

func (s *Server) castRoutes(do func(string, func(*http.Request) error)) {
	c := &s.casting
	// Choisir des sous-titres (-1 : aucun).
	do("POST /api/cast/subtitle", func(r *http.Request) error {
		var q struct{ Value int }
		if err := decode(r, &q); err != nil {
			return err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		x, n, err := s.current()
		if err != nil {
			return err
		}
		if q.Value < -1 || q.Value >= len(x.subs) {
			return apierr.BadRequest
		}
		if q.Value == x.sub {
			return nil
		}
		if q.Value >= 0 {
			if _, err := s.load(r.Context(), &x.subs[q.Value]); err != nil {
				s.Engine.Log.Warn("sous-titres illisibles", "err", err)
				return badSubtitle
			}
		}
		s.hold(x, n)
		x.sub = q.Value
		s.Engine.Touch()
		return s.resend(r.Context(), x, n)
	})
	// Ajouter un fichier de sous-titres (choisi dans la fenêtre du système) : il est choisi aussitôt.
	do("POST /api/cast/subtitle/file", func(r *http.Request) error {
		var q struct{ Path string }
		if err := decode(r, &q); err != nil || !filepath.IsAbs(q.Path) {
			return apierr.BadRequest
		}
		st, err := os.Stat(q.Path)
		if err != nil || !st.Mode().IsRegular() {
			return apierr.FileNotFound
		}
		sub := castSub{Name: filepath.Base(q.Path), file: q.Path}
		if _, err := s.load(r.Context(), &sub); err != nil {
			return badSubtitle
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		x, n, err := s.current()
		if err != nil {
			return err
		}
		s.hold(x, n)
		x.subs = append(x.subs, sub)
		x.sub = len(x.subs) - 1
		s.Engine.Touch()
		return s.resend(r.Context(), x, n)
	})
	// Décaler les sous-titres (± secondes, 0 : remettre à 0). Les appuis rapprochés sont regroupés : la télé ne recharge
	// qu'une fois, là où elle en est.
	do("POST /api/cast/subtitle/delay", func(r *http.Request) error {
		var q struct {
			Value float64
			Reset bool
		}
		if err := decode(r, &q); err != nil {
			return err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		x, n, err := s.current()
		if err != nil {
			return err
		}
		v := math.Round((x.delay+q.Value)*10) / 10
		if q.Reset {
			v = 0
		}
		v = min(60, max(-60, v))
		if v == x.delay {
			return nil
		}
		s.hold(x, n)
		x.delay = v
		s.Engine.Touch()
		if x.timer != nil {
			x.timer.Stop()
		}
		x.timer = time.AfterFunc(1300*time.Millisecond, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if y, m, err := s.current(); err == nil && y == x && x.sub >= 0 {
				_ = s.resend(context.Background(), x, m)
			}
		})
		return nil
	})
	// Le réglage est refermé : la lecture reprend si c'est lui qui l'avait mise en pause.
	do("POST /api/cast/subtitle/done", func(r *http.Request) error {
		c.mu.Lock()
		x, n, err := s.current()
		if err != nil || !x.held {
			c.mu.Unlock()
			return nil
		}
		x.held = false
		t := x.timer
		c.mu.Unlock()
		if t != nil && t.Stop() { // décalage pas encore envoyé : il part tout de suite, sans pause
			c.mu.Lock()
			err = s.resend(r.Context(), x, n)
			c.mu.Unlock()
			return err
		}
		if n.State == tv.Paused {
			return s.tv.Order(r.Context(), "toggle", 0)
		}
		return nil
	})
}
