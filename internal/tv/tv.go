// Package tv envoie une vidéo ou une chaîne sur une télé de la maison, et la pilote : pause, avance, volume. Deux langages :
// DLNA (presque toutes les télés) et Google Cast. Tout reste sur le réseau de la maison.
package tv

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/netx"
)

// État de la lecture sur la télé.
const (
	Loading = "loading"
	Playing = "playing"
	Paused  = "paused"
	Stopped = "stopped"
	Failed  = "failed" // la télé a accepté la vidéo, mais ne la lit pas
)

// ErrGone : la télé choisie ne répond pas.
var ErrGone = errors.New("télé injoignable")

// Media est ce qu'on envoie. Les chemins sont ceux de notre serveur de vidéos ; l'adresse du PC dépend de la télé.
type Media struct {
	Key, Title, Poster string
	Path, Mime         string
	HLS                string // même chaîne en HLS, pour Google Cast
	Subtitle           string // sous-titres en SRT, pour une télé DLNA
	SubtitleVTT        string // les mêmes en WebVTT, pour Google Cast
	SubtitleName       string // leur nom (« Français »), montré par le lecteur Google Cast
	SubtitleLang       string // leur langue (« fr »)
	Start              float64
	Live               bool
	// Continuous : Path est un flux continu sans fin connue (vidéo HLS d'un site pour une télé DLNA, voir
	// Streams.OpenFrom), qui commence à Offset secondes de la vidéo : la télé compte depuis 0, on ajoute Offset ; elle ne
	// sait pas s'y déplacer, Restart rend alors le même envoi à partir d'une autre place. Dur : la durée de la vidéo.
	// Google Cast, lui, lit la liste HLS (HLS) et part de Start seul.
	Continuous bool
	Offset     float64
	Dur        float64
	Restart    func(at float64) Media
	Hold       func() bool       // vrai : la vidéo attend en pause, au bon endroit (réglage des sous-titres en cours)
	Quiet      bool              // un échec n'est pas montré sur l'écran « En cours » (l'Ambiance dit le sien)
	Retype     func(mime string) // le fichier doit être servi sous ce nom de format (voir dlna.mime)
	Caption    func(url string)  // adresse complète des sous-titres, annoncée aussi avec la vidéo (CaptionInfo.sec)
}

// photo : une image à montrer, pas une vidéo à lire.
func (m Media) photo() bool { return strings.HasPrefix(m.Mime, "image/") }

// Status est l'état donné par la télé.
type Status struct {
	State  string
	Pos    float64
	Dur    float64
	Volume int
	// NoVolume : la télé ne règle pas son volume (pas de RenderingControl, réglage refusé ou sans effet) : pas de jauge.
	NoVolume bool
	Ended    bool
	Track    string // adresse de la vidéo que la télé dit lire (DLNA), vide si elle ne la donne pas
}

type player interface {
	host() string
	play(ctx context.Context, m Media, base string) error
	resume(context.Context) error
	pause(context.Context) error
	stop(context.Context) error
	seek(context.Context, float64) error
	volume(context.Context, int) error
	status(context.Context) (Status, error)
	close()
}

// Device est une télé, telle que la montre la fenêtre et telle qu'on la retient.
type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location,omitempty"` // description DLNA
	Cast     string `json:"cast,omitempty"`     // adresse Google Cast
	Online   bool   `json:"online"`             // allumée (voir awake.go) ; une télé qui répond en veille ne l'est pas
}

type device struct {
	Device
	dlna *dlna
	cast *gcast
}

