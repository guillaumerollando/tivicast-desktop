// Package tv envoie une vidéo ou une chaîne sur une télé de la maison, et la pilote : pause, avance, volume. Deux langages :
// DLNA (presque toutes les télés) et Google Cast. Tout reste sur le réseau de la maison.
package tv

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

// État de la lecture sur la télé.
const (
	Loading = "loading"
	Playing = "playing"
	Paused  = "paused"
	Stopped = "stopped"
)

// ErrGone : la télé choisie ne répond pas.
var ErrGone = errors.New("télé injoignable")

// Media est ce qu'on envoie. Les chemins sont ceux de notre serveur de vidéos ; l'adresse du PC dépend de la télé.
type Media struct {
	Key, Title, Poster string
	Path, Mime         string
	HLS                string // même chaîne en HLS, pour Google Cast
	Subtitle           string
	Start              float64
	Live               bool
}

// Status est l'état donné par la télé.
type Status struct {
	State  string
	Pos    float64
	Dur    float64
	Volume int
	Ended  bool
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
	Online   bool   `json:"online"`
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
	Volume int     `json:"volume"`
	Live   bool    `json:"live"`
}

// Manager trouve les télés et tient la lecture en cours.
type Manager struct {
	Log *slog.Logger
	// Base rend l'adresse de notre serveur de vidéos pour cette adresse du PC, en l'ouvrant au besoin.
	Base func(local string) (string, error)
	// OnChange : quelque chose de visible a changé. OnProgress : où en est la vidéo (pour « Reprendre »).
	OnChange   func()
	OnProgress func(key string, pos, dur float64, done bool)

	mu        sync.Mutex
	devices   map[string]*device
	searching bool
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

// List rend les télés, par nom.
func (m *Manager) List() ([]Device, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Device, 0, len(m.devices))
	for _, d := range m.devices {
		out = append(out, d.Device)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name)+out[i].ID < strings.ToLower(out[j].Name)+out[j].ID
	})
	return out, m.searching
}

// Find rend une télé.
func (m *Manager) Find(id string) (Device, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d := m.devices[id]; d != nil {
		return d.Device, true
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
	known := []string{}
	for _, d := range m.devices {
		if d.Location != "" {
			known = append(known, d.Location)
		}
	}
	m.mu.Unlock()
	m.OnChange()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
		defer cancel()
		seen := map[string]bool{}
		var wg sync.WaitGroup
		wg.Go(func() {
			findDLNA(ctx, known, deep, func(d *dlna) { m.add(seen, d.host(), d.name, d, nil) })
		})
		wg.Go(func() {
			cctx, done := context.WithTimeout(ctx, 4500*time.Millisecond)
			defer done()
			findCast(cctx, func(g *gcast) { m.add(seen, g.host(), g.name, nil, g) })
		})
		wg.Wait()
		m.mu.Lock()
		m.searching = false
		for id, d := range m.devices {
			if !seen[id] {
				d.Online = false
			}
		}
		m.mu.Unlock()
		m.OnChange()
	}()
}

// add : une télé qui parle les deux langages n'est montrée qu'une fois. Son adresse la désigne.
func (m *Manager) add(seen map[string]bool, host, name string, d *dlna, g *gcast) {
	m.mu.Lock()
	id := ""
	for k, x := range m.devices {
		if d != nil && x.dlna != nil && x.dlna.udn == d.udn || g != nil && x.cast != nil && x.cast.id == g.id || k == host {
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
	x.Online = true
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
	// Google Cast ne lit que les formats du web ; le lecteur de la télé en connaît bien plus.
	if gc != nil && (x.HLS != "" || !x.Live) {
		if x.HLS != "" || x.Mime == "video/mp4" || x.Mime == "video/webm" {
			out = append([]player{gc}, out...)
		} else {
			out = append(out, gc)
		}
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
	list := m.players(ctx, id, x)
	if len(list) == 0 {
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
	now := &Now{Key: x.Key, TV: id, Title: x.Title, Poster: x.Poster, State: Loading, Pos: x.Start, At: time.Now().UnixMilli(), Volume: -1, Live: x.Live}
	m.now = now
	m.mu.Unlock()
	m.OnChange()
	var last error
	for _, p := range list {
		base, err := m.Base(localFor(p.host()))
		if err == nil {
			err = p.play(run, x, base)
		}
		if run.Err() != nil { // une autre vidéo a été lancée entre-temps, ou « Arrêter »
			return nil
		}
		if err == nil {
			m.mu.Lock()
			if m.now == now {
				m.playing = p
			}
			m.mu.Unlock()
			go m.follow(run, p, now, x.Start)
			return nil
		}
		m.Log.Warn("la télé ne lit pas la vidéo", "télé", d.Name, "err", err)
		last = err
	}
	m.end(now)
	var ne net.Error
	if errors.As(last, &ne) {
		return ErrGone
	}
	return last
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
func (m *Manager) follow(ctx context.Context, p player, now *Now, start float64) {
	begun, still, lost, saved, wait := false, 0, 0, time.Now(), 1500*time.Millisecond
	pos, dur := start, 0.0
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
		if s.State != Loading {
			begun = true
		}
		if s.Pos > 0 {
			pos = s.Pos
		}
		if s.Dur > 0 {
			dur = s.Dur
		}
		if s.Volume < 0 { // pas demandé cette fois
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
		err = p.seek(ctx, max(0, value))
		set(func() { now.Pos = max(0, value) })
	case "volume":
		v := min(100, max(0, int(value)))
		err = p.volume(ctx, v)
		set(func() { now.Volume = v })
	}
	m.OnChange()
	return err
}
