package ambiance

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xdraw "golang.org/x/image/draw"
)

// Link : la télé, vue de l'ambiance (fourni par le serveur de la fenêtre, qui sait parler aux télés).
type Link interface {
	// Target : la télé choisie ; dlna : elle se pilote en DLNA ; cast : elle a Google Cast. ok : une télé est choisie.
	Target() (name string, dlna, cast, ok bool)
	// Send envoie le flux : ts (adresse locale du MPEG-TS continu, télé DLNA) ou hls (liste HLS, Google Cast).
	Send(ctx context.Context, ts, hls, title string) error
	// Status : où en est la télé avec l'ambiance : "playing", "loading", "paused", "stopped" ; "" si elle ne la suit
	// plus (arrêtée pour de bon ou injoignable) ; "other" si autre chose passe à la place.
	Status() string
	// Stop arrête la lecture sur la télé.
	Stop(ctx context.Context)
}

// Deps : ce dont l'ambiance a besoin autour d'elle.
type Deps struct {
	DataDir  string
	Version  string
	Link     Link
	Photos   func(ctx context.Context) []string // les fichiers de « Mes photos »
	Clock    func() Clock                       // l'heure et la date dans la langue choisie
	Title    func() string                      // « Ambiance », dans la langue choisie
	Log      *slog.Logger
	OnChange func()
	// Pack : le pack soutien est-il ouvert (acheté sur un téléphone relié) ? Sans lui, comme sur le téléphone : seules
	// les idées toutes faites, l'heure toujours affichée, pas d'ambiances gardées. Absent : fermé.
	Pack func() bool
}

// Notices : ce que la fenêtre doit dire après un lancement manqué.
const (
	NoticeFailed    = "failed"
	NoticeNoPhotos  = "no_photos"
	NoticeVizMusic  = "viz_need_music"
	NoticePickTV    = "pick_tv"
	NoticeRadio     = "radio_failed"
	NoticeFFmpeg    = "ffmpeg"
	NoticeNoMusic   = "no_music"
	NoticeStoppedTV = "stopped_on_tv"
)

// State : ce qui passe (pour l'écran de l'Ambiance).
type State struct {
	Phase     string `json:"phase"` // "" (rien), "preparing", "playing"
	Theme     string `json:"theme,omitempty"`
	Mood      string `json:"mood,omitempty"`
	Station   string `json:"station,omitempty"`
	RadioURL  string `json:"radioUrl,omitempty"`
	Track     string `json:"track,omitempty"`
	Credit    string `json:"credit,omitempty"`
	TV        string `json:"tv,omitempty"`
	Viz       string `json:"viz,omitempty"`
	CanSwitch bool   `json:"canSwitch"`
	RadioBusy bool   `json:"radioBusy"`
	Notice    string `json:"notice,omitempty"`
	NoticeID  int64  `json:"noticeId,omitempty"`
	Frame     int64  `json:"frame,omitempty"` // numéro de l'aperçu (la fenêtre le recharge quand il change)
}

// Service : l'Ambiance du PC.
type Service struct {
	d      Deps
	st     *store
	tool   *tool
	dir    *directory
	com    *commons
	client *http.Client
	ua     string
	jr     *journal

	srvMu sync.Mutex
	srv   *server

	slideMu sync.Mutex // un seul envoi du diaporama fluide de l'album à la fois (album.go)

	mu        sync.Mutex
	run       *runner
	state     State
	handoff   *Feed
	forced    *Station
	launchID  int64
	preview   []byte
	previewID int64
}

// New prépare l'Ambiance ; rien ne tourne avant « Lancer ».
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.OnChange == nil {
		d.OnChange = func() {}
	}
	if d.Clock == nil {
		d.Clock = func() Clock { return Clock{} }
	}
	if d.Title == nil {
		d.Title = func() string { return "Ambiance" }
	}
	if d.Pack == nil {
		d.Pack = func() bool { return false }
	}
	ua := "Tivicast/" + d.Version + " (+https://rollandostudio.com)"
	c := httpClient()
	s := &Service{d: d, st: openStore(dataFile(d.DataDir, "ambiance.json")), tool: newTool(d.DataDir), ua: ua,
		client: c, jr: newJournal(d.DataDir)}
	s.dir = &directory{ua: ua, client: c}
	s.com = &commons{ua: ua, client: c, cache: filepath.Join(d.DataDir, "ambiance-cache")}
	return s
}

// Settings : les réglages.
func (s *Service) Settings() Settings { return s.st.get() }

// Update change les réglages.
func (s *Service) Update(f func(*Settings)) Settings {
	out := s.st.update(f)
	s.d.OnChange()
	return out
}

// Now : ce qui passe.
func (s *Service) Now() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state
	if r := s.run; r != nil {
		if r.viz != nil {
			st.Viz = r.viz.current()
		}
		if f := r.feed.Load(); f != nil {
			st.Station, st.RadioURL = f.Station.Name, f.Station.URL
		}
		st.Track = r.trackNow()
		st.Credit = r.creditNow()
		st.CanSwitch = s.canSwitch(r)
	}
	st.Frame = s.previewID
	return st
}

