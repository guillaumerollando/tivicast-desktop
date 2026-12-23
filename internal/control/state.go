// Package control relie la fenêtre et l'icône au partage. Le programme qui partage reste seul en mémoire ; la fenêtre est
// un autre programme, lancé quand on l'ouvre et terminé quand on la ferme. Ils se parlent par un fichier spécial du
// compte de l'utilisateur (socket), jamais par le réseau.
package control

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"rsc.io/qr"

	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
	"github.com/rollandostudio/tivicast-desktop/internal/tv"
)

// État du partage, montré par la fenêtre et l'icône.
const (
	StatusSetup     = "setup"      // aucun dossier choisi
	StatusReady     = "ready"      // prêt
	StatusPaused    = "paused"     // en pause
	StatusNoNetwork = "no_network" // pas de réseau local
	StatusBlocked   = "blocked"    // le pare-feu bloque Tivicast
)

// Folder est un dossier partagé, avec son chemin (la fenêtre est sur le même PC).
type Folder struct {
	catalog.FolderInfo
	Path string `json:"path"`
}

// Device est un téléphone relié.
type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	LastSeen int64  `json:"lastSeen"`
	Online   bool   `json:"online"`
}

// PairingState est le code affiché.
type PairingState struct {
	Code    string `json:"code"`
	Expires int64  `json:"expires"`
	Size    int    `json:"size"`
	Path    string `json:"path"` // dessin SVG du QR code
}

// State est tout ce que montre la fenêtre.
type State struct {
	Version   int64         `json:"version"`
	App       string        `json:"app"`
	OS        string        `json:"os"`
	Name      string        `json:"name"`
	Lang      string        `json:"lang"`
	Chosen    string        `json:"chosen"`   // langue choisie ; vide : automatique
	Detected  string        `json:"detected"` // langue du système
	Status    string        `json:"status"`
	Firewall  string        `json:"firewall"`
	Folders   []Folder      `json:"folders"`
	Devices   []Device      `json:"devices"`
	Playing   []string      `json:"playing"`
	Catalog   int64         `json:"catalog"` // numéro du catalogue : la vue de la collection relit ce qui a changé
	Pairing   *PairingState `json:"pairing"`
	Channels  int           `json:"channels"`    // chaînes de télé reçues des téléphones
	ChanKey   string        `json:"channelsKey"` // change avec elles
	Online    string        `json:"online"`      // change avec les films d'abonnement et des disques réseau
	Services  string        `json:"services"`    // change avec les sources ouvertes et leurs catalogues (services.go)
	History   string        `json:"history"`     // change avec ce qui a été regardé
	Watchlist string        `json:"watchlist"`   // change avec « À voir » (et le profil choisi)
	Paused    bool          `json:"pausedShare"`
	TVs       []tv.Device   `json:"tvs"`
	Searching bool          `json:"tvSearching"`
	TV        string        `json:"tv"`       // télé choisie ; vide : ce PC
	Cast      *tv.Now       `json:"cast"`     // ce qui passe sur la télé
	CastMore  *castMore     `json:"castMore"` // ce que l'écran « En cours » en propose (sous-titres, langue, passages)
	Titles    string        `json:"titles"`   // change quand des affiches sont arrivées
	Posters   bool          `json:"posters"`  // affiches et résumés demandés à TMDB
	Free      bool          `json:"free"`     // films libres demandés
	Embed     bool          `json:"embed"`    // sous-titres intégrés aux MP4 pour les télés DLNA
	Smooth    bool          `json:"smooth"`   // diaporama fluide de l'album
	Look      lookState     `json:"look"`     // personnalisation (pack soutien)
	Autostart bool          `json:"autostart"`
	Tray      bool          `json:"tray"`
	Settings  bool          `json:"settings"` // réglages demandés par le menu de l'icône
	Profiles  ProfilesState `json:"profiles"`
	Update    string        `json:"update"` // version plus récente publiée, à annoncer ; vide : rien à dire
}

// lookState : la couleur et le noir intégral choisis, et si le pack soutien est là pour les appliquer.
type lookState struct {
	Pack   bool   `json:"pack"`
	Accent string `json:"accent"`
	Oled   bool   `json:"oled"`
}

