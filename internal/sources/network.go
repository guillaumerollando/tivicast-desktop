package sources

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/nas"
)

// ---------------------------------------------------------------- appareils et dossiers du réseau

const maxVideos = 30000

// Host retrouve un appareil retenu ici, ou donné par un téléphone, avec son compte.
func (s *Store) Host(id string) (nas.Host, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host(id)
}

func (s *Store) host(id string) (nas.Host, bool) {
	for _, h := range s.d.Hosts {
		if HostID(h) == id {
			return h, true
		}
	}
	for _, p := range s.d.Phones {
		for _, h := range p.Hosts {
			if HostID(h) == id {
				return h, true
			}
		}
	}
	return nas.Host{}, false
}

// SaveHost retient un appareil et son compte (après une connexion réussie, ou un ajout à la main).
func (s *Store) SaveHost(h nas.Host) error {
	h.Host, h.Name = strings.TrimSpace(h.Host), strings.TrimSpace(h.Name)
	if h.Name == "" {
		h.Name = h.Host
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := HostID(h)
	rest := []nas.Host{h}
	for _, x := range s.d.Hosts {
		if HostID(x) != id {
			rest = append(rest, x)
		}
	}
	s.d.Hosts = rest[:min(len(rest), 20)]
	// Les dossiers de cet appareil gardent le compte à jour, et les téléphones aussi.
	for i := range s.d.Shares {
		if HostID(s.d.Shares[i].Host) == id {
			s.d.Shares[i].Host = h
			sh := s.d.Shares[i]
			s.order(shareOrder(sh))
		}
	}
	return s.done(false)
}

// Forget oublie un appareil retenu ici, et retire ses dossiers de l'accueil.
func (s *Store) Forget(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Hosts = slices.DeleteFunc(s.d.Hosts, func(h nas.Host) bool { return HostID(h) == id })
	var gone []Share
	s.d.Shares = slices.DeleteFunc(s.d.Shares, func(sh Share) bool {
		if HostID(sh.Host) == id {
			gone = append(gone, sh)
			return true
		}
		return false
	})
	for _, sh := range gone {
		delete(s.videos, sh.ID)
		_ = os.Remove(s.inventory(sh.ID))
		s.order(Order{ID: sh.ID, Kind: "share", Removed: true, Host: sh.Host.Host, Port: sh.Host.Port, Ref: sh.Ref})
	}
	return s.done(len(gone) > 0)
}

func shareOrder(sh Share) Order {
	return Order{ID: sh.ID, Kind: "share", Name: sh.Title, Ref: sh.Ref, Host: sh.Host.Host, Port: sh.Host.Port, Device: sh.Host.Name,
		User: sh.Host.User, Pass: sh.Host.Pass, Domain: sh.Host.Domain}
}

// AddShare montre un dossier d'un appareil sur l'accueil : ses vidéos sont inventoriées tout de suite.
func (s *Store) AddShare(h nas.Host, ref, title string) (Share, error) {
	ref = strings.Trim(ref, "/")
	title = strings.TrimSpace(title)
	if title == "" {
		title = h.Name
		if ref != "" {
			title = ref[strings.LastIndex(ref, "/")+1:]
		}
	}
	sh := Share{ID: ShareID(h.Host, h.Port, ref), Host: h, Ref: ref, Title: title}
	s.mu.Lock()
	s.d.Shares = append(slices.DeleteFunc(s.d.Shares, func(x Share) bool { return x.ID == sh.ID }), sh)
	s.order(shareOrder(sh))
	err := s.done(false)
	s.mu.Unlock()
	if err != nil {
		return Share{}, err
	}
	go s.Scan(sh.ID)
	return sh, nil
}

// Scan refait l'inventaire des vidéos d'un dossier réseau.
func (s *Store) Scan(id string) {
	s.mu.Lock()
	var sh *Share
	for i := range s.d.Shares {
		if s.d.Shares[i].ID == id {
			c := s.d.Shares[i]
			sh = &c
		}
	}
	if sh == nil || s.busy[id] {
		s.mu.Unlock()
		return
	}
	s.busy[id] = true
	s.changed(false)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	v, err := nas.Scan(ctx, sh.Host, sh.Ref, maxVideos)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, id)
	if err != nil {
		s.log.Info("inventaire du disque réseau en échec", "dossier", id, "err", nas.Failure(err))
		s.changed(false)
		return
	}
	s.videos[id] = v
	if b, err := json.Marshal(v); err == nil && os.MkdirAll(s.dir, 0o700) == nil {
		_ = config.WriteFile(s.inventory(id), b)
	}
	for i := range s.d.Shares {
		if s.d.Shares[i].ID == id {
			s.d.Shares[i].Count, s.d.Shares[i].Scanned = len(v), time.Now().UnixMilli()
		}
	}
	s.log.Info("disque réseau inventorié", "dossier", id, "vidéos", len(v))
	_ = s.done(true)
}