// Now est ce qui passe sur la télé.
type Now struct {
	Key    string  `json:"key"`
	TV     string  `json:"tv"`
	Title  string  `json:"title"`
	Poster string  `json:"poster,omitempty"`
	State  string  `json:"state"`
	Pos    float64 `json:"pos"`
	Dur    float64 `json:"dur"`
	At     int64   `json:"at"` // heure de Pos (ms)
	// Since : début de cette lecture (ms), gardé quand la même vidéo est renvoyée ; avec la télé, il distingue une lecture
	// d'une autre (le téléphone ne repropose pas « Rejoindre la lecture » pour celle qu'on a écartée).
	Since  int64 `json:"since"`
	Volume int   `json:"volume"`
	Live   bool  `json:"live"`
	// Again : la même vidéo est renvoyée (sous-titres changés, décalés) : l'écran garde ses commandes pendant le chargement.
	Again bool `json:"again,omitempty"`
	// Error : pourquoi la lecture a échoué (code des phrases errors.*, comme les messages du téléphone), Detail : ce que la
	// télé ou la source a répondu.
	Error   string                 `json:"error,omitempty"`
	Detail  string                 `json:"detail,omitempty"`
	restart func(at float64) Media // flux continu d'une télé DLNA : s'y déplacer, c'est le renvoyer (Media.Restart)
	// Mime : le format envoyé ; Via : « DLNA » ou « Google Cast », pour l'aide (« Vidéo en cours : MP4 · via DLNA »).
	Mime string `json:"mime,omitempty"`
	Via  string `json:"via,omitempty"`
	// From : lancée par ce téléphone relié (son nom), pas par ce PC (elsewhere.go) ; même écran, mêmes commandes.
	From string `json:"from,omitempty"`

	hold   time.Time
	device string    // téléphone relié qui l'a lancée
	seen   time.Time // sa dernière annonce
	polled time.Time // dernier relevé de la télé par ce PC
}

// Manager trouve les télés et tient la lecture en cours.
type Manager struct {
	Log *slog.Logger
	// Base rend l'adresse de notre serveur de vidéos pour cette adresse du PC, en l'ouvrant au besoin.
	Base func(local string) (string, error)
	// OnChange : quelque chose de visible a changé. OnProgress : où en est la vidéo (pour « Reprendre »).
	OnChange   func()
	OnProgress func(key string, pos, dur float64, done bool)
	// Watch : pendant que la fenêtre regarde les télés (List), leur état est revu toutes les 15 s, comme le téléphone.
	Watch bool

	mu        sync.Mutex
	devices   map[string]*device
	searching bool
	scanMu    sync.Mutex      // une recherche à la fois
	checked   bool            // une revue a eu lieu depuis le démarrage
	castHosts map[string]bool // télés reconnues à leur service Google Cast (fermé en veille)
	lookedAt  time.Time
	watching  bool
	heard     time.Time // dernière revue lancée par une annonce (notify.go)
	now       *Now
	playing   player
	cancel    context.CancelFunc
}

// Known ajoute une télé retenue de la dernière fois.
func (m *Manager) Known(d Device) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.devices == nil {
		m.devices = map[string]*device{}
	}
	if d.ID != "" && m.devices[d.ID] == nil {
		d.Online = false
		m.devices[d.ID] = &device{Device: d}
	}
}

// List rend les télés allumées, par nom (comme le téléphone, seules celles-là sont proposées), et chosen, la télé
// choisie, même éteinte : elle est alors montrée « éteinte ? » (Online faux). Searching : une recherche est en cours.
func (m *Manager) List(chosen string) ([]Device, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.looked()
	out := make([]Device, 0, len(m.devices))
	for _, d := range m.devices {
		x := d.Device
		x.Online = m.up(d)
		if x.Online || x.ID == chosen {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name)+out[i].ID < strings.ToLower(out[j].Name)+out[j].ID
	})
	return out, m.searching
}

// Find rend une télé, allumée ou non.
func (m *Manager) Find(id string) (Device, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d := m.devices[id]; d != nil {
		x := d.Device
		x.Online = m.up(d)
		return x, true
	}
	return Device{}, false
}

