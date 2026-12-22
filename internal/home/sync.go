package home

// « Mes favoris » en commun avec les téléphones reliés : ordre, nom, icône, couleur, ajouts et retraits.
//
// Le protocole parle en clés du téléphone (Library.favOrder) :
//   - « f:<KIND:hôte:port:chemin> » dossier du réseau (LanStore.Folder.key),
//   - « c:<adresse> » chaîne favorite,
//   - « s:<clé> » site (Bookmark.key : l'adresse sans « https:// », sans « www. », sans « / » final, en minuscules),
//   - « a:<id> » ambiance.
// Ici, « c: » est suivi de l'identifiant de la chaîne (channels.Channel.ID) et « s: » de l'adresse du site ; « f: » et
// « a: » sont les mêmes. Toute la traduction est dans toPhone et toPC.
//
// Comme pour les sources : le PC note chaque changement fait ici dans un ordre numéroté (GET /v1/home) ; le téléphone
// applique ceux qu'il n'a pas vus et donne ses favoris avec le dernier appliqué (« seen », dans PUT /v1/library). Ce qui
// change entre deux envois du téléphone a été changé sur lui : le PC le reprend, sauf si un ordre plus récent qu'il n'a
// pas encore appliqué dit le contraire.

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

// SyncFile : où en est la synchro (ordres donnés, derniers favoris de chaque téléphone).
const SyncFile = "accueil-synchro.json"

const maxOrders = 400

// Folder : un dossier du réseau mis en favori sur un téléphone. Key : LanStore.Folder.key, sans « f: ».
type Folder struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"` // SHARE, MEDIA_SERVER, PC
	Host   string `json:"host"`
	Port   int    `json:"port"` // -1 : port habituel
	Device string `json:"device"`
	Ref    string `json:"ref"` // « partage/dossier »
	Title  string `json:"title"`
}

// PhoneChannel : une chaîne favorite du téléphone.
type PhoneChannel struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// PhoneSite : un site favori du téléphone.
type PhoneSite struct {
	Key  string `json:"key"` // sans « s: »
	URL  string `json:"url"`
	Name string `json:"name"`
}

// Phone : les favoris d'un téléphone (champ « home » de PUT /v1/library), en clés du téléphone.
type Phone struct {
	Order     []string         `json:"order"`
	Styles    map[string]Style `json:"styles"` // couleur « #RRGGBB »
	Folders   []Folder         `json:"folders"`
	Channels  []PhoneChannel   `json:"channels"`
	Sites     []PhoneSite      `json:"sites"`
	Ambiances []string         `json:"ambiances"` // identifiants, sans « a: »
	Seen      int64            `json:"seen"`      // dernier ordre du PC appliqué
}