// Preview : la dernière image du défilement de photos, en petit (JPEG), ou nil (visualiseur, album).
func (s *Service) Preview() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.preview
}

func (s *Service) notice(n string) {
	s.mu.Lock()
	s.state.Notice, s.state.NoticeID = n, time.Now().UnixMilli()
	s.mu.Unlock()
	s.d.OnChange()
}

// ---------------------------------------------------------------- FFmpeg

// Tool : où en est FFmpeg : prêt ; sinon à télécharger (taille), téléchargement en cours ; consentement déjà donné.
type Tool struct {
	Ready    bool     `json:"ready"`
	Size     int64    `json:"size,omitempty"`
	Can      bool     `json:"can"` // un téléchargement existe pour ce système
	Accepted bool     `json:"accepted"`
	Download Download `json:"download"`
}

func (s *Service) Tool() Tool {
	b, can := s.tool.available()
	return Tool{Ready: s.tool.find() != "", Size: b.Size, Can: can, Accepted: s.st.get().FFmpeg, Download: s.tool.status()}
}

// Fetch : l'utilisateur a dit « Télécharger » : on retient son accord (la question ne revient plus) et on télécharge.
func (s *Service) Fetch() {
	s.Update(func(st *Settings) { st.FFmpeg = true })
	s.jr.add("téléchargement de FFmpeg accepté")
	s.tool.download(func(err error) {
		if err != nil {
			s.jr.add("téléchargement de FFmpeg raté : " + err.Error())
			s.d.Log.Warn("FFmpeg non téléchargé", "err", err)
		} else {
			s.jr.add("FFmpeg téléchargé")
		}
		s.d.OnChange()
	})
	s.d.OnChange()
}

// CancelFetch arrête un téléchargement en cours.
func (s *Service) CancelFetch() { s.tool.stopDownload() }

// ---------------------------------------------------------------- lancement et arrêt

// Running : une ambiance passe (la fenêtre propose « Appliquer sur la télé » au lieu de « Lancer »).
func (s *Service) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.run != nil
}

// Start lance l'ambiance réglée sur la télé choisie (en arrière-plan ; Now dit où on en est).
func (s *Service) Start() {
	s.launch(false)
}

func (s *Service) launch(hls bool) {
	s.mu.Lock()
	s.launchID++
	id := s.launchID
	old := s.run
	s.run = nil
	set := s.Effective()
	s.state = State{Phase: "preparing", Theme: set.Theme, Mood: set.Mood}
	s.mu.Unlock()
	if old != nil {
		old.stop()
	}
	s.d.OnChange()
	go func() {
		if n := s.launchNow(id, set, hls); n != "" {
			s.mu.Lock()
			if s.launchID == id {
				s.state = State{}
			}
			s.mu.Unlock()
			s.notice(n)
		}
	}()
}

// current : vrai tant que ce lancement est le dernier demandé.
func (s *Service) current(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.launchID == id
}