// Search cherche les télés allumées. deep : cherche aussi celles qui ne s'annoncent pas (Philips récentes).
func (m *Manager) Search(deep bool) {
	m.mu.Lock()
	if m.searching {
		m.mu.Unlock()
		return
	}
	m.searching = true
	m.mu.Unlock()
	m.OnChange()
	go m.scan(deep, true)
}

// ErrNotFound : aucune télé compatible à l'adresse donnée.
var ErrNotFound = errors.New("aucune télé compatible à cette adresse")

// AddByIP cherche une télé à une adresse précise (« Ajouter une télé par adresse IP », comme Dlna.probe du téléphone) :
// les ports et chemins habituels d'une description DLNA. address : « 192.168.1.20 », ou avec son port.
func (m *Manager) AddByIP(ctx context.Context, address string) (Device, error) {
	host, ports := strings.TrimSpace(address), usualPorts
	if h, p, err := net.SplitHostPort(host); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return Device{}, ErrNotFound
		}
		host, ports = h, []int{n}
	}
	a, err := netip.ParseAddr(host)
	if err != nil || !a.Is4() || !netx.Local(a) {
		return Device{}, ErrNotFound
	}
	for _, port := range ports {
		at := net.JoinHostPort(host, strconv.Itoa(port))
		c, err := (&net.Dialer{Timeout: 800 * time.Millisecond}).DialContext(ctx, "tcp4", at)
		if err != nil {
			continue
		}
		c.Close()
		for _, path := range usualPaths {
			d, err := describe(ctx, "http://"+at+path)
			if err != nil {
				continue
			}
			// Gardée, avec le même état que les autres : allumée si elle lit ou si son service Google Cast répond ; sinon
			// la prochaine revue (tout de suite) la voit si elle répond à la recherche du réseau.
			id := m.add(map[string]bool{}, d.host(), d.name, d, nil)
			m.setOnline(id, m.probe(ctx, d))
			go m.scan(false, false)
			if x, ok := m.Find(id); ok {
				return x, nil
			}
		}
	}
	return Device{}, ErrNotFound
}

// add : une télé qui parle les deux langages n'est montrée qu'une fois. Son adresse la désigne. Rend son identifiant ;
// qu'elle soit allumée se décide à part (awake.go).
func (m *Manager) add(seen map[string]bool, host, name string, d *dlna, g *gcast) string {
	m.mu.Lock()
	id := ""
	for k, x := range m.devices {
		// Une télé gardée d'une ancienne version (identifiant « uuid: ») n'a pas encore son UDN tant que sa description
		// n'est pas relue : on la reconnaît aussi à l'adresse de sa description, sinon elle apparaît deux fois.
		if d != nil && x.dlna != nil && x.dlna.udn == d.udn || d != nil && d.location != "" && x.Location == d.location ||
			g != nil && x.cast != nil && x.cast.id == g.id || k == host {
			id = k
		}
	}
	if id == "" {
		id = host
		if m.devices == nil {
			m.devices = map[string]*device{}
		}
		m.devices[id] = &device{Device: Device{ID: id, Name: name}}
	}
	x := m.devices[id]
	seen[id] = true
	if d != nil {
		x.dlna, x.Location = d, d.location
		if x.cast == nil {
			x.Name = name
		}
	}
	if g != nil {
		x.Name = name // le nom Cast est celui que l'utilisateur a choisi
		if x.cast == nil || x.cast.address != g.address {
			x.cast = g
		}
		x.Cast = g.address
	}
	m.mu.Unlock()
	m.OnChange()
	return id
}

