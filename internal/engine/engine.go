// Package engine assemble tout ce qui partage : catalogue, appairage, vidéo, API et annonce sur le réseau. Il n'a ni
// fenêtre ni icône, et marche seul (cmd/tivicast-engine).
package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/api"
	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/epg"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/history"
	"github.com/rollandostudio/tivicast-desktop/internal/home"
	"github.com/rollandostudio/tivicast-desktop/internal/media"
	"github.com/rollandostudio/tivicast-desktop/internal/netx"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
	"github.com/rollandostudio/tivicast-desktop/internal/pack"
	"github.com/rollandostudio/tivicast-desktop/internal/pairing"
	"github.com/rollandostudio/tivicast-desktop/internal/profiles"
	"github.com/rollandostudio/tivicast-desktop/internal/relay"
	"github.com/rollandostudio/tivicast-desktop/internal/sources"
	"github.com/rollandostudio/tivicast-desktop/internal/subs"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
	"github.com/rollandostudio/tivicast-desktop/internal/watchlist"
)

// Version du programme, remplacée à la compilation (-ldflags "-X …/engine.Version=1.2.3").
var Version = "0.1.0-dev"

// Ports habituels, gardés d'une fois sur l'autre pour que les téléphones retrouvent le PC.
const (
	defaultAPIPort   = 47632
	defaultVideoPort = 47633
)

// Options du moteur.
type Options struct {
	Dir string
	Log *slog.Logger
	// NoAnnounce : pas d'annonce mDNS (tests).
	NoAnnounce bool
	// AnyPort : ports choisis par le système (tests).
	AnyPort bool
}

// Engine est le partage en marche.
type Engine struct {
	Config  *config.Store
	Catalog *catalog.Catalog
	Pairing *pairing.Pairing
	Media   *media.Server
	API     *api.Server
	// Channels : les chaînes de télé envoyées par les téléphones. Guide : leur programme (guides XMLTV des listes).
	Channels *channels.Store
	Guide    *epg.Store
	// Online : films d'abonnement, disques réseau et films libres. History : où l'on en est de chaque vidéo.
	Online  *online.Store
	History *history.Store
	// Profiles : les profils de la famille, en commun avec les téléphones ; chacun son historique.
	Profiles *profiles.Store
	// Watchlist : « À voir », les titres mis de côté, une liste par profil, en commun avec les téléphones.
	Watchlist *watchlist.Store
	// Sources : listes de chaînes, abonnements et disques réseau ajoutés sur ce PC, en commun avec les téléphones.
	Sources *sources.Store
	// Home : « Mes favoris » de l'accueil, en commun avec les téléphones.
	Home *home.Sync
	// Pack : le pack soutien, appris des téléphones reliés (le PC ne le vend pas).
	Pack *pack.Store
	// Streams et Relay : ce qui vient d'Internet, servi aux télés de la maison.
	Streams *tv.Streams
	// Texts : les sous-titres de la vidéo envoyée à la télé, déjà décalés.
	Texts *subs.Store
	Relay *relay.Relay
	// TV : la lecture sur une télé, lancée par la fenêtre et pilotable aussi par les téléphones.
	TV  *tv.Manager
	Log *slog.Logger

	APIPort, VideoPort int

	opt       Options
	cert      tls.Certificate
	netMu     sync.Mutex // protège servers, announcer et closed
	servers   []*http.Server
	announcer *netx.Announcer
	closed    bool
	awake     system.Awake
	stopSleep func()
	once      sync.Once

	mu      sync.Mutex
	version int64
	changed chan struct{}
}