func (s *Service) launchNow(id int64, set Settings, hls bool) (notice string) {
	defer func() {
		if p := recover(); p != nil {
			s.d.Log.Error("ambiance", "panique", p)
			s.jr.add(fmt.Sprintf("départ raté : %v", p))
			notice = NoticeFailed
		}
	}()
	ffmpeg := s.tool.find()
	if ffmpeg == "" {
		return NoticeFFmpeg
	}
	enc := pickEncoder(s.tool.encoders())
	name, dlna, cast, ok := s.d.Link.Target()
	if !ok {
		return NoticePickTV
	}
	if !dlna && !cast {
		return NoticeFailed
	}
	if !dlna {
		hls = true
	}
	th, md := set.Theme, set.Mood
	ctx, cancel := context.WithCancel(context.Background())
	r := &runner{s: s, ctx: ctx, cancel: cancel, theme: th, mood: md, hls: hls, ffmpeg: ffmpeg, done: make(chan struct{}),
		pcm: newPCM(), spec: newSpectrum(), ov: newOverlay(s.d.Clock()), id: id}
	r.ov.accent = accent
	r.slide.Store(int64(set.Seconds) * 1000)
	r.clock.Store(set.Clock)
	fail := func(n string) string {
		cancel()
		r.stopAudio()
		return n
	}
	// La radio d'abord (comme le téléphone) : le flux a son son dès le départ.
	s.mu.Lock()
	forced := s.forced
	s.forced = nil
	s.mu.Unlock()
	var feed *Feed
	open := func(st Station) (*Feed, error) { return openFeed(ctx, s.httpc(), s.ua, st) }
	switch {
	case forced != nil && md != "NONE" && md != "MY_MUSIC":
		feed, _ = open(*forced)
	case md == "NONE", md == "MY_MUSIC":
	case md == "MY_RADIO":
		if st := set.myRadio(); st != nil {
			feed, _ = open(*st)
		}
	default:
		if m, ok := moodByID(md); ok {
			if len(m.Picks) > 0 {
				feed = openPreferred(ctx, open, m.Picks, nil)
			} else {
				list := s.dir.moodStations(ctx, m)
				feed = openFirst(ctx, open, list[:min(10, len(list))])
			}
		}
	}
	if !s.current(id) {
		if feed != nil {
			feed.Stop()
		}
		return fail("")
	}
	music := md == "MY_MUSIC" && len(set.Music) > 0
	if md == "MY_MUSIC" && !music {
		return fail(NoticeNoMusic)
	}
	if feed == nil && md != "NONE" && md != "MY_MUSIC" {
		s.jr.add("aucune radio « " + md + " » joignable : sans musique")
	}
	if th == "VISUALIZER" {
		if feed == nil && !music {
			return fail(NoticeVizMusic)
		}
		r.viz = newVisualizer(Color)
		r.viz.accent = col(accent)
		r.viz.setPlaylist(set.Viz)
		r.viz.autoMs = int64(set.Seconds) * 1000
	} else {
		r.imgs = newImages(th, s.com, s.d.Photos)
		img, credit := r.imgs.next(ctx)
		if img == nil {
			if feed != nil {
				feed.Stop()
			}
			if th == "MINE" {
				return fail(NoticeNoPhotos)
			}
			return fail(NoticeFailed)
		}
		r.show(&picture{img: prepare(img), credit: credit})
	}
	if !s.current(id) {
		if feed != nil {
			feed.Stop()
		}
		return fail("")
	}
	srv, err := s.server()
	if err != nil {
		return fail(NoticeFailed)
	}
	if err := r.startEncoder(enc, srv); err != nil {
		s.jr.add("FFmpeg ne démarre pas : " + err.Error())
		if feed != nil {
			feed.Stop()
		}
		return fail(NoticeFailed)
	}
	s.mu.Lock()
	s.run = r
	s.state.TV = name
	s.mu.Unlock()
	go r.frames()
	if feed != nil {
		r.feed.Store(feed)
		go r.radio(feed, set)
	} else if music {
		go r.music(set.Music)
	}
	if r.imgs != nil {
		go r.slides()
	}
	// La télé reçoit le flux une fois qu'il a de quoi commencer (Google Cast : trois morceaux).
	if !r.waitReady() {
		s.jr.add("le flux ne démarre pas : " + r.enc.stderr.String())
		r.stop()
		s.clearRun(r)
		return NoticeFailed
	}
	ts, hl := "", ""
	if r.hls {
		hl = srv.base() + "/hls/live.m3u8"
	} else {
		ts = srv.base() + "/live.ts"
	}
	err = s.d.Link.Send(ctx, ts, hl, s.d.Title())
	if err != nil && ctx.Err() == nil && !r.hls && cast {
		// Télé DLNA qui refuse, mais qui a aussi Google Cast : on repart en HLS pour elle.
		s.jr.add("la télé refuse le flux DLNA (" + err.Error() + ") : essai en Google Cast")
		r.stop()
		s.clearRun(r)
		if s.current(id) {
			s.launch(true)
		}
		return ""
	}
	if err != nil {
		if ctx.Err() != nil {
			return ""
		}
		s.jr.add("télé refuse le flux : " + err.Error())
		r.stop()
		s.clearRun(r)
		return NoticeFailed
	}
	s.mu.Lock()
	if s.run == r {
		s.state.Phase = "playing"
	}
	s.mu.Unlock()
	stName := "aucune"
	if f := r.feed.Load(); f != nil {
		stName = f.Station.Name
	} else if music {
		stName = "ma musique"
	}
	s.jr.add(fmt.Sprintf("départ sur %s : %s, radio %s, %s", name, th, stName, map[bool]string{true: "Google Cast (HLS 720p)", false: "DLNA (MPEG-TS 1080p)"}[r.hls]))
	s.d.OnChange()
	go r.watch()
	return ""
}

func (s *Service) httpc() *http.Client { return s.client }

// clearRun : r ne tourne plus.
func (s *Service) clearRun(r *runner) {
	s.mu.Lock()
	if s.run == r {
		s.run = nil
		s.state = State{}
		s.preview = nil
	}
	s.mu.Unlock()
	s.d.OnChange()
}

// Stop arrête l'ambiance (et la lecture sur la télé).
func (s *Service) Stop(ctx context.Context) {
	s.mu.Lock()
	s.launchID++
	r := s.run
	s.run = nil
	was := r != nil || s.state.Phase != ""
	s.state = State{}
	s.preview = nil
	s.mu.Unlock()
	if r != nil {
		r.stop()
		s.jr.add("ambiance arrêtée")
	}
	if was {
		s.d.Link.Stop(ctx)
	}
	s.d.OnChange()
}

// ended : l'ambiance s'est arrêtée d'elle-même (télé arrêtée, autre vidéo lancée) ; la télé n'est pas touchée.
func (s *Service) ended(r *runner, why, notice string) {
	s.jr.add(why)
	r.stop()
	s.clearRun(r)
	if notice != "" {
		s.notice(notice)
	}
}

