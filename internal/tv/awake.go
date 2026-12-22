package tv

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/netx"
)

// Une télé allumée, comme le téléphone (TvCast.discover, probeAwake, watchTvs) : une télé en veille répond encore à qui
// l'appelle directement (sa description, son récepteur DLNA), mais plus à la recherche du réseau. Elle est allumée si
// elle a répondu à la recherche (SSDP) en tant que récepteur ; sinon (les Philips Titan OS n'y répondent jamais), si elle
// lit ou garde une vidéo en pause, ou si son service Google Cast est ouvert (il se ferme en veille sur ces Philips) ; un
// appareil Google Cast, s'il s'annonce et que sa liaison s'ouvre. Celle où une vidéo passe en ce moment répond, par
// définition. Une télé éteinte n'est pas proposée ; choisie, elle est montrée « éteinte ? » et revient d'elle-même.

var (
	// interfaces : les cartes réseau où chercher (les essais n'en donnent aucune : rien ne part sur le réseau).
	interfaces = netx.Interfaces
	// castInfoPort : le service Google Cast qu'ouvre une télé allumée (/setup/eureka_info).
	castInfoPort = "8008"
	// watchEvery : la revue des télés pendant que la fenêtre est ouverte (15 s, comme le téléphone).
	watchEvery = 15 * time.Second
	// rendererLine : une réponse ou une annonce SSDP qui parle de lecture vidéo (récepteur, transport, volume) ; une
	// Philips en veille continue d'annoncer d'autres services (« PhotoFrame »).
	rendererLine = regexp.MustCompile(`(?im)^(?:NT|ST|USN):[^\r\n]*(?:MediaRenderer|AVTransport|RenderingControl)`)
)

// rendererMessage : ce message SSDP vient d'un récepteur vidéo (comme Dlna.isRendererMessage du téléphone).
func rendererMessage(b []byte) bool { return rendererLine.Match(b) }

// castUp : le service Google Cast de cette adresse répond (fermé en veille sur les Philips Titan OS).
func castUp(ctx context.Context, host string) bool {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, castInfoPort)+"/setup/eureka_info", nil)
	if err != nil {
		return false
	}
	q.Close = true // une liaison gardée ouverte d'avant la veille répondrait encore
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// probe : une télé DLNA qui n'a pas répondu à la recherche est-elle allumée ?
func (m *Manager) probe(ctx context.Context, d *dlna) bool {
	sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	st := d.state(sctx)
	cancel()
	if st == "PLAYING" || st == "PAUSED_PLAYBACK" {
		return true
	}
	if castUp(ctx, d.host()) {
		m.mu.Lock()
		if m.castHosts == nil {
			m.castHosts = map[string]bool{}
		}
		m.castHosts[d.host()] = true
		m.mu.Unlock()
		return true
	}
	return false
}

// asleep : la télé a d'habitude son service Google Cast ouvert, et il est fermé : elle est en veille. Son récepteur DLNA
// prendrait la vidéo sans rien montrer (TvCast.castAt du téléphone) ; rien ne lui est envoyé.
func (m *Manager) asleep(ctx context.Context, id string) bool {
	m.mu.Lock()
	d := m.devices[id]
	host := ""
	if d != nil && d.dlna != nil && d.cast == nil {
		host = d.dlna.host()
	}
	known := host != "" && m.castHosts[host]
	m.mu.Unlock()
	if !known || castUp(ctx, host) {
		return false
	}
	m.log().Info("télé en veille (service Cast fermé) : rien n'est envoyé", "télé", d.Name)
	m.setOnline(id, false)
	return true
}

// lost : une télé injoignable n'est plus proposée (elle revient à la prochaine revue si elle répond).
func (m *Manager) lost(id string, err error) error {
	if errors.Is(err, ErrGone) {
		m.setOnline(id, false)
	}
	return err
}

func (m *Manager) log() *slog.Logger {
	if m.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return m.Log
}

// up : la télé est proposée. Avant la première revue, celle qu'on a gardée l'est encore (le temps de la vérifier).
func (m *Manager) up(d *device) bool {
	return d.Online || !m.checked || m.now != nil && m.now.TV == d.ID && m.now.Error == ""
}

// Awake : cette télé est allumée (ou on ne le sait pas encore) ; sinon, la vidéo se lit sur ce PC, comme le téléphone
// lit sur lui-même quand sa télé est éteinte.
func (m *Manager) Awake(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.devices[id]
	return d != nil && m.up(d)
}