// players rend les façons de parler à cette télé, la meilleure pour cette vidéo d'abord.
func (m *Manager) players(ctx context.Context, id string, x Media) []player {
	m.mu.Lock()
	d := m.devices[id]
	if d == nil {
		m.mu.Unlock()
		return nil
	}
	dl, gc, loc, addr, name := d.dlna, d.cast, d.Location, d.Cast, d.Name
	m.mu.Unlock()
	if dl == nil && loc != "" {
		if f, err := describe(ctx, loc); err == nil {
			dl = f
		}
	}
	if gc == nil && addr != "" {
		gc = &gcast{id: id, name: name, address: addr}
	}
	m.mu.Lock()
	d.dlna, d.cast = dl, gc
	m.mu.Unlock()
	var out []player
	if dl != nil && (x.Path != "") {
		out = append(out, dl)
	}
	// Le lecteur de la télé connaît bien plus de formats que Google Cast.
	if gc != nil && (x.HLS != "" || !x.Live) {
		out = append(out, gc) // en secours, comme le téléphone
	}
	return out
}

func localFor(host string) string {
	c, err := net.Dial("udp4", net.JoinHostPort(host, "9"))
	if err != nil {
		return ""
	}
	defer c.Close()
	h, _, _ := net.SplitHostPort(c.LocalAddr().String())
	return h
}

// Play envoie une vidéo à la télé et rend quand elle l'a acceptée.
func (m *Manager) Play(ctx context.Context, id string, x Media) error {
	if m.asleep(ctx, id) {
		return ErrGone
	}
	list := m.players(ctx, id, x)
	if len(list) == 0 {
		m.setOnline(id, false)
		return ErrGone
	}
	d, _ := m.Find(id)
	// Pas de nouvelles de l'ancienne lecture, mais la télé n'est pas arrêtée entre deux vidéos.
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	run, cancel := context.WithCancel(context.Background())
	m.cancel, m.playing = cancel, nil
	// Un téléphone y passait quelque chose : ce PC la reprend (le téléphone le voit par cast_changed et lâche). La télé
	// tient la lecture d'un autre appareil : comme l'a fait la personne à la main, on l'arrête d'abord (voir replace).
	taken := m.fromPhone(id)
	at := time.Now().UnixMilli()
	now := &Now{Key: x.Key, TV: id, Title: x.Title, Poster: x.Poster, State: Loading, Pos: x.Start, At: at, Since: at, Volume: -1, Live: x.Live}
	if old := m.now; old != nil && old.Key == x.Key && old.TV == id && old.Error == "" {
		now.Again, now.Volume, now.Dur, now.Since = true, old.Volume, old.Dur, old.Since // la barre reste pendant le renvoi
	}
	m.now = now
	m.mu.Unlock()
	m.OnChange()
	var first error
	for _, p := range list {
		base, err := m.Base(localFor(p.host()))
		if d, ok := p.(*dlna); ok && err == nil && taken {
			taken = false
			_ = d.stop(run)
			pause(run, 1500*time.Millisecond)
		}
		if err == nil {
			err = p.play(run, x, base)
			// La télé a coupé la liaison sans répondre (vu sur une Philips : « EOF ») : elle est occupée, pas en refus. On
			// lui laisse un instant et on recommence, au lieu de passer à Google Cast, dont le lancement la laissait
			// ensuite coincée en chargement jusqu'à ce qu'on la redémarre.
			if _, ok := p.(*dlna); ok && err != nil && !refused(err) && pause(run, 1500*time.Millisecond) {
				err = p.play(run, x, base)
			}
		}
		if run.Err() != nil { // une autre vidéo a été lancée entre-temps, ou « Arrêter »
			return nil
		}
		if err == nil {
			m.mu.Lock()
			if m.now == now {
				m.playing = p
				now.Mime, now.Via = x.Mime, "DLNA"
				if _, ok := p.(*gcast); ok {
					now.Via = "Google Cast"
				} else if x.Continuous {
					now.restart = x.Restart
				}
			}
			m.mu.Unlock()
			m.Log.Info("vidéo envoyée à la télé", "télé", d.Name, "format", x.Mime, "reprise", int(x.Start))
			go m.follow(run, p, now, x, base)
			return nil
		}
		m.Log.Warn("la télé ne lit pas la vidéo", "télé", d.Name, "err", err)
		if first == nil {
			first = err
		}
	}
	if code, detail := reason(first); code != "" && !x.Quiet {
		m.failed(now, code, detail) // l'écran « En cours » dit pourquoi, avec les mots du téléphone
	} else {
		m.end(now)
	}
	return m.lost(id, gone(first))
}