// Apply : « Appliquer sur la télé » : mêmes photos et même musique → visualiseurs, durée et heure changent tout de
// suite, sans couper ; photos ou musique changées → l'ambiance repart.
func (s *Service) Apply() {
	set := s.Effective()
	s.mu.Lock()
	r := s.run
	s.mu.Unlock()
	same := r != nil && r.theme == set.Theme && r.mood == set.Mood
	if same && set.Mood == "MY_RADIO" {
		my := set.myRadio()
		same = my != nil && my.URL == r.radioURL
	}
	if !same {
		s.Start()
		return
	}
	r.slide.Store(int64(set.Seconds) * 1000)
	r.clock.Store(set.Clock)
	if r.viz != nil {
		r.viz.setPlaylist(set.Viz)
		r.viz.mu.Lock()
		r.viz.autoMs = int64(set.Seconds) * 1000
		r.viz.mu.Unlock()
	}
	s.jr.add("réglages appliqués sans couper")
	s.d.OnChange()
}

// Skip : photo suivante tout de suite ; visualiseur : le suivant (un seul choisi : le style suivant, qui devient le choix).
func (s *Service) Skip() {
	s.mu.Lock()
	r := s.run
	s.mu.Unlock()
	if r == nil {
		return
	}
	if r.viz != nil {
		r.viz.mu.Lock()
		n := len(r.viz.playlist)
		r.viz.mu.Unlock()
		if n > 1 {
			r.viz.next()
		} else {
			cur := r.viz.current()
			next := VizStyles[(slices.Index(VizStyles, cur)+1)%len(VizStyles)]
			s.Update(func(st *Settings) { st.Viz = []string{next} })
			r.viz.setPlaylist([]string{next})
		}
		s.d.OnChange()
		return
	}
	select {
	case r.skip <- struct{}{}:
	default:
	}
}

// ---------------------------------------------------------------- radios

func (s *Service) canSwitch(r *runner) bool {
	if r.feed.Load() == nil {
		return false
	}
	switch r.mood {
	case "MY_RADIO":
		return len(s.st.get().Radios) > 1
	case "NONE", "MY_MUSIC":
		return false
	}
	return true
}

// RadioChoices : les radios proposées pour la musique en cours (style ou « Mes radios »).
func (s *Service) RadioChoices(ctx context.Context) []Station {
	s.mu.Lock()
	r := s.run
	s.mu.Unlock()
	if r == nil {
		return nil
	}
	switch r.mood {
	case "MY_RADIO":
		return s.st.get().Radios
	case "NONE", "MY_MUSIC":
		return nil
	}
	m, ok := moodByID(r.mood)
	if !ok {
		return nil
	}
	if len(m.Picks) > 0 {
		return m.Picks
	}
	l := s.dir.moodStations(ctx, m)
	return l[:min(12, len(l))]
}

// MoodStations : les radios d'un style (pour « Écouter » dans l'écran).
func (s *Service) MoodStations(ctx context.Context, mood string) []Station {
	m, ok := moodByID(mood)
	if !ok {
		return nil
	}
	l := s.dir.moodStations(ctx, m)
	return l[:min(12, len(l))]
}

// Search : radios de l'annuaire par nom.
func (s *Service) Search(ctx context.Context, name string) []Station { return s.dir.search(ctx, name) }

// SwitchRadio passe sur la radio choisie, sans couper l'image (sur le PC, tout son est décodé : pas de question de
// format comme sur le téléphone).
func (s *Service) SwitchRadio(target Station) {
	s.mu.Lock()
	r := s.run
	if r == nil || s.state.RadioBusy {
		s.mu.Unlock()
		return
	}
	fd := r.feed.Load()
	if fd == nil || fd.Station.URL == target.URL {
		s.mu.Unlock()
		return
	}
	s.state.RadioBusy = true
	s.mu.Unlock()
	s.d.OnChange()
	go func() {
		defer func() {
			s.mu.Lock()
			s.state.RadioBusy = false
			s.mu.Unlock()
			s.d.OnChange()
		}()
		next, err := openFeed(r.ctx, s.httpc(), s.ua, target)
		if err != nil {
			s.jr.add("radio " + target.Name + " : ne répond pas")
			s.notice(NoticeRadio)
			return
		}
		if r.feed.Load() != fd {
			next.Stop()
			return
		}
		s.jr.add("radio choisie : " + target.Name)
		s.mu.Lock()
		s.handoff = next
		s.mu.Unlock()
		fd.Stop()
	}()
}

// Listen : le son d'une radio pour « Écouter » dans la fenêtre (sans les titres glissés dans le flux).
func (s *Service) Listen(ctx context.Context, st Station, w io.Writer, kind func(int)) error {
	f, err := openFeed(ctx, s.httpc(), s.ua, st)
	if err != nil {
		return err
	}
	defer f.Stop()
	kind(f.Type)
	stop := context.AfterFunc(ctx, f.Stop)
	defer stop()
	return f.copy(&pipeWriter{w})
}