// Order : un changement fait sur le PC, à refaire sur le téléphone. Clés du téléphone.
type Order struct {
	At int64 `json:"at"`
	// order (Keys), style (Key, Style), remove (Key ; URL pour un site), site (Key, URL, Name : ajouté ou renommé) ;
	// chaînes, par leur adresse URL : channel (mise en favori : Key, Name, Logo, Headers, Page), hide et unhide
	// (masquée, réaffichée), forget (retirée des récentes), rename (chaîne regardée renommée : Name, vide pour celui
	// d'origine).
	Kind    string            `json:"kind"`
	Key     string            `json:"key,omitempty"`
	Keys    []string          `json:"keys,omitempty"`
	Style   *Style            `json:"style,omitempty"`
	URL     string            `json:"url,omitempty"`
	Name    string            `json:"name,omitempty"`
	Logo    string            `json:"logo,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Page    string            `json:"page,omitempty"`
	// folder : dossier du réseau mis en favori sur le PC (Key, Folder), comme l'étoile de l'écran Réseau du téléphone.
	Folder *Folder `json:"folder,omitempty"`
}

type syncData struct {
	Orders map[string]Order `json:"orders"` // par sujet : « #order », « style|<clé> », sinon la clé
	Last   int64            `json:"last"`
	Phones map[string]Phone `json:"phones"`
	// Mine : dossiers mis en favori ici, tant qu'aucun téléphone ne les a repris dans sa liste.
	Mine []Folder `json:"mine,omitempty"`
}

// Sync tient la synchro de « Mes favoris ». Les réglages restent dans accueil.json (Load, Save) et les sites dans
// favoris-web.json (Sites) : ce qui les change passe par Window, EditSites et FromPhone.
type Sync struct {
	dir string
	log *slog.Logger
	mu  sync.Mutex
	d   syncData

	// ChannelURL : l'adresse d'une chaîne d'après son identifiant (vide : inconnue).
	ChannelURL func(id string) string
	// OnOrders : un ordre de plus pour les téléphones. OnChange : la fenêtre a de quoi se redessiner.
	OnOrders, OnChange func()
}

// OpenSync lit l'état de la synchro.
func OpenSync(dir string, log *slog.Logger) *Sync {
	s := &Sync{dir: dir, log: log, ChannelURL: func(string) string { return "" }, OnOrders: func() {}, OnChange: func() {}}
	if b, err := os.ReadFile(filepath.Join(dir, SyncFile)); err == nil {
		_ = json.Unmarshal(b, &s.d)
	}
	if s.d.Orders == nil {
		s.d.Orders = map[string]Order{}
	}
	if s.d.Phones == nil {
		s.d.Phones = map[string]Phone{}
	}
	return s
}

func (s *Sync) save() {
	b, _ := json.Marshal(s.d)
	if err := config.WriteFile(filepath.Join(s.dir, SyncFile), b); err != nil {
		s.log.Warn("synchro des favoris non gardée", "err", err)
	}
}

// Orders : les ordres, du plus ancien au plus récent.
func (s *Sync) Orders() []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Order, 0, len(s.d.Orders))
	for _, o := range s.d.Orders {
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b Order) int { return int(a.At - b.At) })
	return out
}

// order note un ordre (le plus récent sur un même sujet remplace l'ancien).
func (s *Sync) order(topic string, o Order) {
	s.d.Last = max(s.d.Last+1, time.Now().UnixMilli())
	o.At = s.d.Last
	s.d.Orders[topic] = o
	for len(s.d.Orders) > maxOrders {
		old := ""
		for k, x := range s.d.Orders {
			if old == "" || x.At < s.d.Orders[old].At {
				old = k
			}
		}
		delete(s.d.Orders, old)
	}
}

// Folders : les dossiers du réseau favoris des téléphones reliés.
func (s *Sync) Folders() []Folder {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Folder{}
	seen := map[string]bool{}
	for _, p := range s.d.Phones {
		for _, f := range p.Folders {
			if !seen[f.Key] {
				seen[f.Key] = true
				out = append(out, f)
			}
		}
	}
	for _, f := range s.d.Mine {
		if !seen[f.Key] {
			seen[f.Key] = true
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b Folder) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// Devices oublie les favoris des téléphones qui ne sont plus reliés.
func (s *Sync) Devices(devices []config.Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.d.Phones)
	for id := range s.d.Phones {
		if !slices.ContainsFunc(devices, func(d config.Device) bool { return d.ID == id }) {
			delete(s.d.Phones, id)
		}
	}
	if len(s.d.Phones) != n {
		s.save()
	}
}

// channelID : l'identifiant d'une chaîne ici.
func channelID(address string) string { return channels.Channel{URL: address}.ID() }

// toPhone traduit une clé d'ici ; faux : rien à en dire au téléphone.
func (s *Sync) toPhone(k string) (string, bool) {
	kind, rest, ok := strings.Cut(k, ":")
	if !ok || rest == "" {
		return "", false
	}
	switch kind {
	case "f", "a":
		return k, true
	case "s":
		return "s:" + SiteKey(rest), true
	case "c":
		if u := s.ChannelURL(rest); u != "" {
			return "c:" + u, true
		}
		for _, p := range s.d.Phones {
			for _, c := range p.Channels {
				if channelID(c.URL) == rest {
					return "c:" + c.URL, true
				}
			}
		}
	}
	return "", false
}

// toPC traduit une clé du téléphone ; faux : pas (encore) de favori ici qui y corresponde.
func (s *Sync) toPC(k string, sites []Favorite, ph Phone) (string, bool) {
	kind, rest, ok := strings.Cut(k, ":")
	if !ok || rest == "" {
		return "", false
	}
	switch kind {
	case "f", "a":
		return k, true
	case "c":
		return "c:" + channelID(rest), true
	case "s":
		for _, f := range sites {
			if SitePage(f.URL) && SiteKey(f.URL) == rest {
				return "s:" + f.URL, true
			}
		}
		for _, x := range ph.Sites {
			if x.Key == rest && x.URL != "" {
				return "s:" + x.URL, true
			}
		}
	}
	return "", false
}

// Window enregistre les réglages venus de la fenêtre, et note pour les téléphones ce qui a changé.
func (s *Sync) Window(next Prefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	mu.Lock()
	old := load(s.dir)
	err := save(s.dir, next)
	mu.Unlock()
	if err != nil {
		return err
	}
	next = next.clean()
	n := len(s.d.Orders)
	at := s.d.Last
	if !slices.Equal(old.Order, next.Order) {
		keys := []string{}
		for _, k := range next.Order {
			if pk, ok := s.toPhone(k); ok && !slices.Contains(keys, pk) {
				keys = append(keys, pk)
			}
		}
		s.order("#order", Order{Kind: "order", Keys: keys})
	}
	for k, st := range next.Styles {
		if old.Styles[k] != st {
			if pk, ok := s.toPhone(k); ok {
				s.order("style|"+pk, Order{Kind: "style", Key: pk, Style: &st})
			}
		}
	}
	for k := range old.Styles {
		if _, ok := next.Styles[k]; !ok {
			if pk, ok := s.toPhone(k); ok {
				s.order("style|"+pk, Order{Kind: "style", Key: pk, Style: &Style{}})
			}
		}
	}
	for _, k := range next.Hidden {
		if !slices.Contains(old.Hidden, k) {
			if pk, ok := s.toPhone(k); ok {
				s.order(pk, Order{Kind: "remove", Key: pk})
			}
		}
	}
	if len(s.d.Orders) != n || s.d.Last != at {
		s.save()
		s.OnOrders()
	}
	return nil
}

// ChannelFav met en favori ici la chaîne id (adresse, nom, logo… dans c), ou l'en retire, et le note pour les téléphones.
func (s *Sync) ChannelFav(id string, c channels.Channel, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, pk := "c:"+id, "c:"+c.URL
	mu.Lock()
	p := load(s.dir)
	p.Hidden = slices.DeleteFunc(p.Hidden, func(x string) bool { return x == k })
	if on {
		s.order(pk, Order{Kind: "channel", Key: pk, URL: c.URL, Name: c.Name, Logo: c.Logo, Headers: c.Headers, Page: c.Page})
	} else {
		p.Hidden = append(p.Hidden, k)
		p.Order = slices.DeleteFunc(p.Order, func(x string) bool { return x == k })
		s.order(pk, Order{Kind: "remove", Key: pk})
	}
	err := save(s.dir, p)
	mu.Unlock()
	if err != nil {
		return err
	}
	s.save()
	s.OnOrders()
	return nil
}

// FolderFav met en favori ici le dossier du réseau f (Key : « SHARE:hôte:port:chemin »), ou l'en retire, et le note
// pour les téléphones (ordres « folder » et « remove »).
func (s *Sync) FolderFav(f Folder, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := "f:" + f.Key
	mu.Lock()
	p := load(s.dir)
	p.Hidden = slices.DeleteFunc(p.Hidden, func(x string) bool { return x == k })
	s.d.Mine = slices.DeleteFunc(s.d.Mine, func(x Folder) bool { return x.Key == f.Key })
	if on {
		s.d.Mine = append(s.d.Mine, f)
		s.order(k, Order{Kind: "folder", Key: k, Name: f.Title, Folder: &f})
	} else {
		p.Hidden = append(p.Hidden, k)
		p.Order = slices.DeleteFunc(p.Order, func(x string) bool { return x == k })
		s.order(k, Order{Kind: "remove", Key: k})
	}
	err := save(s.dir, p)
	mu.Unlock()
	if err != nil {
		return err
	}
	s.save()
	s.OnOrders()
	s.OnChange()
	return nil
}

// ChannelOrder note pour les téléphones un choix fait ici sur une chaîne : hide, unhide, forget ou rename (name).
func (s *Sync) ChannelOrder(kind, address, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	topic := kind + "|" + address
	if kind == "unhide" {
		topic = "hide|" + address
	}
	s.order(topic, Order{Kind: kind, URL: address, Name: name})
	s.save()
	s.OnOrders()
}

// EditSites change les favoris du navigateur, et note pour les téléphones les sites ajoutés, renommés ou retirés.
func (s *Sync) EditSites(change func([]Favorite) []Favorite) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sitesMu.Lock()
	old := readSites(s.dir)
	next := change(slices.Clone(old))
	err := writeSites(s.dir, next)
	sitesMu.Unlock()
	if err != nil {
		return err
	}
	at := s.d.Last
	s.sitesChanged(old, next)
	if s.d.Last != at {
		s.save()
		s.OnOrders()
	}
	return nil
}

func (s *Sync) sitesChanged(old, next []Favorite) {
	find := func(l []Favorite, u string) (Favorite, bool) {
		i := slices.IndexFunc(l, func(f Favorite) bool { return f.URL == u })
		if i < 0 {
			return Favorite{}, false
		}
		return l[i], true
	}
	for _, f := range next {
		if o, ok := find(old, f.URL); SitePage(f.URL) && (!ok || o.Title != f.Title) {
			k := "s:" + SiteKey(f.URL)
			s.order(k, Order{Kind: "site", Key: k, URL: f.URL, Name: f.Title})
		}
	}
	for _, f := range old {
		if _, ok := find(next, f.URL); !ok && SitePage(f.URL) {
			k := "s:" + SiteKey(f.URL)
			s.order(k, Order{Kind: "remove", Key: k, URL: f.URL})
		}
	}
}

// keys : les favoris d'un téléphone, en clés du téléphone.
func (p Phone) keys() []string {
	out := []string{}
	for _, f := range p.Folders {
		out = append(out, "f:"+f.Key)
	}
	for _, c := range p.Channels {
		out = append(out, "c:"+c.URL)
	}
	for _, x := range p.Sites {
		out = append(out, "s:"+x.Key)
	}
	for _, a := range p.Ambiances {
		out = append(out, "a:"+a)
	}
	return out
}

// FromPhone reprend ici ce qui a changé dans les favoris du téléphone device depuis son envoi précédent.
func (s *Sync) FromPhone(device string, ph Phone) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	sitesMu.Lock()
	defer sitesMu.Unlock()
	p := load(s.dir)
	sites := readSites(s.dir)
	old, had := s.d.Phones[device]
	// newer : le téléphone a vu le dernier ordre du PC sur ce sujet ; sinon c'est l'ordre du PC qui l'emporte.
	newer := func(topic string) bool { return ph.Seen >= s.d.Orders[topic].At }
	before, now := old.keys(), ph.keys()
	prefsChanged, sitesChanged := false, false
	unhide := func(k string) {
		if i := slices.Index(p.Hidden, k); i >= 0 {
			p.Hidden = slices.Delete(p.Hidden, i, i+1)
			prefsChanged = true
		}
	}
	if had {
		for _, k := range before {
			if slices.Contains(now, k) || !newer(k) {
				continue
			}
			// Retiré sur le téléphone. Chaînes et dossiers : ils disparaissent d'eux-mêmes (ils viennent du téléphone).
			switch k[0] {
			case 's':
				n := len(sites)
				sites = slices.DeleteFunc(sites, func(f Favorite) bool { return SitePage(f.URL) && "s:"+SiteKey(f.URL) == k })
				sitesChanged = sitesChanged || len(sites) != n
			case 'a':
				if !slices.Contains(p.Hidden, k) {
					p.Hidden = append(p.Hidden, k)
					prefsChanged = true
				}
			}
		}
	}
	for _, x := range ph.Sites {
		k := "s:" + x.Key
		if (had && slices.Contains(before, k)) || !newer(k) || !SitePage(x.URL) {
			continue
		}
		if _, ok := s.toPC(k, sites, Phone{}); !ok {
			sites = append([]Favorite{{URL: x.URL, Title: x.Name}}, sites...)
			sitesChanged = true
		}
	}
	ordered := false
	if !had { // premier envoi de ce téléphone : il reçoit les sites gardés ici qu'il n'a pas
		for _, f := range sites {
			k := "s:" + SiteKey(f.URL)
			if SitePage(f.URL) && !slices.Contains(now, k) {
				s.order(k, Order{Kind: "site", Key: k, URL: f.URL, Name: f.Title})
				ordered = true
			}
		}
	}
	for _, k := range now {
		if had && !slices.Contains(before, k) && newer(k) {
			if pk, ok := s.toPC(k, sites, ph); ok {
				unhide(pk) // remis sur le téléphone après un retrait ici
			}
		}
	}
	if (had && !slices.Equal(old.Order, ph.Order) || !had && len(p.Order) == 0) && newer("#order") {
		keys := []string{}
		for _, k := range ph.Order {
			if pk, ok := s.toPC(k, sites, ph); ok && !slices.Contains(keys, pk) {
				keys = append(keys, pk)
			}
		}
		rest := slices.DeleteFunc(slices.Clone(p.Order), func(k string) bool { return slices.Contains(keys, k) })
		if next := append(keys, rest...); !slices.Equal(next, p.Order) {
			p.Order, prefsChanged = next, true
		}
	}
	styled := map[string]bool{}
	for k := range ph.Styles {
		styled[k] = true
	}
	for k := range old.Styles {
		styled[k] = true
	}
	for k := range styled {
		st := ph.Styles[k]
		if k[0] == 'c' || k[0] == 's' {
			st = Style{Name: st.Name} // chaînes et sites : seulement un nom
		}
		changed := had && old.Styles[k] != ph.Styles[k] || !had && (k[0] == 'f' || k[0] == 'a') && st != Style{}
		pk, ok := s.toPC(k, sites, ph)
		if !changed || !ok || !newer("style|"+k) || !had && p.Styles[pk] != (Style{}) {
			continue
		}
		if cur := p.Styles[pk]; cur != st {
			if st == (Style{}) {
				delete(p.Styles, pk)
			} else {
				p.Styles[pk] = st
			}
			prefsChanged = true
		}
	}
	s.d.Phones[device] = ph
	// Un dossier mis en favori ici et repris par le téléphone : c'est lui qui le garde désormais.
	s.d.Mine = slices.DeleteFunc(s.d.Mine, func(x Folder) bool {
		return slices.ContainsFunc(ph.Folders, func(f Folder) bool { return f.Key == x.Key })
	})
	s.save()
	if prefsChanged {
		if err := save(s.dir, p); err != nil {
			s.log.Warn("favoris du téléphone non gardés", "err", err)
		}
	}
	if sitesChanged {
		if err := writeSites(s.dir, sites); err != nil {
			s.log.Warn("sites du téléphone non gardés", "err", err)
		}
	}
	if ordered {
		s.OnOrders()
	}
	s.OnChange()
}