// ScanAll refait l'inventaire de tous les dossiers réseau d'ici.
func (s *Store) ScanAll() {
	s.mu.Lock()
	var ids []string
	for _, sh := range s.d.Shares {
		ids = append(ids, sh.ID)
	}
	s.mu.Unlock()
	for _, id := range ids {
		go s.Scan(id)
	}
}

// phoneRoot retrouve un dossier réseau d'un téléphone. À appeler avec le verrou.
func (s *Store) phoneRoot(id string) (PhoneRoot, nas.Host, bool) {
	for _, p := range s.d.Phones {
		for _, r := range p.Roots {
			if r.Host >= 0 && r.Host < len(p.Hosts) && ShareID(p.Hosts[r.Host].Host, p.Hosts[r.Host].Port, r.Ref) == id {
				return r, p.Hosts[r.Host], true
			}
		}
	}
	return PhoneRoot{}, nas.Host{}, false
}

// ---------------------------------------------------------------- ce que disent les téléphones

// FromPhone note les sources d'un téléphone. Une source qu'il avait et qu'il n'a plus a été retirée chez lui : si elle
// venait d'ici, elle est retirée ici aussi. Une source retirée ici, puis remise sur le téléphone après qu'il a appliqué
// le retrait, revient. lists ou roots nil : appli d'avant la synchronisation, rien ne change.
func (s *Store) FromPhone(device, name string, lists []PhoneList, roots []PhoneRoot, hosts []nas.Host, seen int64) {
	if lists == nil || roots == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.d.Phones[device]
	keys := []string{}
	for _, l := range lists {
		keys = append(keys, key(device, l))
	}
	for _, r := range roots {
		if r.Host >= 0 && r.Host < len(hosts) {
			keys = append(keys, ShareID(hosts[r.Host].Host, hosts[r.Host].Port, r.Ref))
		}
	}
	gone := false
	for _, k := range old.Keys {
		if slices.Contains(keys, k) || seen < s.d.Orders[k].At {
			continue // encore là, ou le téléphone n'a pas encore vu le dernier ordre à son sujet
		}
		for i, l := range s.d.Lists {
			if l.ID == k {
				s.d.Lists = append(s.d.Lists[:i:i], s.d.Lists[i+1:]...)
				_ = os.Remove(s.text(k))
				s.order(Order{ID: k, Kind: "list", Removed: true, URL: l.URL})
				gone = true
				break
			}
		}
		for i, sh := range s.d.Shares {
			if sh.ID == k {
				s.d.Shares = append(s.d.Shares[:i:i], s.d.Shares[i+1:]...)
				delete(s.videos, k)
				_ = os.Remove(s.inventory(k))
				s.order(Order{ID: k, Kind: "share", Removed: true, Host: sh.Host.Host, Port: sh.Host.Port, Ref: sh.Ref})
				gone = true
				break
			}
		}
	}
	for _, k := range keys {
		if o, ok := s.d.Orders[k]; ok && o.Removed && o.At <= seen {
			delete(s.d.Orders, k) // remise sur le téléphone après le retrait
		}
	}
	s.d.Phones[device] = Phone{Name: name, Lists: lists, Roots: roots, Hosts: hosts, Seen: max(seen, old.Seen), Keys: keys}
	if gone {
		s.log.Info("sources retirées sur le téléphone, retirées ici aussi", "appareil", device)
	}
	_ = s.done(gone)
}

// Devices oublie ce que disaient les téléphones qui ne sont plus reliés.
func (s *Store) Devices(devices []config.Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for id := range s.d.Phones {
		if !slices.ContainsFunc(devices, func(d config.Device) bool { return d.ID == id }) {
			delete(s.d.Phones, id)
			changed = true
		}
	}
	if changed {
		_ = s.done(false)
	}
}

// ---------------------------------------------------------------- ce que montre la fenêtre (jamais d'adresse ni de mot de passe)