// server : le serveur local du flux, ouvert une fois.
func (s *Service) server() (*server, error) {
	s.srvMu.Lock()
	defer s.srvMu.Unlock()
	if s.srv != nil {
		return s.srv, nil
	}
	srv, err := newServer()
	if err != nil {
		return nil, err
	}
	s.srv = srv
	return srv, nil
}

// Close arrête tout (fermeture du programme).
func (s *Service) Close() {
	s.mu.Lock()
	r := s.run
	s.run = nil
	s.mu.Unlock()
	if r != nil {
		r.stop()
	}
	s.tool.stopDownload()
	s.srvMu.Lock()
	if s.srv != nil {
		s.srv.close()
		s.srv = nil
	}
	s.srvMu.Unlock()
}

// ---------------------------------------------------------------- une ambiance qui tourne

// accent : la couleur de l'appli sur le PC (ambre), pour la note du morceau et les visualiseurs.
const accent = 0xFFFFB86B

type runner struct {
	s           *Service
	id          int64
	ctx         context.Context
	cancel      context.CancelFunc
	theme, mood string
	hls         bool
	album       bool // le diaporama fluide de l'album (album.go) : photos entières, fondu rapide, rien par-dessus
	ffmpeg      string
	radioURL    string

	enc    *encoder
	fan    *fanout
	hlsDir string
	pcm    *pcm
	spec   *spectrum
	viz    *visualizer
	ov     *overlay
	imgs   *images
	skip   chan struct{}

	mu        sync.Mutex
	cur, prev *picture
	track     string
	slide     atomic.Int64 // ms
	clock     atomic.Bool
	feed      atomic.Pointer[Feed]
	once      sync.Once
	done      chan struct{}
	ready     chan struct{}
	readyOnce sync.Once
}

func (r *runner) trackNow() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.track
}

func (r *runner) creditNow() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cur != nil {
		return r.cur.credit
	}
	return ""
}

// show : la photo suivante arrive (fondu depuis la précédente).
func (r *runner) show(p *picture) {
	r.mu.Lock()
	p.at = time.Now()
	r.prev, r.cur = r.cur, p
	r.mu.Unlock()
	r.s.d.OnChange()
}

func (r *runner) startEncoder(enc string, srv *server) error {
	r.skip = make(chan struct{}, 1)
	r.ready = make(chan struct{})
	log := func(m string) { r.s.jr.add(m) }
	if r.hls {
		dir, err := os.MkdirTemp(r.s.d.DataDir, "ambiance-hls-")
		if err != nil {
			return err
		}
		r.hlsDir = dir
		e, err := startEncoder(r.ffmpeg, enc, dir, nil, log)
		if err != nil {
			os.RemoveAll(dir)
			return err
		}
		r.enc = e
		codec := "avc1.64001F"
		srv.set(nil, dir, func() string {
			if b, err := os.ReadFile(filepath.Join(dir, "seg0.ts")); err == nil {
				codec = avcCodec(b, codec)
			}
			return "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-INDEPENDENT-SEGMENTS\n" +
				"#EXT-X-STREAM-INF:BANDWIDTH=4500000,AVERAGE-BANDWIDTH=4300000,CODECS=\"" + codec + ",mp4a.40.2\",RESOLUTION=1280x720,FRAME-RATE=25.000\n" +
				"media.m3u8\n"
		})
		return nil
	}
	pr, pw := io.Pipe()
	r.fan = newFanout(log)
	e, err := startEncoder(r.ffmpeg, enc, "", pw, log)
	if err != nil {
		pw.Close()
		return err
	}
	r.enc = e
	go func() {
		<-e.done
		pw.Close()
	}()
	go r.fan.run(pr)
	srv.set(r.fan, "", nil)
	return nil
}

// waitReady : le flux a de quoi commencer (DLNA : une seconde d'image ; Google Cast : trois morceaux, 20 s au plus).
func (r *runner) waitReady() bool {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-r.ctx.Done():
			return false
		case <-r.enc.done:
			return false
		case <-time.After(250 * time.Millisecond):
		}
		if r.hls {
			if segments(r.hlsDir) >= 3 {
				return true
			}
		} else if r.fan.ready() {
			return true
		}
	}
	return !r.hls && r.fan.ready()
}

// stop arrête tout ce qui tourne pour cette ambiance (pas la télé).
func (r *runner) stop() {
	r.once.Do(func() {
		r.cancel()
		r.stopAudio()
		if r.enc != nil {
			<-r.done // la boucle d'images a fini d'écrire
			r.enc.stop()
		}
		if r.fan != nil {
			r.fan.close()
		}
		if r.hlsDir != "" {
			os.RemoveAll(r.hlsDir)
		}
	})
}

func (r *runner) stopAudio() {
	if f := r.feed.Load(); f != nil {
		f.Stop()
	}
	r.pcm.close()
}