// Start lance le partage.
func Start(o Options) (*Engine, error) {
	cfg, err := config.Open(o.Dir)
	if err != nil {
		return nil, err
	}
	cert, fingerprint, err := pairing.Certificate(o.Dir)
	if err != nil {
		return nil, err
	}
	e := &Engine{Streams: &tv.Streams{}, Texts: &subs.Store{}, Relay: &relay.Relay{}, Config: cfg, Log: o.Log, changed: make(chan struct{}), stopSleep: func() {}}
	e.Pairing = pairing.New(cfg, fingerprint)
	e.Catalog = catalog.Open(o.Dir, o.Log)
	e.Catalog.OnChange = e.Touch
	e.Channels = channels.Open(filepath.Join(o.Dir, "chaines"), cfg.Get().Devices)
	e.Guide = epg.Open(filepath.Join(o.Dir, "guides"), o.Log)
	e.Guide.Guides = func() []epg.Guide {
		var out []epg.Guide
		for _, g := range e.Channels.Guides() {
			out = append(out, epg.Guide{URL: g.URL, ByCountry: g.ByCountry})
		}
		return out
	}
	if os.Getenv("TIVICAST_SANS_GUIDE_GRATUIT") != "" { // essais : aucun guide demandé à Internet de lui-même
		e.Guide.Fallback = nil
	}
	e.Online = online.Open(filepath.Join(o.Dir, "sources"), cfg.Get().Devices, o.Log)
	e.Online.OnChange = e.Touch
	e.Online.Free = func() bool { return e.Config.Get().FreeFilms }
	e.History = history.Open(o.Dir)
	e.Profiles = profiles.Open(o.Dir, o.Log, e.History)
	e.Profiles.OnChange = e.Touch
	e.Watchlist = watchlist.Open(o.Dir, o.Log)
	e.Watchlist.OnChange = e.Touch
	e.Sources = sources.Open(o.Dir, o.Log)
	e.Sources.OnChange = e.Touch
	e.Sources.Channels = func(l []channels.Channel, g []channels.Guide) {
		if err := e.Channels.Put(channels.Local, channels.List{Channels: l, Guides: g}, e.Config.Get().Devices); err != nil {
			o.Log.Warn("chaînes de ce PC non gardées", "err", err)
		}
		e.Touch()
	}
	e.Sources.Library = func(l online.List) {
		if err := e.Online.Put(online.Local, l, e.Config.Get().Devices); err != nil {
			o.Log.Warn("sources de ce PC non gardées", "err", err)
		}
		e.Touch()
	}
	e.Home = home.OpenSync(o.Dir, o.Log)
	e.Home.OnChange = e.Touch
	e.Home.ChannelURL = func(id string) string { c, _ := e.Channels.Find(id); return c.URL }
	e.Pack = pack.Open(o.Dir, o.Log, cfg.Get().Devices)
	e.Pack.OnChange = e.Touch
	e.Pack.Linked = func(id string) bool {
		return slices.ContainsFunc(e.Config.Get().Devices, func(d config.Device) bool { return d.ID == id })
	}
	e.Media = media.New(o.Log)
	e.Media.OnPlaying = e.playing
	e.Media.OnMissing = func() { e.Catalog.Verify(0) }

	e.TV = &tv.Manager{Log: o.Log, Base: e.VideoBase, OnChange: e.tvChanged, OnProgress: func(string, float64, float64, bool) {}}
	e.Streams.Failed = e.TV.SourceFailed
	e.Media.Text = e.Texts.Current
	e.Streams.Text = e.Texts.Current
	e.API = &api.Server{Config: cfg, Catalog: e.Catalog, Pairing: e.Pairing, Media: e.Media, Channels: e.Channels, Online: e.Online, History: e.History,
		TV: e.TV, Log: o.Log, OnDevices: e.Touch, Forget: e.RemoveDevice, Sources: e.Sources, Home: e.Home, Pack: e.Pack, Profiles: e.Profiles,
		Watchlist: e.Watchlist}
	e.Sources.OnOrders = e.API.SourcesChanged
	e.Sources.Start()
	e.Home.OnOrders = e.API.HomeChanged
	e.Profiles.OnList = e.API.ProfilesChanged
	e.Watchlist.OnPhones = e.API.WatchlistChanged
	e.API.OnLook = e.Touch
	e.opt, e.cert = o, cert
	folders := cfg.Get().Folders
	if len(folders) > 0 || len(cfg.Get().Devices) > 0 {
		if err := e.listen(); err != nil {
			return nil, err
		}
	}
	for _, f := range folders {
		e.Catalog.AddFolder(f.ID, f.Name, f.Path, false)
	}
	e.stopSleep = system.OnSleep(e.sleeping)
	return e, nil
}

// RelayPath : où répond Relay sur le port des vidéos.
const RelayPath = "/h"

// OwnDevice est le « téléphone » des liens que ce PC crée pour lui-même, quand il envoie une vidéo à une télé : une pause du
// partage ne les coupe pas.
const OwnDevice = "ce-pc"

// VideoBase rend l'adresse du serveur de vidéos, en l'ouvrant s'il ne l'était pas (envoi à une télé sans rien partager).
func (e *Engine) VideoBase(local string) (string, error) {
	if err := e.listen(); err != nil {
		return "", err
	}
	if local == "" {
		return "", errors.New("pas de réseau local")
	}
	return "http://" + net.JoinHostPort(local, strconv.Itoa(e.VideoPort)), nil
}

// Watched note où l'on en est d'une vidéo, et prévient les téléphones.
func (e *Engine) Watched(h history.Entry) {
	e.History.Set(h)
	e.Catalog.Hub.Publish(events.Event{Type: events.HistoryChanged})
	e.Touch()
}

// StartPairing ouvre le partage au besoin, et affiche un code.
func (e *Engine) StartPairing() error {
	if err := e.listen(); err != nil {
		return err
	}
	e.Pairing.Start()
	e.Touch()
	return nil
}

