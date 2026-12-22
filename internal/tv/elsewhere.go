package tv

import (
	"context"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Le dernier qui lance gagne. Un téléphone relié annonce ce qu'il passe sur une télé (PUT /v1/cast, voir api/cast.go),
// avant même de l'envoyer : ce PC cesse aussitôt de suivre la vidéo qu'il y avait mise, sans rien renvoyer à la télé (deux
// appareils qui l'interrogent pendant qu'elle change de vidéo la laissaient coincée sur un seul HEAD). L'écran « En cours »
// montre alors la lecture du téléphone, avec pause et arrêt envoyés tout droit à la télé. Quand ce PC relance quelque chose
// sur cette télé, l'annonce s'efface et le téléphone, prévenu par cast_changed, lâche à son tour.

// Away : ce qu'un téléphone relié passe sur une télé, tel qu'il l'a annoncé.
type Away struct {
	Device string  `json:"-"`    // téléphone relié qui l'a annoncé
	From   string  `json:"from"` // son nom
	TV     string  `json:"tv"`   // identifiant de la télé chez ce PC ; vide : télé que ce PC ne connaît pas
	TVName string  `json:"tvName"`
	Title  string  `json:"title"`
	Poster string  `json:"poster,omitempty"`
	State  string  `json:"state"`
	Pos    float64 `json:"pos"`
	Dur    float64 `json:"dur"`
	At     int64   `json:"at"`
	Live   bool    `json:"live"`
	// Control : ce PC peut mettre en pause et arrêter cette télé (il la connaît et lui parle en DLNA).
	Control bool `json:"control"`

	seen time.Time // dernière annonce : le téléphone la redit au moins toutes les 30 s
}

// awayFor : une annonce que le téléphone n'a pas redite depuis ce temps est oubliée (téléphone éteint, appli fermée).
const awayFor = 90 * time.Second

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

// Announced enregistre ce que le téléphone device (nommé from) passe ; s'il prend la télé où passe la vidéo de ce PC, ce
// PC la lâche. Rend vrai si ce PC a lâché sa lecture.
func (m *Manager) Announced(device, from string, a Announce) bool {
	m.mu.Lock()
	if m.away == nil {
		m.away = map[string]*Away{}
	}
	if !a.Playing {
		_, had := m.away[device]
		delete(m.away, device)
		m.mu.Unlock()
		if had {
			m.OnChange()
		}
		return false
	}
	id, name := m.byAddress(a.Host, a.TV)
	if name == "" {
		name = a.TV
	}
	control := false
	if d := m.devices[id]; d != nil && d.dlna != nil {
		control = true
	}
	switch a.State {
	case Loading, Playing, Paused:
	default:
		a.State = Loading
	}
	m.away[device] = &Away{Device: device, From: from, TV: id, TVName: name, Title: a.Title, Poster: a.Poster, State: a.State,
		Pos: a.Pos, Dur: a.Dur, At: time.Now().UnixMilli(), Live: a.Live, Control: control, seen: time.Now()}
	let := false
	if now := m.now; now != nil && id != "" && now.TV == id {
		let = true
		m.now, m.playing = nil, nil
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
	}
	m.mu.Unlock()
	if let {
		m.log().Info("le téléphone a pris la télé : ce PC cesse de la suivre", "télé", name, "téléphone", from)
	}
	m.OnChange()
	return let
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

// Away rend la lecture d'un téléphone la plus récente ; nil : aucune.
func (m *Manager) Away() *Away {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := make([]*Away, 0, len(m.away))
	for k, a := range m.away {
		if time.Since(a.seen) > awayFor {
			delete(m.away, k)
			continue
		}
		list = append(list, a)
	}
	if len(list) == 0 {
		return nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At > list[j].At })
	x := *list[0]
	return &x
}

// awayOn : un téléphone passe quelque chose sur cette télé. Verrou pris.
func (m *Manager) awayOn(id string) bool {
	for _, a := range m.away {
		if a.TV == id && time.Since(a.seen) <= awayFor {
			return true
		}
	}
	return false
}

// forget : ce PC reprend cette télé, les annonces qui la concernent s'effacent. Verrou pris.
func (m *Manager) forget(id string) {
	for k, a := range m.away {
		if a.TV == id {
			delete(m.away, k)
		}
	}
}

// DeviceGone : un téléphone n'est plus relié, ce qu'il avait annoncé s'efface.
func (m *Manager) DeviceGone(device string) { m.Announced(device, "", Announce{}) }

// OrderAway pilote, tout droit sur la télé, la lecture d'un téléphone : toggle ou stop. Le téléphone, qui suit la télé, le
// voit et l'annonce à son tour.
func (m *Manager) OrderAway(ctx context.Context, what string) error {
	m.mu.Lock()
	var a *Away
	for _, x := range m.away {
		if a == nil || x.At > a.At {
			a = x
		}
	}
	var d *dlna
	if a != nil {
		if x := m.devices[a.TV]; x != nil {
			d = x.dlna
		}
	}
	m.mu.Unlock()
	if a == nil || d == nil {
		return ErrGone
	}
	var err error
	switch what {
	case "toggle":
		if a.State == Paused {
			err = d.resume(ctx)
		} else {
			err = d.pause(ctx)
		}
		if err == nil {
			m.mu.Lock()
			if a.State == Playing {
				a.Pos += float64(time.Now().UnixMilli()-a.At) / 1000
			}
			a.At = time.Now().UnixMilli()
			a.State = map[bool]string{true: Playing, false: Paused}[a.State == Paused]
			m.mu.Unlock()
		}
	case "stop":
		err = d.stop(ctx)
		m.mu.Lock()
		delete(m.away, a.Device)
		m.mu.Unlock()
	default:
		return nil
	}
	m.OnChange()
	return err
}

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
