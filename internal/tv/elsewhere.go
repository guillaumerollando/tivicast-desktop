package tv

import (
	"context"
	"net"
	"net/url"
	"strings"
	"time"
)

// Le dernier qui lance gagne. Un téléphone relié annonce ce qu'il passe sur une télé (PUT /v1/cast, voir api/cast.go),
// avant même de l'y envoyer : ce PC cesse aussitôt de suivre la vidéo qu'il y avait mise, sans rien renvoyer à la télé (deux
// appareils qui l'interrogent pendant qu'elle change de vidéo la laissaient coincée sur un seul HEAD). C'est Tivicast qui
// passe sur la télé, comme si ce PC l'avait lancé : l'écran « En cours » est le même (Now, From dit seulement d'où elle
// vient), et ses commandes partent tout droit à la télé par le même chemin (Order). Une fois la vidéo partie, ce PC relève
// lui-même la télé, sans rien lui envoyer d'autre. Quand ce PC relance quelque chose sur cette télé, il la reprend, et le
// téléphone, prévenu par cast_changed, lâche à son tour.

// Announce : ce que le téléphone dit passer (Playing faux : plus rien).
type Announce struct {
	Playing bool
	Title   string
	Poster  string
	State   string
	Pos     float64
	Dur     float64
	Live    bool
	TV      string // nom de la télé chez le téléphone
	Host    string // son adresse sur le réseau
}

// fromFor : une lecture d'un téléphone que celui-ci n'a pas redite depuis ce temps est oubliée (téléphone éteint, appli
// fermée). Il la redit au moins toutes les 30 s.
const fromFor = 90 * time.Second

// Announced enregistre ce que le téléphone device (nommé from) passe. Sur une télé que ce PC connaît, elle devient la
// lecture en cours de ce PC (celle d'avant, la sienne, est lâchée sans rien envoyer). Rend vrai si une lecture de ce PC a
// été lâchée.
func (m *Manager) Announced(device, from string, a Announce) bool {
	m.mu.Lock()
	cur := m.now
	mine := cur != nil && cur.device == device
	if !a.Playing {
		m.mu.Unlock()
		if mine {
			m.end(cur)
		}
		return false
	}
	id, name := m.byAddress(a.Host, a.TV)
	var d *dlna
	if x := m.devices[id]; x != nil {
		d = x.dlna
	}
	switch a.State {
	case Loading, Playing, Paused:
	default:
		a.State = Loading
	}
	at := time.Now()
	if mine && cur.TV == id && cur.Title == a.Title {
		// La même lecture : l'état et la place qu'il donne, sauf si ce PC vient de relever la télé lui-même.
		cur.seen = at
		if at.Sub(cur.polled) > 3*time.Second {
			cur.State, cur.Pos, cur.At = a.State, a.Pos, at.UnixMilli()
		}
		if a.Dur > 0 {
			cur.Dur = a.Dur
		}
		cur.Live, cur.Poster = a.Live, a.Poster
		m.mu.Unlock()
		m.OnChange()
		return false
	}
	if id == "" || d == nil {
		// Une télé que ce PC ne connaît pas, ou pas en DLNA : il ne peut ni la relever ni la piloter. Il lâche seulement ce
		// qu'il y passait lui-même, ou ce qu'un téléphone y passait avant.
		m.mu.Unlock()
		if cur != nil && id != "" && cur.TV == id {
			m.end(cur)
			return cur.device == ""
		}
		return false
	}
	let := cur != nil && cur.TV == id && cur.device == ""
	volume := -1
	if cur != nil && cur.TV == id {
		volume = cur.Volume // le même son, sur la même télé
	}
	if m.cancel != nil {
		m.cancel()
	}
	run, cancel := context.WithCancel(context.Background())
	now := &Now{TV: id, Title: a.Title, Poster: a.Poster, State: a.State, Pos: a.Pos, Dur: a.Dur, At: at.UnixMilli(), Since: at.UnixMilli(),
		Volume: volume, Live: a.Live, From: from, Via: "DLNA", device: device, seen: at}
	m.now, m.playing, m.cancel = now, d, cancel
	m.mu.Unlock()
	if let {
		m.log().Info("le téléphone a pris la télé : ce PC cesse de suivre sa vidéo", "télé", name, "téléphone", from)
	}
	m.OnChange()
	go m.watchFrom(run, d, now)
	return let
}