// frames : la boucle des images, 25 par seconde, au rythme de l'horloge ; le son suit image par image.
func (r *runner) frames() {
	defer close(r.done)
	start := time.Now()
	var last *image.RGBA
	lastPreview := time.Time{}
	for n := int64(0); ; n++ {
		if r.ctx.Err() != nil {
			return
		}
		due := start.Add(time.Duration(n) * 40 * time.Millisecond)
		if d := time.Until(due); d > 0 {
			select {
			case <-time.After(d):
			case <-r.ctx.Done():
				return
			}
		}
		snd := make([]int16, perFrame*2)
		r.pcm.read(snd)
		sf := r.spec.push(snd)
		img := r.enc.frame()
		// Très en retard sur l'horloge (PC occupé) : on redonne l'image d'avant pour rattraper, sans trou dans le flux.
		if last != nil && time.Since(due) > 400*time.Millisecond {
			copy(img.Pix, last.Pix)
		} else {
			now := start.Add(time.Duration(n) * 40 * time.Millisecond)
			if r.album {
				r.mu.Lock()
				prev, cur := r.prev, r.cur
				r.mu.Unlock()
				drawAlbum(img, prev, cur, now)
			} else if r.viz != nil {
				r.viz.draw(img, &sf, float64(n)/25)
			} else {
				r.mu.Lock()
				prev, cur := r.prev, r.cur
				r.mu.Unlock()
				drawPhotos(img, prev, cur, now, time.Duration(r.slide.Load())*time.Millisecond)
			}
			// L'aperçu de la fenêtre : la photo seule, sans l'heure ni le morceau (la fenêtre les écrit à côté). Pas
			// d'aperçu du visualiseur, comme sur le téléphone : la fenêtre montre sa couleur et l'icône de l'Ambiance.
			if !r.album && r.viz == nil && time.Since(lastPreview) > time.Second {
				lastPreview = time.Now()
				small := image.NewRGBA(image.Rect(0, 0, 480, 270))
				xdraw.ApproxBiLinear.Scale(small, small.Rect, img, img.Rect, xdraw.Src, nil)
				go r.s.setPreview(r, small)
			}
			if !r.album {
				credit := ""
				r.mu.Lock()
				if r.cur != nil {
					credit = r.cur.credit
				}
				song := r.track
				r.mu.Unlock()
				r.ov.draw(img, time.Now(), r.clock.Load(), credit, song)
			}
		}
		last = img
		if !r.enc.push(r.ctx, img, snd) {
			if r.ctx.Err() == nil {
				r.s.jr.add("FFmpeg s'est arrêté : " + r.enc.stderr.String())
				go r.s.ended(r, "ambiance arrêtée : la vidéo ne se fabrique plus", NoticeFailed)
			}
			return
		}
	}
}

func (s *Service) setPreview(r *runner, img *image.RGBA) {
	var b bytes.Buffer
	if jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}) != nil {
		return
	}
	s.mu.Lock()
	if s.run == r {
		s.preview = b.Bytes()
		s.previewID++
	}
	s.mu.Unlock()
}

// slides : une photo toutes les « durée » secondes ; la suivante est préparée à l'avance.
func (r *runner) slides() {
	var next *picture
	prepareNext := func() {
		if img, credit := r.imgs.next(r.ctx); img != nil {
			next = &picture{img: prepare(img), credit: credit}
		}
	}
	prepareNext()
	shown := time.Now()
	for r.ctx.Err() == nil {
		select {
		case <-r.ctx.Done():
			return
		case <-r.skip:
			shown = time.Time{}
		case <-time.After(500 * time.Millisecond):
		}
		if time.Since(shown) < time.Duration(r.slide.Load())*time.Millisecond {
			continue
		}
		if next == nil {
			prepareNext()
		}
		if next != nil {
			r.show(next)
			next = nil
		}
		shown = time.Now()
		prepareNext()
	}
}

// ---------------------------------------------------------------- le son

var (
	spaces1       = regexp.MustCompile(`\s+`)
	somaFM        = regexp.MustCompile(`(?i)^somafm\b`)
	stationID     = regexp.MustCompile(`(?i)\bID\s*\d*$`)
	trailingBrace = regexp.MustCompile(`\s*\{[^}]*\}\s*$`)
	trailingTag   = regexp.MustCompile(`\s*\[([^\]]{1,24})\]\s*$`)
	featTag       = regexp.MustCompile(`^[Ff](?:ea)?t\.?\s`)
	quotedTitle   = regexp.MustCompile(`^"(.+?)"\s*-\s*(.+?)\s*-?\s*$`)
)

// cleanTitle : le titre tel qu'on l'affiche : sans les codes que certaines radios collent à la fin (« [48] »,
// « {+info: …} »), « "Titre" - Compositeur - » remis en « Compositeur - Titre » ; "" pour un indicatif de la radio.
func cleanTitle(raw string) string {
	t := strings.TrimSpace(spaces1.ReplaceAllString(raw, " "))
	if strings.HasPrefix(t, "--") || strings.Contains(strings.ToLower(t), "www.") || somaFM.MatchString(t) || stationID.MatchString(t) {
		return ""
	}
	t = trailingBrace.ReplaceAllString(t, "")
	for {
		m := trailingTag.FindStringSubmatchIndex(t)
		if m == nil || featTag.MatchString(t[m[2]:m[3]]) { // « [feat. X] » fait partie du titre
			break
		}
		t = t[:m[0]]
	}
	if m := quotedTitle.FindStringSubmatch(t); m != nil {
		t = m[2] + " - " + m[1]
	}
	return strings.TrimRight(strings.TrimSpace(t), "- ")
}