// reason : ce que l'écran « En cours » dit d'un envoi refusé. Rien pour une télé injoignable (le message habituel suffit).
func reason(err error) (code, detail string) {
	var ne net.Error
	switch {
	case err == nil || errors.Is(err, ErrGone) || errors.As(err, &ne) || errors.Is(err, context.Canceled):
		return "", ""
	case refused(err): // « la télé refuse SetAVTransportURI : 500 714 Illegal MIME-type »
		_, d, _ := strings.Cut(err.Error(), " : ")
		return "tele_refuse_detail", strings.Join(strings.Fields(d), " ")
	case strings.HasPrefix(err.Error(), "le lecteur Cast"):
		return "cast_format", ""
	}
	return "tele_occupee", "" // liaison coupée sans réponse (EOF) : elle est occupée
}

// failed garde la vidéo à l'écran, en échec, avec la raison.
func (m *Manager) failed(now *Now, code, detail string) {
	m.mu.Lock()
	if m.now == now {
		now.State, now.Error, now.Detail, m.playing = Failed, code, detail, nil
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
	}
	m.mu.Unlock()
	m.OnChange()
}

// SourceFailed : la source de la vidéo ou de la chaîne refuse de la donner (code HTTP), ou ne répond pas (code 0). Comme
// le téléphone : inutile d'insister, la télé échouerait ; on arrête et on dit pourquoi.
func (m *Manager) SourceFailed(code int) {
	m.mu.Lock()
	now, p := m.now, m.playing
	if now == nil || now.Error != "" || code != 0 && code != 401 && code != 403 && code != 404 && code != 410 {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	why, detail := "source_refuse", ""
	switch {
	case code == 0:
		why = "source_hors_ligne"
	case now.Live:
		why, detail = "chaine_refuse", strconv.Itoa(code)
	default:
		detail = strconv.Itoa(code)
	}
	m.Log.Warn("la source refuse la vidéo : arrêt", "code", code)
	m.failed(now, why, detail)
	if p != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_ = p.stop(ctx)
	}
}

// gone : une télé qui ne répond pas du tout n'a pas refusé, elle est injoignable.
func gone(err error) error {
	var ne net.Error
	if errors.As(err, &ne) {
		return ErrGone
	}
	return err
}

// ShowImage montre une photo (Mime image/…) sur la télé et rend quand elle l'a acceptée. Une photo ne se suit pas : la
// vidéo qui passait n'est plus suivie, et la barre de lecture s'en va.
func (m *Manager) ShowImage(ctx context.Context, id string, x Media) error {
	if m.asleep(ctx, id) {
		return ErrGone
	}
	list := m.players(ctx, id, x)
	if len(list) == 0 {
		m.setOnline(id, false)
		return ErrGone
	}
	d, _ := m.Find(id)
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	was := m.now != nil
	m.now, m.playing = nil, nil
	m.mu.Unlock()
	if was {
		m.OnChange()
	}
	var first error
	for _, p := range list {
		base, err := m.Base(localFor(p.host()))
		if err == nil {
			if err = p.play(ctx, x, base); err == nil {
				return nil
			}
		}
		m.Log.Warn("la télé ne montre pas la photo", "télé", d.Name, "err", err)
		if first == nil {
			first = err
		}
	}
	return m.lost(id, gone(first))
}

func (m *Manager) end(now *Now) {
	m.mu.Lock()
	if m.now == now {
		m.now, m.playing = nil, nil
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
	}
	m.mu.Unlock()
	m.OnChange()
}