// watchFrom relève la télé où passe la lecture d'un téléphone, comme follow pour une lecture de ce PC, mais sans jamais rien
// lui envoyer : ni renvoi, ni avance. Rien pendant que la vidéo part (le téléphone la change) : la télé ne doit pas être
// interrogée par deux appareils à ce moment-là.
func (m *Manager) watchFrom(ctx context.Context, d *dlna, now *Now) {
	if !pause(ctx, 6*time.Second) {
		return
	}
	d.asked = 0 // le premier relevé demande aussi le volume
	for pause(ctx, 2*time.Second) {
		m.mu.Lock()
		quiet := time.Since(now.seen) > fromFor
		m.mu.Unlock()
		if quiet {
			m.end(now)
			return
		}
		s, err := d.status(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil || s.State == Stopped {
			continue // la fin, c'est le téléphone qui l'annonce
		}
		m.mu.Lock()
		changed := false
		if m.now == now {
			at := time.Now()
			guess := now.Pos
			if now.State == Playing {
				guess += float64(at.UnixMilli()-now.At) / 1000
			}
			pos := now.Pos
			if s.Pos > 0 && !now.Live {
				pos = s.Pos
			} else if now.State == Playing {
				pos = guess
			}
			if s.NoVolume {
				s.Volume = -1
			} else if s.Volume < 0 {
				s.Volume = now.Volume
			}
			if s.Dur > 0 && !now.Live {
				now.Dur = s.Dur
			}
			changed = now.State != s.State || now.Volume != s.Volume || guess-pos > 2.5 || pos-guess > 2.5
			now.State, now.Pos, now.At, now.Volume, now.polled = s.State, pos, at.UnixMilli(), s.Volume, at
		}
		m.mu.Unlock()
		if changed {
			m.OnChange()
		}
	}
}

// byAddress : la télé de ce PC à cette adresse (ou, à défaut, de ce nom). Verrou pris.
func (m *Manager) byAddress(host, name string) (string, string) {
	if host != "" {
		for id, d := range m.devices {
			if id == host || d.dlna != nil && d.dlna.host() == host || d.cast != nil && d.cast.host() == host || hostOf(d.Location) == host {
				return id, d.Name
			}
		}
	}
	if name != "" {
		for id, d := range m.devices {
			if strings.EqualFold(d.Name, name) {
				return id, d.Name
			}
		}
	}
	return "", ""
}

// fromPhone : un téléphone passe quelque chose sur cette télé. Verrou pris.
func (m *Manager) fromPhone(id string) bool {
	return m.now != nil && m.now.TV == id && m.now.device != "" && time.Since(m.now.seen) <= fromFor
}

// DeviceGone : un téléphone n'est plus relié, ce qu'il passait n'est plus montré.
func (m *Manager) DeviceGone(device string) { m.Announced(device, "", Announce{}) }

// sameAddress : la télé donne-t-elle comme vidéo en cours celle-ci ? Faux seulement quand elle en donne clairement une
// autre (autre machine ou autre chemin) ; une réponse vide ou illisible ne dit rien.
func sameAddress(track, ours string) bool {
	track = strings.TrimSpace(track)
	if track == "" || ours == "" {
		return true
	}
	t, err1 := url.Parse(track)
	o, err2 := url.Parse(ours)
	if err1 != nil || err2 != nil || t.Host == "" || o.Host == "" {
		return true
	}
	th, _, _ := net.SplitHostPort(t.Host)
	oh, _, _ := net.SplitHostPort(o.Host)
	if th == "" {
		th = t.Host
	}
	if oh == "" {
		oh = o.Host
	}
	// « ;CUSTOM_HEADER=… » : des télés (Philips) ajoutent leurs propres réglages au chemin.
	tp, _, _ := strings.Cut(t.Path, ";")
	op, _, _ := strings.Cut(o.Path, ";")
	return th == oh && strings.TrimSuffix(tp, "/") == strings.TrimSuffix(op, "/")
}

// HostOf : l'adresse de cette télé sur le réseau.
func HostOf(d Device) string {
	if h := hostOf(d.Location); h != "" {
		return h
	}
	if h, _, err := net.SplitHostPort(d.Cast); err == nil {
		return h
	}
	return d.ID
}