func onlyLetters(s string) string { return strings.ReplaceAll(fold(s), " ", "") }

// titles : le morceau annoncé par la radio, gardé s'il n'est pas le nom de la radio elle-même.
func (r *runner) titles(f *Feed) func(string) {
	return func(raw string) {
		c := cleanTitle(raw)
		if c == "" {
			return // indicatif de la radio : on garde le titre d'avant
		}
		name := onlyLetters(f.Station.Name)
		cc := onlyLetters(c)
		r.mu.Lock()
		if len([]rune(c)) > 2 && cc != name && !strings.Contains(name, cc) {
			r.track = c
		} else {
			r.track = ""
		}
		r.mu.Unlock()
		r.s.d.OnChange()
	}
}

// play : décode la radio jusqu'à sa fin (ou son arrêt).
func (r *runner) play(f *Feed) {
	format := "mp3"
	if f.Type == 0x0F {
		format = "aac"
	}
	_ = decode(r.ctx, r.ffmpeg, []string{"-f", format, "-i", "pipe:0"}, func(w io.Writer) error { return f.copy(w) }, r.pcm, nil)
	f.Stop()
}

// radio : la radio tourne tant que l'ambiance tourne ; coupée pour de bon, on reprend la même puis d'autres du même
// style (ou la radio choisie dans la liste).
func (r *runner) radio(first *Feed, set Settings) {
	s := r.s
	if r.mood == "MY_RADIO" {
		r.radioURL = first.Station.URL
	}
	fd := first
	fd.OnTitle(r.titles(fd))
	tries := 0
	open := func(st Station) (*Feed, error) { return openFeed(r.ctx, s.httpc(), s.ua, st) }
	for r.ctx.Err() == nil {
		r.play(fd)
		if r.ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		handed := s.handoff
		s.handoff = nil
		s.mu.Unlock()
		next := handed
		if next == nil {
			s.jr.add("radio " + fd.Station.Name + " coupée : on en cherche une autre")
			if !sleepCtx(r.ctx, 2*time.Second) {
				return
			}
			if r.mood == "MY_RADIO" {
				if my := s.st.get().myRadio(); my != nil {
					next = openFirst(r.ctx, open, []Station{*my})
				}
			} else if m, ok := moodByID(r.mood); ok {
				var others []Station
				for _, st := range s.dir.moodStations(r.ctx, m) {
					if st.URL != fd.Station.URL {
						others = append(others, st)
					}
				}
				next = openPreferred(r.ctx, open, []Station{fd.Station}, others[:min(12, len(others))])
			}
		}
		if next == nil {
			if tries++; tries > 20 || !sleepCtx(r.ctx, 15*time.Second) {
				return
			}
			continue
		}
		tries = 0
		next.OnTitle(r.titles(next))
		r.feed.Store(next)
		fd = next
		if handed != nil {
			r.pcm.reset() // la radio choisie tout de suite, sans finir la réserve de l'ancienne
			r.mu.Lock()
			r.track = ""
			r.mu.Unlock()
		}
		s.d.OnChange()
	}
}

