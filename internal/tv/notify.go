package tv

import (
	"bytes"
	"net"
	"regexp"
	"time"
)

// Écoute des annonces SSDP (NOTIFY) pendant que la fenêtre est ouverte, comme le téléphone (Dlna.discover) : une télé
// qui se rallume s'annonce (« ssdp:alive ») et revient en une ou deux secondes, sans attendre la revue suivante ; une
// télé qui annonce son départ (« ssdp:byebye ») passe éteinte tout de suite. Seules comptent les annonces de lecteur
// vidéo (rendererMessage) : en veille, la Philips continue d'annoncer d'autres services (« PhotoFrame »).

var ntsLine = regexp.MustCompile(`(?im)^NTS:\s*ssdp:(alive|byebye)`)

// listen écoute les annonces sur chaque carte du réseau de la maison jusqu'à la fermeture de stop.
func (m *Manager) listen(stop <-chan struct{}) {
	ifs, _ := interfaces()
	group := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	for _, ifi := range ifs {
		c, err := net.ListenMulticastUDP("udp4", &ifi, group)
		if err != nil {
			m.log().Warn("annonces des télés non écoutées", "carte", ifi.Name, "err", err)
			continue
		}
		go func() { <-stop; c.Close() }()
		go func() {
			buf := make([]byte, 8192)
			for {
				n, from, err := c.ReadFromUDP(buf)
				if err != nil {
					return // fermée
				}
				m.notify(from.IP.String(), buf[:n])
			}
		}()
	}
}

// notify traite une annonce reçue de l'adresse host.
func (m *Manager) notify(host string, b []byte) {
	if !bytes.HasPrefix(b, []byte("NOTIFY")) || !rendererMessage(b) {
		return
	}
	nts := ntsLine.FindSubmatch(b)
	if nts == nil {
		return
	}
	id := m.byHost(host)
	switch string(bytes.ToLower(nts[1])) {
	case "alive":
		if id != "" {
			m.setOnline(id, true)
		}
		// Télé encore inconnue, ou dont la description a changé d'adresse : une revue l'ajoute (une à la fois).
		if id == "" || !m.described(id) {
			m.mu.Lock()
			due := time.Since(m.heard) > 5*time.Second // une rafale d'annonces : une seule revue
			if due {
				m.heard = time.Now()
			}
			m.mu.Unlock()
			if due {
				go m.scan(false, false)
			}
		}
	case "byebye":
		if id != "" {
			m.setOnline(id, false)
		}
	}
}

// byHost : la télé de cette adresse (celle de sa description DLNA, de son service Google Cast, ou son identifiant).
func (m *Manager) byHost(host string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, d := range m.devices {
		if id == host || d.dlna != nil && d.dlna.host() == host || d.cast != nil && d.cast.host() == host || hostOf(d.Location) == host {
			return id
		}
	}
	return ""
}

func (m *Manager) described(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.devices[id]
	return d != nil && d.dlna != nil
}

func hostOf(location string) string {
	if location == "" {
		return ""
	}
	return (&dlna{location: location}).host()
}