// ShownList est une liste montrée par la fenêtre.
type ShownList struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Xtream bool   `json:"xtream,omitempty"`
	Remote bool   `json:"remote,omitempty"` // en ligne : se remet à jour
	Guide  string `json:"guide,omitempty"`
	Phone  string `json:"phone,omitempty"` // nom du téléphone d'où elle vient
	Mine   bool   `json:"mine,omitempty"`  // ajoutée sur ce PC
}

// ShownHost est un appareil du réseau retenu.
type ShownHost struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Host  string `json:"host"`
	User  string `json:"user,omitempty"`
	Phone string `json:"phone,omitempty"`
	Mine  bool   `json:"mine,omitempty"`
}

// ShownShare est un dossier réseau montré sur l'accueil.
type ShownShare struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Device   string `json:"device"`
	Host     string `json:"host"` // identifiant de l'appareil
	Ref      string `json:"ref"`
	Count    int    `json:"count"`
	Scanning bool   `json:"scanning,omitempty"`
	Phone    string `json:"phone,omitempty"`
	Mine     bool   `json:"mine,omitempty"`
}

// View est ce que montrent les écrans « Listes TV » et « Réseau ».
type View struct {
	Rev    int64        `json:"rev"`
	Lists  []ShownList  `json:"lists"`
	Hosts  []ShownHost  `json:"hosts"`
	Shares []ShownShare `json:"shares"`
}

// hidden : retiré (ou renommé) ici, et le téléphone ne l'a pas encore appliqué.
func (s *Store) pending(id string, p Phone) (Order, bool) {
	o, ok := s.d.Orders[id]
	return o, ok && o.At > p.Seen
}

// View rend les sources d'ici et celles des téléphones, chacune une fois.
func (s *Store) View(devices []config.Device) View {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := View{Rev: s.rev, Lists: []ShownList{}, Hosts: []ShownHost{}, Shares: []ShownShare{}}
	seen := map[string]bool{}
	for _, l := range s.d.Lists {
		_, x := Account(l.URL)
		v.Lists = append(v.Lists, ShownList{ID: l.ID, Name: l.Name, Count: l.Count, Xtream: x, Remote: !l.File, Guide: l.Guide, Mine: true})
		seen[l.ID] = true
	}
	hostSeen := map[string]bool{}
	for _, h := range s.d.Hosts {
		v.Hosts = append(v.Hosts, ShownHost{ID: HostID(h), Name: h.Name, Host: h.Address(), User: h.User, Mine: true})
		hostSeen[HostID(h)] = true
	}
	for _, sh := range s.d.Shares {
		v.Shares = append(v.Shares, ShownShare{ID: sh.ID, Title: sh.Title, Device: sh.Host.Name, Host: HostID(sh.Host), Ref: sh.Ref, Count: sh.Count,
			Scanning: s.busy[sh.ID], Mine: true})
		seen[sh.ID] = true
	}
	for _, d := range devices {
		p, ok := s.d.Phones[d.ID]
		if !ok {
			continue
		}
		for _, l := range p.Lists {
			k := key(d.ID, l)
			o, wait := s.pending(k, p)
			if seen[k] || wait && o.Removed {
				continue
			}
			seen[k] = true
			sl := ShownList{ID: k, Name: l.Name, Count: l.Count, Remote: l.URL != "", Guide: l.Guide, Phone: d.Name}
			_, sl.Xtream = Account(l.URL)
			if wait {
				sl.Name, sl.Guide = o.Name, o.Guide
			}
			v.Lists = append(v.Lists, sl)
		}
		for i, h := range p.Hosts {
			if id := HostID(h); !hostSeen[id] {
				hostSeen[id] = true
				v.Hosts = append(v.Hosts, ShownHost{ID: id, Name: h.Name, Host: h.Address(), User: h.User, Phone: d.Name})
			}
			for _, r := range p.Roots {
				if r.Host != i {
					continue
				}
				k := ShareID(h.Host, h.Port, r.Ref)
				if o, wait := s.pending(k, p); seen[k] || wait && o.Removed {
					continue
				}
				seen[k] = true
				v.Shares = append(v.Shares, ShownShare{ID: k, Title: r.Title, Device: h.Name, Host: HostID(h), Ref: r.Ref, Phone: d.Name})
			}
		}
	}
	return v
}

// Rev change avec ce que montre la fenêtre.
func (s *Store) Rev() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rev
}