// follow demande à la télé où elle en est, seulement pendant une lecture.
func (m *Manager) follow(ctx context.Context, p player, now *Now, x Media, base string) {
	start := x.Start
	// Une télé DLNA ne s'avance qu'une fois la lecture partie. Google Cast part du bon endroit tout seul.
	jump, offset := 0.0, 0.0
	if _, ok := p.(*dlna); ok {
		jump = start
		if x.Continuous { // le flux commence déjà à la bonne place : la télé compte depuis là
			jump, offset = 0, x.Offset
		}
	}
	sent, again := time.Now(), false
	begun, still, lost, other, saved, wait := false, 0, 0, 0, time.Now(), 1500*time.Millisecond
	pos, dur := start, x.Dur
	ended := false
	save := func(done bool) {
		saved = time.Now()
		if !now.Live && dur > 0 {
			m.OnProgress(now.Key, pos, dur, done)
		}
	}
	defer func() {
		if !ended {
			save(false)
		}
	}()
	for pause(ctx, wait) {
		s, err := p.status(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if lost++; lost > 8 {
				m.end(now)
				return
			}
			continue
		}
		lost = 0
		// La télé lit autre chose (lancé par un autre appareil, ou à la télécommande) : ce PC cesse de la suivre, sans rien
		// lui renvoyer (deux relevés de suite, passé le démarrage : avant, elle peut encore donner la vidéo d'avant).
		if s.State == Playing && time.Since(sent) > 10*time.Second && !sameAddress(s.Track, base+x.Path) {
			if other++; other >= 2 {
				m.Log.Info("la télé lit autre chose : ce PC cesse de la suivre")
				m.end(now)
				return
			}
			continue
		}
		other = 0
		// La télé a pris la vidéo sans jamais la lire (une Philips rate parfois le premier envoi) : on renvoie une fois, puis on
		// le dit au lieu d'attendre pour rien.
		if since := time.Since(sent); !begun && (s.State == Stopped && since > 7*time.Second || s.State == Loading && since > 30*time.Second) {
			m.Log.Warn("la télé ne démarre pas", "état", s.State, "essai", map[bool]int{false: 1, true: 2}[again])
			if again || p.play(ctx, x, base) != nil {
				if ctx.Err() == nil {
					ended = true
					m.failed(now, "tele_ne_demarre_pas", "")
				}
				return
			}
			again, sent, still = true, time.Now(), 0
			continue
		}
		if s.State == Playing && jump > 0 {
			if !begun {
				m.Log.Info("la télé lit la vidéo", "après", time.Since(sent).Round(time.Second).String())
				begun = true
			}
			pause(ctx, 600*time.Millisecond)
			if err := p.seek(ctx, jump); err != nil && ctx.Err() == nil {
				m.Log.Warn("reprise refusée par la télé", "err", err) // le film est lu depuis le début
			}
			jump = 0
			m.wait(now)
			if x.Hold != nil && x.Hold() {
				m.hold(ctx, p, now)
			}
			x.Hold = nil
			continue
		}
		if s.State == Playing && x.Hold != nil {
			if x.Hold() {
				m.hold(ctx, p, now)
			}
			x.Hold = nil
			continue
		}
		if s.State == Stopped {
			if still++; still >= 3 && begun || still >= 20 { // un arrêt bref arrive au démarrage et en avançant
				save(s.Ended || dur > 0 && pos > dur-15)
				ended = true
				m.end(now)
				return
			}
			continue
		}
		still = 0
		if s.State != Loading && !begun {
			m.Log.Info("la télé lit la vidéo", "après", time.Since(sent).Round(time.Second).String())
			begun = true
		}
		m.mu.Lock()
		held := time.Now().Before(now.hold) // juste après un déplacement, la télé donne encore l'ancienne place
		if s.Pos > 0 {
			s.Pos += offset
		}
		if held {
			s.Pos = now.Pos
		}
		m.mu.Unlock()
		if s.Pos > 0 {
			pos = s.Pos
		}
		if s.Dur > 0 && x.Dur <= 0 { // d'un flux continu, la télé ne connaît pas la durée : c'est celle de la liste
			dur = s.Dur
		}
		if s.NoVolume {
			s.Volume = -1
		} else if s.Volume < 0 { // pas demandé cette fois
			s.Volume = now.Volume
		}
		m.mu.Lock()
		at := time.Now().UnixMilli()
		guess := now.Pos
		if now.State == Playing {
			guess += float64(at-now.At) / 1000
		}
		// La fenêtre fait avancer la barre toute seule : on ne la réveille que si quelque chose a vraiment changé.
		changed := now.State != s.State || now.Dur != dur || now.Volume != s.Volume || guess-pos > 2.5 || pos-guess > 2.5
		now.State, now.Pos, now.Dur, now.At, now.Volume = s.State, pos, dur, at, s.Volume
		m.mu.Unlock()
		if changed {
			m.OnChange()
		}
		if time.Since(saved) > 15*time.Second {
			save(false)
		}
		wait = 2 * time.Second
	}
}

