// Package netx : le réseau de la maison (filtre des adresses, adresses du PC, annonce mDNS).
package netx

import (
	"log/slog"
	"net"
	"net/netip"
	"sort"
	"strings"
)

// Local dit si une adresse est sur le réseau de la maison (ou sur ce PC). Tout le reste est refusé, y compris
// 100.64.0.0/10 (réseaux d'opérateur, Tailscale) : l'accès hors de chez soi n'est pas prévu.
func Local(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast()
}

// Listener n'accepte que les connexions du réseau local ; les autres sont coupées avant d'avoir pu envoyer un octet.
type Listener struct {
	net.Listener
	Log *slog.Logger
}

func (l *Listener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if ap, err := netip.ParseAddrPort(c.RemoteAddr().String()); err == nil && Local(ap.Addr()) {
			return c, nil
		}
		l.Log.Warn("connexion hors du réseau local refusée")
		c.Close()
	}
}

// Listen ouvre un port sur le réseau local ; si le port habituel est pris, le système en choisit un autre.
func Listen(port int, log *slog.Logger) (*Listener, int, error) {
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{Port: port})
	if err != nil && port != 0 {
		log.Warn("port habituel occupé, un autre est choisi", "port", port, "err", err)
		l, err = net.ListenTCP("tcp4", nil)
	}
	if err != nil {
		return nil, 0, err
	}
	return &Listener{l, log}, l.Addr().(*net.TCPAddr).Port, nil
}

// virtual : cartes réseau de machines virtuelles, conteneurs et VPN ; un téléphone ne peut pas passer par là.
func virtual(name string) bool {
	n := strings.ToLower(name)
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "tailscale", "tun", "tap", "wg", "zt",
		"utun", "awdl", "llw", "bridge", "lxc", "lxd", "podman", "vethernet", "virtualbox", "vmware", "hyper-v", "wsl"} {
		if strings.HasPrefix(n, p) || (len(p) > 5 && strings.Contains(n, p)) {
			return true
		}
	}
	return false
}

// Interfaces rend les cartes branchées au réseau de la maison et leurs adresses IPv4.
func Interfaces() ([]net.Interface, []netip.Addr) {
	all, _ := net.Interfaces()
	var ifs []net.Interface
	var ips []netip.Addr
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagRunning == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || virtual(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		used := false
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err == nil && p.Addr().Unmap().Is4() && p.Addr().Unmap().IsPrivate() {
				ips = append(ips, p.Addr().Unmap())
				used = true
			}
		}
		if used {
			ifs = append(ifs, i)
		}
	}
	// L'adresse qui sert vraiment à sortir du PC en premier : le téléphone l'essaiera d'abord.
	if first, ok := preferred(); ok {
		sort.SliceStable(ips, func(a, b int) bool { return ips[a] == first && ips[b] != first })
	}
	return ifs, ips
}

// preferred : l'adresse que le système utilise pour sortir. Rien n'est envoyé (UDP, sans écriture).
func preferred() (netip.Addr, bool) {
	c, err := net.Dial("udp4", "192.0.2.1:9") // adresse réservée à la documentation
	if err != nil {
		return netip.Addr{}, false
	}
	defer c.Close()
	ap, err := netip.ParseAddrPort(c.LocalAddr().String())
	return ap.Addr().Unmap(), err == nil
}
