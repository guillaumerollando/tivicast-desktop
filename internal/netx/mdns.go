package netx

import (
	"io"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"sync"

	stdlog "log"

	"github.com/libp2p/zeroconf/v2"
)

// Service est le nom sous lequel les téléphones cherchent les PC (différent de la liaison téléphone-télé).
const Service = "_tivicast-pc._tcp"

// Announcer annonce le PC sur le réseau et refait l'annonce quand ses adresses changent.
type Announcer struct {
	log  *slog.Logger
	id   string
	port int

	mu     sync.Mutex
	name   string
	srv    *zeroconf.Server
	ips    []netip.Addr
	closed bool
	stop   func()
}

func init() { stdlog.SetOutput(io.Discard) } // la bibliothèque mDNS écrit dans le journal standard

// Announce commence l'annonce. onChange est appelé quand les adresses du PC changent.
func Announce(id, name string, port int, log *slog.Logger, onChange func()) *Announcer {
	a := &Announcer{log: log, id: id, name: name, port: port}
	a.refresh(true)
	a.stop = watchAddrs(func() {
		if a.refresh(false) {
			onChange()
		}
	})
	return a
}

// Rename change le nom annoncé.
func (a *Announcer) Rename(name string) {
	a.mu.Lock()
	a.name = name
	a.mu.Unlock()
	a.refresh(true)
}

func (a *Announcer) refresh(force bool) bool {
	ifs, ips := Interfaces()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || (!force && slices.Equal(ips, a.ips)) {
		return false
	}
	a.ips = ips
	if a.srv != nil {
		a.srv.Shutdown()
		a.srv = nil
	}
	if len(ips) == 0 {
		a.log.Info("pas de réseau local")
		return true
	}
	list := make([]string, len(ips))
	for i, ip := range ips {
		list[i] = ip.String()
	}
	// Nom d'hôte à nous : celui du PC est peut-être déjà annoncé par le système (Avahi, Bonjour).
	host := "tivicast-" + a.id
	srv, err := zeroconf.RegisterProxy(host, Service, "local.", a.port, host, list,
		[]string{"v=1", "id=" + a.id, "n=" + a.name, "p=" + strconv.Itoa(a.port)}, ifs)
	if err != nil {
		a.log.Warn("annonce sur le réseau impossible", "err", err)
		return true
	}
	a.srv = srv
	a.log.Info("annoncé sur le réseau", "adresses", len(ips))
	return true
}

// Close retire l'annonce.
func (a *Announcer) Close() {
	a.stop()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	if a.srv != nil {
		a.srv.Shutdown()
	}
}