// listen ouvre le partage sur le réseau. Rien n'est ouvert avant le premier dossier, le premier téléphone ou la première télé : c'est à ce moment que
// Windows pose sa question sur le pare-feu, et la fenêtre a pu l'expliquer avant.
func (e *Engine) listen() error {
	e.netMu.Lock()
	defer e.netMu.Unlock()
	if e.servers != nil || e.closed {
		return nil
	}
	c, log := e.Config.Get(), e.Log
	apiPort, videoPort := c.APIPort, c.VideoPort
	if apiPort == 0 {
		apiPort, videoPort = defaultAPIPort, defaultVideoPort
	}
	if e.opt.AnyPort {
		apiPort, videoPort = 0, 0
	}
	al, apiPort, err := netx.Listen(apiPort, log)
	if err != nil {
		return err
	}
	vl, videoPort, err := netx.Listen(videoPort, log)
	if err != nil {
		al.Close()
		return err
	}
	if err := e.Config.Update(func(d *config.Data) error { d.APIPort, d.VideoPort = apiPort, videoPort; return nil }); err != nil {
		al.Close()
		vl.Close()
		return err
	}
	e.APIPort, e.VideoPort, e.API.VideoPort = apiPort, videoPort, videoPort

	quiet := stdlog.New(io.Discard, "", 0) // les erreurs TLS d'un curieux du réseau ne remplissent pas le journal
	commands := &http.Server{Handler: e.API.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute,
		MaxHeaderBytes: 16 << 10, ErrorLog: quiet,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{e.cert}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}}
	// Pas de délai d'écriture : une télé en pause garde sa connexion ouverte.
	mux := http.NewServeMux()
	mux.Handle("/", e.Media)
	mux.Handle("/s/", e.Streams)
	mux.Handle("/t/", e.Texts)
	mux.Handle(RelayPath+"/", http.StripPrefix(RelayPath, e.Relay))
	video := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		MaxHeaderBytes: 16 << 10, ErrorLog: quiet}
	e.servers = []*http.Server{commands, video}
	go func() { e.ended("commandes", commands.ServeTLS(al, "", "")) }()
	go func() { e.ended("vidéo", video.Serve(vl)) }()
	if !e.opt.NoAnnounce {
		e.announcer = netx.Announce(c.PCID, c.Name, apiPort, log, e.Touch)
	}
	log.Info("partage prêt", "version", Version, "système", runtime.GOOS, "port", apiPort, "vidéo", videoPort)
	return nil
}

func (e *Engine) ended(what string, err error) {
	if !errors.Is(err, http.ErrServerClosed) {
		e.Log.Error("serveur arrêté", "lequel", what, "err", err)
	}
}

// Close prévient les téléphones, coupe tout et enregistre.
func (e *Engine) Close() {
	e.once.Do(func() {
		e.stopSleep()
		e.netMu.Lock()
		defer e.netMu.Unlock()
		e.closed = true
		e.Catalog.Hub.Publish(events.Event{Type: events.PCStopping})
		if e.announcer != nil {
			e.announcer.Close()
		}
		time.Sleep(200 * time.Millisecond) // le temps que l'événement parte
		e.Media.Revoke(func(*media.Grant) bool { return true })
		for _, s := range e.servers {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = s.Shutdown(ctx)
			cancel()
			_ = s.Close()
		}
		e.awake.Release()
		e.Catalog.Close()
		e.History.Flush()
		e.Log.Info("partage arrêté")
	})
}

func (e *Engine) playing(on bool) {
	if on {
		if err := e.awake.Hold("Une vidéo est en cours de lecture"); err != nil {
			e.Log.Warn("la mise en veille n'a pas pu être empêchée", "err", err)
		}
	} else {
		e.awake.Release()
	}
	e.Touch()
}

func (e *Engine) sleeping(on bool) {
	if on {
		e.Catalog.Hub.Publish(events.Event{Type: events.PCSleeping})
		return
	}
	e.Catalog.Verify(0)
}

// tvChanged réveille la fenêtre, et prévient les téléphones si ce qui passe sur la télé a changé pour eux.
func (e *Engine) tvChanged() {
	e.Touch()
	e.API.CastChanged()
}

// Touch réveille la fenêtre et l'icône.
func (e *Engine) Touch() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.version++
	close(e.changed)
	e.changed = make(chan struct{})
}

// Changed rend le numéro d'état actuel, et un canal fermé au prochain changement.
func (e *Engine) Changed() (int64, <-chan struct{}) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.version, e.changed
}