// hold met en pause une vidéo renvoyée pendant un réglage (sous-titres) : elle attend au bon endroit.
func (m *Manager) hold(ctx context.Context, p player, now *Now) {
	if err := p.pause(ctx); err == nil {
		m.mu.Lock()
		now.State, now.At = Paused, time.Now().UnixMilli()
		m.mu.Unlock()
		m.OnChange()
	}
}

// wait : pendant quelques secondes, la place donnée par la télé n'est pas la bonne.
func (m *Manager) wait(now *Now) {
	m.mu.Lock()
	now.hold = time.Now().Add(3 * time.Second)
	m.mu.Unlock()
}

// Now rend ce qui passe sur la télé.
func (m *Manager) Now() *Now {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.now == nil {
		return nil
	}
	n := *m.now
	return &n
}

// Order pilote la lecture : toggle, stop, seek (secondes), volume (0 à 100).
func (m *Manager) Order(ctx context.Context, what string, value float64) error {
	m.mu.Lock()
	p, now := m.playing, m.now
	m.mu.Unlock()
	if now == nil {
		return nil
	}
	if what == "stop" {
		m.end(now)
		if p == nil {
			return nil
		}
		return p.stop(ctx)
	}
	if p == nil {
		return nil
	}
	var err error
	set := func(f func()) {
		if err == nil {
			m.mu.Lock()
			if now.State == Playing {
				now.Pos += float64(time.Now().UnixMilli()-now.At) / 1000
			}
			now.At = time.Now().UnixMilli()
			f()
			m.mu.Unlock()
		}
	}
	switch what {
	case "toggle":
		m.mu.Lock()
		on := now.State == Paused
		m.mu.Unlock()
		if on {
			err = p.resume(ctx)
			set(func() { now.State = Playing })
		} else {
			err = p.pause(ctx)
			set(func() { now.State = Paused })
		}
	case "seek":
		if now.restart != nil && now.Error == "" {
			// Flux continu sur une télé DLNA : renvoyé à partir de la nouvelle place (la barre reste pendant ce temps).
			return m.Play(ctx, now.TV, now.restart(max(0, value)))
		}
		m.wait(now)
		err = p.seek(ctx, max(0, value))
		set(func() { now.Pos, now.hold = max(0, value), time.Now().Add(1500*time.Millisecond) })
	case "volume":
		v := min(100, max(0, int(value)))
		err = p.volume(ctx, v)
		set(func() { now.Volume = v })
		if err != nil { // la télé ne règle pas son volume : la jauge disparaît
			m.mu.Lock()
			now.Volume = -1
			m.mu.Unlock()
		}
	}
	m.OnChange()
	return err
}

// refused : la télé a répondu et dit non (format, commande), par opposition à une liaison coupée ou sans réponse.
func refused(err error) bool { return strings.HasPrefix(err.Error(), "la télé refuse ") }