// qrCache évite de redessiner le QR code à chaque changement.
type qrCache struct {
	mu   sync.Mutex
	link string
	size int
	path string
}

func (q *qrCache) draw(link string) (int, string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.link == link {
		return q.size, q.path
	}
	c, err := qr.Encode(link, qr.L) // affiché en grand sur un écran : pas besoin de plus de redondance
	if err != nil {
		return 0, ""
	}
	var b strings.Builder
	for y := range c.Size {
		for x := 0; x < c.Size; x++ {
			n := 0
			for x+n < c.Size && c.Black(x+n, y) {
				n++
			}
			if n > 0 {
				fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", x, y, n, n)
				x += n
			}
		}
	}
	q.link, q.size, q.path = link, c.Size, b.String()
	return q.size, q.path
}

func (s *Server) state() State {
	e := s.Engine
	v, _ := e.Changed()
	c := e.Config.Get()
	st := State{Version: v, App: engine.Version, OS: runtime.GOOS, Name: c.Name, Lang: s.lang(), Chosen: c.Lang, Detected: Lang(""), Folders: []Folder{}, Devices: []Device{},
		Playing: []string{}, Catalog: e.Catalog.Hub.Seq(), Titles: s.titles.Seq(), Posters: !c.NoTitles, Free: c.FreeFilms, Embed: !c.NoEmbedSubs, Smooth: c.SmoothSlides, Look: lookState{Pack: e.Pack.Unlocked(), Accent: c.Accent, Oled: c.Oled}, Autostart: system.Autostart(), Firewall: string(system.CheckFirewall()), Tray: s.Tray == nil || s.Tray(), Settings: s.settings.Load()}
	st.Channels, st.ChanKey = e.Channels.State()
	st.Online, _ = e.Online.Rev()
	st.Services = s.servicesKey()
	// La télé choisie éteinte n'est plus « la télé » (la vidéo se lit ici) ; elle reste dans la liste, « éteinte ? ».
	st.History, st.Paused, st.TV, st.Cast = e.History.Rev(), c.Paused, s.chosenTV().ID, s.tv.Now()
	st.TVs, st.Searching = s.tv.List(c.TV.ID)
	st.Profiles = s.profilesState()
	st.Watchlist = strconv.FormatInt(e.Watchlist.Rev(), 10) + "|" + e.Profiles.Current()
	if s.update != nil {
		st.Update = s.update.Newer()
	}
	st.CastMore = s.castMore(st.Cast)
	if st.Cast != nil { // l'adresse d'un abonnement contient un mot de passe : la fenêtre n'en a pas besoin
		now := *st.Cast
		if now.Poster != "" { // seulement son empreinte : l'image se redemande quand elle change (tv.js, posterTag)
			now.Poster = online.Hash(now.Poster)
		}
		if !strings.HasPrefix(now.Key, pcKey) { // une vidéo de ce PC garde sa clé : « Lire sur cet ordinateur » la rouvre
			now.Key = online.Hash(now.Key)
		}
		st.Cast = &now
	}
	paths := map[string]string{}
	for _, f := range c.Folders {
		paths[f.ID] = f.Path
	}
	for _, f := range e.Catalog.Folders() {
		st.Folders = append(st.Folders, Folder{f, paths[f.ID]})
	}
	for _, d := range c.Devices {
		st.Devices = append(st.Devices, Device{d.ID, d.Name, d.Platform, d.LastSeen, e.API.Connected(d.ID)})
	}
	for _, g := range e.Media.Playing() {
		st.Playing = append(st.Playing, g.Title())
	}
	if p, ok := e.Pairing.Current(); ok && e.APIPort > 0 {
		size, path := s.qr.draw(e.PairLink(p))
		st.Pairing = &PairingState{Code: p.Code[:4] + "-" + p.Code[4:], Expires: p.Expires.UnixMilli(), Size: size, Path: path}
	}
	switch {
	case len(c.Folders) == 0 && len(c.Devices) == 0:
		st.Status = StatusSetup
	case c.Paused:
		st.Status = StatusPaused
	case len(e.Addresses()) == 0:
		st.Status = StatusNoNetwork
	case st.Firewall == string(system.FirewallBlocked):
		st.Status = StatusBlocked
	default:
		st.Status = StatusReady
	}
	return st
}