// AddFolder partage un dossier, en lecture seule.
func (e *Engine) AddFolder(dir string) error {
	dir = filepath.Clean(dir)
	if !filepath.IsAbs(dir) {
		return apierr.BadRequest
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	i, err := os.Stat(dir)
	if err != nil || !i.IsDir() {
		return apierr.FolderNotFound
	}
	if tooBroad(dir) {
		return apierr.FolderTooBroad
	}
	if _, err := os.ReadDir(dir); err != nil {
		return apierr.AccessDenied
	}
	f := config.Folder{Path: dir, Name: filepath.Base(dir)}
	if filepath.Dir(dir) == dir { // « D:\ »
		f.Name = strings.TrimRight(dir, `\/`)
	}
	err = e.Config.Update(func(c *config.Data) error {
		for _, o := range c.Folders {
			if within(o.Path, dir) || within(dir, o.Path) {
				return apierr.FolderShared
			}
		}
		f.ID = catalog.FolderID(c.PCID, dir)
		c.Folders = append(c.Folders, f)
		return nil
	})
	if err != nil {
		return err
	}
	if err := e.listen(); err != nil {
		_ = e.RemoveFolder(f.ID)
		return err
	}
	e.Log.Info("dossier partagé", "dossier", f.ID)
	e.Catalog.AddFolder(f.ID, f.Name, f.Path, true)
	return nil
}

func within(parent, child string) bool {
	r, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(r)
}

// tooBroad refuse le disque du système et ses dossiers : personne n'y range ses films, et ils n'ont rien à faire sur le
// réseau.
func tooBroad(dir string) bool {
	if runtime.GOOS == "windows" {
		win := os.Getenv("SystemRoot")
		return win != "" && (within(dir, win) || within(win, dir))
	}
	for _, d := range []string{"/etc", "/proc", "/sys", "/dev", "/boot", "/usr", "/System", "/Library"} {
		if within(dir, d) || within(d, dir) {
			return true
		}
	}
	return false
}

// RemoveFolder arrête de partager un dossier et coupe ses lectures. Rien n'est effacé du disque.
func (e *Engine) RemoveFolder(id string) error {
	root := ""
	err := e.Config.Update(func(c *config.Data) error {
		kept := c.Folders[:0]
		for _, f := range c.Folders {
			if f.ID == id {
				root = f.Path
			} else {
				kept = append(kept, f)
			}
		}
		if root == "" {
			return apierr.FolderNotFound
		}
		c.Folders = kept
		return nil
	})
	if err != nil {
		return err
	}
	e.Catalog.RemoveFolder(id)
	e.Media.Revoke(func(g *media.Grant) bool { return g.Root == root })
	e.Touch()
	return nil
}

// RemoveDevice retire un téléphone : sa clé, ses liens et sa connexion sont coupés tout de suite.
func (e *Engine) RemoveDevice(id string) error {
	found, err := e.Pairing.Remove(id)
	if err != nil {
		return err
	}
	if !found {
		return apierr.DeviceRemoved
	}
	e.Media.Revoke(func(g *media.Grant) bool { return g.Device == id })
	e.API.Dismiss(id)
	e.Channels.Remove(e.Config.Get().Devices)
	e.Online.Remove(e.Config.Get().Devices)
	e.Profiles.Forget(id)
	e.TV.DeviceGone(id)
	e.Sources.Devices(e.Config.Get().Devices)
	e.Home.Devices(e.Config.Get().Devices)
	e.Pack.Devices(e.Config.Get().Devices)
	e.Log.Info("appareil retiré", "appareil", id)
	e.Touch()
	return nil
}

// SetPaused coupe tout le partage, ou le reprend.
func (e *Engine) SetPaused(on bool) error {
	if e.Config.Get().Paused == on {
		return nil
	}
	if err := e.Config.Update(func(c *config.Data) error { c.Paused = on; return nil }); err != nil {
		return err
	}
	t := events.SharingResumed
	if on {
		t = events.SharingPaused
		e.Media.Revoke(func(g *media.Grant) bool { return g.Device != OwnDevice })
	}
	e.Catalog.Hub.Publish(events.Event{Type: t})
	e.Touch()
	return nil
}

// SetName change le nom du PC montré dans l'appli.
func (e *Engine) SetName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 60 || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		return apierr.BadRequest
	}
	if err := e.Config.Update(func(c *config.Data) error { c.Name = name; return nil }); err != nil {
		return err
	}
	e.netMu.Lock()
	if e.announcer != nil {
		e.announcer.Rename(name)
	}
	e.netMu.Unlock()
	e.Touch()
	return nil
}

// Addresses rend les adresses du PC sur le réseau de la maison.
func (e *Engine) Addresses() []netip.Addr {
	_, ips := netx.Interfaces()
	return ips
}

// PairLink rend le lien du QR code pour le code affiché.
func (e *Engine) PairLink(s pairing.Session) string {
	return e.Pairing.Link(s, e.Config.Get().Name, e.Addresses(), e.APIPort)
}