// music : « Ma musique » : les morceaux choisis, mélangés, en boucle.
func (r *runner) music(tracks []Track) {
	fails := 0
	for r.ctx.Err() == nil {
		order := slices.Clone(tracks)
		rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for _, t := range order {
			if r.ctx.Err() != nil {
				return
			}
			if _, err := os.Stat(t.Path); err != nil {
				if fails++; fails > len(tracks)*2 {
					return
				}
				continue
			}
			name := t.Name
			r.mu.Lock()
			r.track = name
			r.mu.Unlock()
			r.s.d.OnChange()
			began := time.Now()
			_ = decode(r.ctx, r.ffmpeg, []string{"-i", t.Path}, nil, r.pcm, func(title, artist string) {
				label := name
				if title != "" && artist != "" {
					label = artist + " - " + title
				} else if title != "" {
					label = title
				}
				r.mu.Lock()
				r.track = label
				r.mu.Unlock()
				r.s.d.OnChange()
			})
			if time.Since(began) < 2*time.Second && r.ctx.Err() == nil {
				if fails++; fails > len(tracks)*2 {
					r.s.jr.add("aucun morceau de « Ma musique » ne se lit")
					return
				}
			} else {
				fails = 0
			}
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// ---------------------------------------------------------------- veille sur la télé

// watch : veille sur la télé pendant l'ambiance (télés DLNA) : certaines (vu sur une Philips, au bout d'une heure
// environ) arrêtent d'elles-mêmes de lire le flux en direct, sans rien dire : on relance la lecture. Arrêtée à la
// télécommande : l'ambiance s'arrête aussi. Autre chose lancé sur la télé : l'ambiance s'efface.
func (r *runner) watch() {
	s := r.s
	link := s.d.Link
	if r.hls {
		// Google Cast : lecteur fermé ou lecture arrêtée sur la télé → l'ambiance s'arrête (sans relance).
		played := false
		for sleepCtx(r.ctx, 5*time.Second) {
			switch st := link.Status(); st {
			case "playing":
				played = true
			case "other":
				s.ended(r, "autre chose passe sur la télé : ambiance finie", "")
				return
			case "":
				if played {
					s.ended(r, "ambiance arrêtée sur la télé (Google Cast)", "")
					return
				}
			}
		}
		return
	}
	resend := func() {
		link.Stop(r.ctx)
		if !sleepCtx(r.ctx, 1500*time.Millisecond) {
			return
		}
		if err := link.Send(r.ctx, s.srvBase()+"/live.ts", "", s.d.Title()); err != nil {
			s.jr.add("nouvel envoi refusé : " + err.Error())
		}
	}
	// La Philips abandonne parfois un envoi (l'adresse reçue, jamais lue) : pas venue chercher le flux au bout de 8 s,
	// on le lui renvoie (deux fois au plus).
	for attempt := 1; attempt <= 2; attempt++ {
		for waited := 0; waited < 8000 && r.fan.clients() == 0 && r.ctx.Err() == nil; waited += 500 {
			sleepCtx(r.ctx, 500*time.Millisecond)
		}
		if r.ctx.Err() != nil || r.fan.clients() > 0 {
			break
		}
		s.jr.add(fmt.Sprintf("la télé n'est pas venue chercher le flux : nouvel envoi (%d)", attempt))
		resend()
	}
	var played, away time.Time
	stops := 0
	var relaunches []time.Time
	for sleepCtx(r.ctx, 3*time.Second) {
		now := time.Now()
		state := link.Status()
		if state == "other" {
			s.ended(r, "autre chose passe sur la télé : ambiance finie", "")
			return
		}
		if r.fan.clients() > 0 { // la télé lit le flux
			away, stops = time.Time{}, 0
			if played.IsZero() && state == "playing" {
				played = now
			}
			continue
		}
		if state == "paused" { // en pause à la télécommande : on la laisse
			away, stops = time.Time{}, 0
			continue
		}
		if away.IsZero() {
			away = now
			s.jr.add("la télé ne lit plus le flux (" + or(state, "plus suivie") + ")")
		}
		// Elle lisait et se dit arrêtée : quelqu'un a quitté l'ambiance à la télécommande. Au-delà de 30 min, c'est
		// peut-être une télé qui coupe seule (vu sur une Philips) : une relance, après quoi un nouvel arrêt sera le bon.
		stopped := state == "stopped" || state == ""
		if stopped && !played.IsZero() && now.Sub(played) < 30*time.Minute {
			stops++
		} else {
			stops = 0
		}
		if stops >= 2 {
			s.ended(r, "ambiance arrêtée sur la télé", "")
			return
		}
		// « En lecture » sans être branchée : on lui laisse une minute ; arrêtée ou coincée : 20 s.
		wait := 20 * time.Second
		if state == "playing" {
			wait = time.Minute
		}
		if now.Sub(away) < wait {
			continue
		}
		if state == "playing" && !played.IsZero() {
			s.ended(r, "la télé ne lit plus l'ambiance depuis une minute", "")
			return
		}
		relaunches = slices.DeleteFunc(relaunches, func(t time.Time) bool { return now.Sub(t) > 10*time.Minute })
		if len(relaunches) >= 2 {
			s.ended(r, "la télé s'arrête sans cesse : ambiance arrêtée", NoticeStoppedTV)
			link.Stop(context.Background())
			return
		}
		relaunches = append(relaunches, now)
		s.jr.add("la télé ne lit plus le flux (" + or(state, "plus suivie") + ") : Stop puis relance")
		resend()
		played, away, stops = time.Time{}, time.Time{}, 0
	}
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

func (s *Service) srvBase() string {
	s.srvMu.Lock()
	defer s.srvMu.Unlock()
	if s.srv == nil {
		return ""
	}
	return s.srv.base()
}

// ---------------------------------------------------------------- journal

// journal : ce qui arrive à l'ambiance (départs, radio coupée, télé qui s'arrête…), pour comprendre un retour
// d'utilisateur. 256 Ko au plus, puis l'ancien est gardé à côté.
type journal struct {
	mu   sync.Mutex
	path string
}

func newJournal(dir string) *journal {
	if dir == "" {
		return &journal{}
	}
	return &journal{path: filepath.Join(dir, "ambiance-journal.txt")}
}

func (j *journal) add(msg string) {
	if j.path == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if fi, err := os.Stat(j.path); err == nil && fi.Size() > 256<<10 {
		_ = os.Rename(j.path, strings.TrimSuffix(j.path, ".txt")+"-ancien.txt")
	}
	f, err := os.OpenFile(j.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(time.Now().Format("01-02 15:04:05") + "  " + msg + "\n")
}