func (m *Manager) setOnline(id string, on bool) {
	m.mu.Lock()
	d := m.devices[id]
	changed := d != nil && d.Online != on
	if changed {
		d.Online = on
		m.log().Info("télé "+map[bool]string{true: "allumée", false: "éteinte ou injoignable"}[on], "télé", d.Name)
	}
	m.mu.Unlock()
	if changed {
		m.OnChange()
	}
}

// looked : la fenêtre regarde les télés ; pendant ce temps (et un peu après), leur état est revu toutes les 15 s.
func (m *Manager) looked() {
	m.lookedAt = time.Now()
	if m.Watch && !m.watching {
		m.watching = true
		go m.watch()
	}
}

func (m *Manager) watch() {
	stop := make(chan struct{}) // les annonces des télés sont écoutées pendant ce temps (notify.go)
	m.listen(stop)
	defer close(stop)
	for {
		m.mu.Lock()
		if time.Since(m.lookedAt) > 75*time.Second {
			m.watching = false
			m.mu.Unlock()
			return
		}
		// Pendant une lecture, la télé est suivie par ailleurs (comme le téléphone, qui ne revoit rien pendant ce temps).
		// Un téléphone relié y passe quelque chose (elsewhere.go) : il la suit, ce PC ne l'interroge pas en plus.
		busy := m.searching || m.now != nil && m.now.Error == "" || len(m.away) > 0
		m.mu.Unlock()
		if !busy {
			m.scan(false, false)
		}
		time.Sleep(watchEvery)
	}
}

// scan cherche les télés et revoit lesquelles sont allumées. deep : aussi celles qui ne s'annoncent pas (tout le réseau
// de la maison) ; loud : la fenêtre montre « Recherche… ». Une revue à la fois ; une revue silencieuse cède sa place.
func (m *Manager) scan(deep, loud bool) {
	if loud {
		m.scanMu.Lock()
	} else if !m.scanMu.TryLock() {
		return
	}
	defer m.scanMu.Unlock()
	m.mu.Lock()
	known := []string{}
	for _, d := range m.devices {
		if d.Location != "" {
			known = append(known, d.Location)
		}
	}
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	var (
		mu    sync.Mutex
		seen  = map[string]bool{} // trouvées (sous m.mu, voir add)
		ssdp  = map[string]bool{} // adresses qui ont répondu à la recherche
		awake = map[string]bool{} // identifiants vus allumés
		wg    sync.WaitGroup
	)
	on := func(id string) {
		mu.Lock()
		awake[id] = true
		mu.Unlock()
		m.setOnline(id, true)
	}
	byHost := func(host string) string { // une télé déjà trouvée pendant cette revue
		m.mu.Lock()
		defer m.mu.Unlock()
		for id, d := range m.devices {
			if seen[id] && (id == host || d.dlna != nil && d.dlna.host() == host) {
				return id
			}
		}
		return ""
	}
	wg.Go(func() {
		findDLNA(ctx, known, deep, func(host string) {
			mu.Lock()
			ssdp[host] = true
			mu.Unlock()
			if id := byHost(host); id != "" {
				on(id)
			}
		}, func(d *dlna) {
			id := m.add(seen, d.host(), d.name, d, nil)
			mu.Lock()
			answered := ssdp[d.host()]
			mu.Unlock()
			if answered {
				on(id)
				return
			}
			wg.Go(func() {
				if m.probe(ctx, d) {
					on(id)
				}
			})
		})
	})
	wg.Go(func() {
		cctx, done := context.WithTimeout(ctx, 4500*time.Millisecond)
		defer done()
		findCast(cctx, func(g *gcast) {
			wg.Go(func() { // il s'annonce ; sa liaison doit encore s'ouvrir
				c, err := (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext(ctx, "tcp4", g.address)
				if err != nil {
					return
				}
				c.Close()
				on(m.add(seen, g.host(), g.name, nil, g))
			})
		})
	})
	wg.Wait()
	// Celles qui n'ont pas répondu : éteintes (sauf celle où une vidéo passe, voir up).
	mu.Lock()
	m.mu.Lock()
	changed := !m.checked
	for id, d := range m.devices {
		if d.Online && !awake[id] {
			d.Online, changed = false, true
			m.log().Info("télé éteinte ou injoignable", "télé", d.Name)
		}
	}
	m.checked = true
	if loud {
		m.searching = false
	}
	m.mu.Unlock()
	mu.Unlock()
	if changed || loud {
		m.OnChange()
	}
}
