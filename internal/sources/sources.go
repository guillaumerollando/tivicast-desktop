// Package sources : les listes de chaînes, abonnements et dossiers de disques réseau ajoutés sur ce PC, et leur
// synchronisation avec les téléphones reliés.
//
// Chaque source a le même identifiant des deux côtés : celui d'une liste vient de son adresse, celui d'un dossier
// réseau de l'appareil et du chemin. Ce qui est ajouté, renommé ou retiré ici devient un « ordre » daté, que chaque
// téléphone relié lit (GET /v1/sources) et applique une fois. Dans l'autre sens, le téléphone donne la liste de ses
// sources avec ses abonnements (PUT /v1/library) : une source qu'il avait et qu'il n'a plus a été retirée chez lui, et
// l'est donc ici aussi. Les adresses et les mots de passe restent dans un fichier réservé à l'utilisateur, jamais
// dans le journal.
package sources

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/channels"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/nas"
	"github.com/rollandostudio/tivicast-desktop/internal/online"
)

// Erreurs que la fenêtre explique.
var (
	ErrNotList = errors.New("ce n'est pas une liste de chaînes")
	ErrLoad    = errors.New("liste illisible")
	ErrUnknown = errors.New("source inconnue")
)

// List est une liste de chaînes ajoutée sur ce PC (un abonnement « Xtream » en est une, à l'adresse « …/get.php »).
type List struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url,omitempty"`  // peut contenir un mot de passe
	File    bool   `json:"file,omitempty"` // importée d'un fichier : son texte est gardé ici
	Guide   string `json:"guide,omitempty"`
	Count   int    `json:"count"`
	Updated int64  `json:"updated"`
}

// Share est un dossier d'un disque réseau dont les vidéos vont sur l'accueil. Ref : « partage/dossier », vide : tout l'appareil.
type Share struct {
	ID      string   `json:"id"`
	Host    nas.Host `json:"host"`
	Ref     string   `json:"ref"`
	Title   string   `json:"title"`
	Count   int      `json:"count"`
	Scanned int64    `json:"scanned,omitempty"`
}

// Order est un changement fait sur ce PC, à appliquer sur les téléphones. At ne fait que monter.
type Order struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // list, share, open
	At      int64  `json:"at"`
	Removed bool   `json:"removed,omitempty"`
	Name    string `json:"name,omitempty"`
	URL     string `json:"url,omitempty"`
	File    bool   `json:"file,omitempty"`  // le texte de la liste se lit à /v1/sources/{id}/file
	Ref     string `json:"ref,omitempty"`   // liste : son identifiant sur le téléphone ; dossier : « partage/dossier »
	Guide   string `json:"guide,omitempty"` // liste
	Host    string `json:"host,omitempty"`  // dossier réseau
	Port    int    `json:"port,omitempty"`
	Device  string `json:"device,omitempty"` // nom de l'appareil
	User    string `json:"user,omitempty"`
	Pass    string `json:"pass,omitempty"`
	Domain  string `json:"domain,omitempty"`
	Source  string `json:"source,omitempty"` // ordre « open » : ARTE, PLEX, ARD, ZDF, PEERTUBE, ARCHIVE ou FREE (films libres)
	On      *bool  `json:"on,omitempty"`     // ordre « open » : ajoutée ou retirée
}

// PhoneList est une liste d'un téléphone. URL : seulement une adresse web. PC : l'identifiant de la liste, si elle vient d'ici.
type PhoneList struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url,omitempty"`
	Guide string `json:"guide,omitempty"`
	Count int    `json:"count,omitempty"`
	PC    string `json:"pc,omitempty"`
}

// PhoneRoot est un dossier réseau montré sur l'accueil d'un téléphone. Host : sa place dans la liste des appareils.
type PhoneRoot struct {
	Host  int    `json:"host"`
	Ref   string `json:"ref"`
	Title string `json:"title"`
}

// Phone est ce qu'un téléphone a dit de ses sources la dernière fois.
type Phone struct {
	Name  string      `json:"name"`
	Lists []PhoneList `json:"lists"`
	Roots []PhoneRoot `json:"roots"`
	Hosts []nas.Host  `json:"hosts"`
	Seen  int64       `json:"seen"` // dernier ordre de ce PC appliqué par lui
	Keys  []string    `json:"keys"` // identifiants de ses sources : une qui disparaît a été retirée chez lui
}

type data struct {
	Lists  []List           `json:"lists"`
	Shares []Share          `json:"shares"`
	Hosts  []nas.Host       `json:"hosts"` // appareils retenus ici, avec leur compte
	Orders map[string]Order `json:"orders"`
	Phones map[string]Phone `json:"phones"`
	Last   int64            `json:"last"`
	Open   []string         `json:"open"` // sources ouvertes ajoutées (internal/open), les mêmes que sur le téléphone
}

// Store garde les sources de ce PC.
type Store struct {
	// OnChange : quelque chose à montrer a changé. OnOrders : un ordre de plus pour les téléphones.
	OnChange, OnOrders func()
	// Channels et Library reçoivent ce que les sources d'ici donnent (chaînes et guides des programmes ; abonnements et
	// vidéos des disques).
	Channels func([]channels.Channel, []channels.Guide)
	Library  func(online.List)

	dir    string
	log    *slog.Logger
	client *http.Client
	mu     sync.Mutex
	d      data
	videos map[string][]nas.Video // inventaire de chaque dossier réseau
	busy   map[string]bool        // dossiers en cours d'inventaire
	rev    int64
}

const (
	maxList  = 64 << 20
	maxItems = 200
	agent    = "VLC/3.0.21 LibVLC/3.0.21"
	fileName = "mes-sources.json"
)

// Open lit les sources gardées dans dir.
func Open(dir string, log *slog.Logger) *Store {
	s := &Store{OnChange: func() {}, OnOrders: func() {}, Channels: func([]channels.Channel, []channels.Guide) {}, Library: func(online.List) {},
		dir: dir, log: log, client: &http.Client{Timeout: 2 * time.Minute}, videos: map[string][]nas.Video{}, busy: map[string]bool{}, rev: 1}
	if b, err := os.ReadFile(filepath.Join(dir, fileName)); err == nil {
		_ = json.Unmarshal(b, &s.d)
	}
	if s.d.Orders == nil {
		s.d.Orders = map[string]Order{}
	}
	if s.d.Phones == nil {
		s.d.Phones = map[string]Phone{}
	}
	for _, sh := range s.d.Shares {
		var v []nas.Video
		if b, err := os.ReadFile(s.inventory(sh.ID)); err == nil && json.Unmarshal(b, &v) == nil {
			s.videos[sh.ID] = v
		}
	}
	return s
}

// Start donne aux chaînes et aux films ce que les sources d'ici contiennent, puis refait l'inventaire des disques réseau.
func (s *Store) Start() {
	s.mu.Lock()
	s.give()
	ids := []string{}
	for _, sh := range s.d.Shares {
		ids = append(ids, sh.ID)
	}
	s.mu.Unlock()
	for _, id := range ids {
		go s.Scan(id)
	}
}

func (s *Store) inventory(id string) string { return filepath.Join(s.dir, "mes-listes", id+".json") }
func (s *Store) text(id string) string      { return filepath.Join(s.dir, "mes-listes", id+".m3u") }

// ListID : l'identifiant d'une liste en ligne, le même sur le téléphone.
func ListID(address string) string { return "l" + online.Hash("list|"+address) }

// ShareID : l'identifiant d'un dossier réseau, le même sur le téléphone.
func ShareID(host string, port int, ref string) string {
	if port == 445 || port < 0 {
		port = 0
	}
	return "s" + online.Hash("share|"+strings.ToLower(host)+"|"+strconv.Itoa(port)+"|"+strings.Trim(ref, "/"))
}

// HostID : l'identifiant d'un appareil du réseau.
func HostID(h nas.Host) string {
	port := h.Port
	if port == 445 || port < 0 {
		port = 0
	}
	return "h" + online.Hash(strings.ToLower(h.Host)+"|"+strconv.Itoa(port))
}

// save écrit tout. À appeler avec le verrou.
func (s *Store) save() error {
	b, err := json.Marshal(s.d)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "mes-listes"), 0o700); err != nil {
		return err
	}
	s.rev++
	return config.WriteFile(filepath.Join(s.dir, fileName), b)
}

// order ajoute (ou remplace) l'ordre d'une source. À appeler avec le verrou.
func (s *Store) order(o Order) {
	now := time.Now().UnixMilli()
	if now <= s.d.Last {
		now = s.d.Last + 1
	}
	s.d.Last, o.At = now, now
	s.d.Orders[o.ID] = o
	if len(s.d.Orders) > maxItems { // les plus anciens retraits partent d'abord
		var old []Order
		for _, x := range s.d.Orders {
			if x.Removed {
				old = append(old, x)
			}
		}
		sort.Slice(old, func(a, b int) bool { return old[a].At < old[b].At })
		for _, x := range old[:min(len(old), len(s.d.Orders)-maxItems)] {
			delete(s.d.Orders, x.ID)
		}
	}
}

// Orders rend les ordres, du plus ancien au plus récent.
func (s *Store) Orders() []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Order, 0, len(s.d.Orders))
	for _, o := range s.d.Orders {
		out = append(out, o)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].At < out[b].At })
	return out
}

// FileText rend le texte d'une liste importée d'un fichier sur ce PC.
func (s *Store) FileText(id string) ([]byte, error) {
	s.mu.Lock()
	ok := false
	for _, l := range s.d.Lists {
		ok = ok || l.ID == id && l.File
	}
	s.mu.Unlock()
	if !ok {
		return nil, ErrUnknown
	}
	return os.ReadFile(s.text(id))
}

// ---------------------------------------------------------------- listes de chaînes

func (s *Store) fetch(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrLoad
	}
	req.Header.Set("User-Agent", agent)
	res, err := s.client.Do(req)
	if err != nil {
		return nil, ErrLoad
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return nil, ErrLoad
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxList+1))
	if err != nil || len(b) > maxList {
		return nil, ErrLoad
	}
	return b, nil
}

// Web : une adresse web qu'on peut demander.
func Web(a string) bool {
	u, err := url.Parse(a)
	return err == nil && len(a) <= 4096 && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") &&
		!strings.ContainsFunc(a, func(r rune) bool { return r < ' ' || r == 0x7f })
}

// parse lit une liste ; celle d'un abonnement ne garde que le direct (ses films et séries ont leurs écrans).
func parse(text []byte, address string) ([]channels.Channel, error) {
	t := string(text)
	if !channels.IsList(t) {
		return nil, ErrNotList
	}
	all := channels.Parse(t)
	if _, ok := Account(address); ok {
		live := all[:0]
		for _, c := range all {
			if !strings.Contains(c.URL, "/movie/") && !strings.Contains(c.URL, "/series/") {
				live = append(live, c)
			}
		}
		all = live
	}
	if len(all) == 0 {
		return nil, ErrNotList
	}
	return all, nil
}

// AddURL importe une liste par son adresse ; la remet à jour si elle est déjà là.
func (s *Store) AddURL(ctx context.Context, address, name string) (List, error) {
	address = strings.TrimSpace(address)
	if !Web(address) {
		return List{}, ErrNotList
	}
	b, err := s.fetch(ctx, address)
	if err != nil {
		return List{}, err
	}
	list, err := parse(b, address)
	if err != nil {
		return List{}, err
	}
	return s.put(List{ID: ListID(address), URL: address, Name: name, Count: len(list)}, b)
}

// AddFile importe une liste à partir du texte d'un fichier choisi sur ce PC.
func (s *Store) AddFile(name string, text []byte) (List, error) {
	list, err := parse(text, "")
	if err != nil {
		return List{}, err
	}
	var r [9]byte
	_, _ = rand.Read(r[:])
	name = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(name, ".m3u"), ".m3u8"))
	if name == "" {
		name = "M3U"
	}
	return s.put(List{ID: "f" + online.Hash(string(r[:])), File: true, Name: name, Count: len(list)}, text)
}

func (s *Store) put(l List, text []byte) (List, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Join(s.dir, "mes-listes"), 0o700); err != nil {
		return List{}, err
	}
	if err := config.WriteFile(s.text(l.ID), text); err != nil {
		return List{}, err
	}
	l.Updated = time.Now().UnixMilli()
	rest := []List{}
	for _, x := range s.d.Lists {
		if x.ID == l.ID {
			l.Name, l.Guide = x.Name, x.Guide // remise à jour : le nom choisi reste
		} else {
			rest = append(rest, x)
		}
	}
	if l.Name == "" {
		l.Name = NameFor(l.URL)
	}
	s.d.Lists = append([]List{l}, rest...)
	s.order(Order{ID: l.ID, Kind: "list", Name: l.Name, URL: l.URL, File: l.File, Guide: l.Guide})
	if err := s.save(); err != nil {
		return List{}, err
	}
	s.give()
	s.changed(true)
	return l, nil
}

// Update relit une liste en ligne de ce PC.
func (s *Store) Update(ctx context.Context, id string) error {
	s.mu.Lock()
	var l *List
	for i := range s.d.Lists {
		if s.d.Lists[i].ID == id && !s.d.Lists[i].File {
			c := s.d.Lists[i]
			l = &c
		}
	}
	s.mu.Unlock()
	if l == nil {
		return ErrUnknown
	}
	_, err := s.AddURL(ctx, l.URL, l.Name)
	return err
}

// RefreshStale remet à jour les listes en ligne de plus d'un jour, comme le téléphone, sans rien dire si le réseau manque.
func (s *Store) RefreshStale(ctx context.Context) {
	s.mu.Lock()
	var old []List
	for _, l := range s.d.Lists {
		if !l.File && time.Since(time.UnixMilli(l.Updated)) > 24*time.Hour {
			old = append(old, l)
		}
	}
	s.mu.Unlock()
	for _, l := range old {
		if _, err := s.AddURL(ctx, l.URL, l.Name); err != nil {
			s.log.Info("liste non remise à jour", "liste", l.ID, "err", err)
		}
	}
}

// phoneList retrouve une liste d'un téléphone par son identifiant commun. À appeler avec le verrou.
func (s *Store) phoneList(id string) (PhoneList, bool) {
	for dev, p := range s.d.Phones {
		for _, l := range p.Lists {
			if key(dev, l) == id {
				return l, true
			}
		}
	}
	return PhoneList{}, false
}

// key : l'identifiant commun d'une liste de téléphone.
func key(device string, l PhoneList) string {
	switch {
	case l.PC != "":
		return l.PC
	case l.URL != "":
		return ListID(l.URL)
	}
	return "p" + online.Hash(device+"|"+l.ID)
}

// Rename change le nom d'une liste, d'ici ou d'un téléphone.
func (s *Store) Rename(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return ErrUnknown
	}
	return s.edit(id, func(l *List) { l.Name = name }, func(o *Order) { o.Name = name })
}

// SetGuide donne l'adresse du guide des programmes d'une liste (vide : aucune).
func (s *Store) SetGuide(id, address string) error {
	address = strings.TrimSpace(address)
	if address != "" && !Web(address) {
		return ErrUnknown
	}
	return s.edit(id, func(l *List) { l.Guide = address }, func(o *Order) { o.Guide = address })
}

func (s *Store) edit(id string, here func(*List), there func(*Order)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Lists {
		if l := &s.d.Lists[i]; l.ID == id {
			here(l)
			o := Order{ID: id, Kind: "list", Name: l.Name, URL: l.URL, File: l.File, Guide: l.Guide}
			s.order(o)
			return s.done(false)
		}
	}
	p, ok := s.phoneList(id)
	if !ok {
		return ErrUnknown
	}
	o := Order{ID: id, Kind: "list", Name: p.Name, URL: p.URL, Ref: p.ID, Guide: p.Guide}
	if old, ok := s.d.Orders[id]; ok && !old.Removed {
		o.Name, o.Guide = old.Name, old.Guide
	}
	there(&o)
	s.order(o)
	return s.done(false)
}

func (s *Store) done(channels bool) error {
	if err := s.save(); err != nil {
		return err
	}
	if channels {
		s.give()
	}
	s.changed(true)
	return nil
}

// Remove retire une liste ou un dossier réseau, d'ici ou d'un téléphone.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, l := range s.d.Lists {
		if l.ID == id {
			s.d.Lists = append(s.d.Lists[:i:i], s.d.Lists[i+1:]...)
			_ = os.Remove(s.text(id))
			s.order(Order{ID: id, Kind: "list", Removed: true, URL: l.URL})
			return s.done(true)
		}
	}
	for i, sh := range s.d.Shares {
		if sh.ID == id {
			s.d.Shares = append(s.d.Shares[:i:i], s.d.Shares[i+1:]...)
			delete(s.videos, id)
			_ = os.Remove(s.inventory(id))
			s.order(Order{ID: id, Kind: "share", Removed: true, Host: sh.Host.Host, Port: sh.Host.Port, Ref: sh.Ref})
			return s.done(true)
		}
	}
	if p, ok := s.phoneList(id); ok {
		s.order(Order{ID: id, Kind: "list", Removed: true, URL: p.URL, Ref: p.ID})
		return s.done(false)
	}
	if r, h, ok := s.phoneRoot(id); ok {
		s.order(Order{ID: id, Kind: "share", Removed: true, Host: h.Host, Port: h.Port, Ref: r.Ref})
		return s.done(false)
	}
	return ErrUnknown
}

// changed prévient la fenêtre, et les téléphones s'il y a un nouvel ordre. À appeler avec le verrou.
func (s *Store) changed(orders bool) {
	go s.OnChange()
	if orders {
		go s.OnOrders()
	}
}

// give envoie aux chaînes et aux films ce que les sources d'ici contiennent. À appeler avec le verrou.
func (s *Store) give() {
	var all []channels.Channel
	var guides []channels.Guide
	lib := online.List{Hash: strconv.FormatInt(s.rev, 36)}
	for _, l := range s.d.Lists {
		b, err := os.ReadFile(s.text(l.ID))
		if err != nil {
			continue
		}
		if c, err := parse(b, l.URL); err == nil {
			all = append(all, c...)
			guides = append(guides, Guides(l, string(b[:min(len(b), 64<<10)]))...)
		}
		if a, ok := Account(l.URL); ok {
			lib.Accounts = append(lib.Accounts, a)
		}
	}
	at := map[string]int{}
	for _, sh := range s.d.Shares {
		h := sh.Host
		k := HostID(h)
		if _, ok := at[k]; !ok {
			at[k] = len(lib.Hosts)
			lib.Hosts = append(lib.Hosts, h)
		}
		for _, v := range s.videos[sh.ID] {
			if len(lib.Files) < 30000 {
				lib.Files = append(lib.Files, online.File{Key: "smb:" + h.Address() + "/" + v.Path, Host: at[k], Path: v.Path, Size: v.Size, Modified: v.Modified})
			}
		}
	}
	ch, li := s.Channels, s.Library
	go func() {
		ch(all, guides)
		li(lib)
	}()
}

// Guides : les guides des programmes d'une liste, comme IptvStore.guideUrls du téléphone : celui indiqué par
// l'utilisateur, celui d'un abonnement « Xtream », ceux écrits en tête de la liste. Une liste qui en déclare beaucoup
// (Free-TV : un par pays) : seulement celui du pays de la chaîne.
func Guides(l List, head string) []channels.Guide {
	var out []channels.Guide
	if Web(l.Guide) {
		out = append(out, channels.Guide{URL: l.Guide})
	}
	if g := XtreamGuide(l.URL); g != "" {
		out = append(out, channels.Guide{URL: g})
	}
	declared := channels.GuideURLs(head)
	for _, u := range declared {
		if Web(u) {
			out = append(out, channels.Guide{URL: u, ByCountry: len(declared) > 3})
		}
	}
	return out
}

// XtreamGuide : le guide d'un abonnement « Xtream », toujours à « …/xmltv.php?username=…&password=… ».
func XtreamGuide(address string) string {
	u, err := url.Parse(address)
	if err != nil || !strings.HasSuffix(u.Path, "/get.php") {
		return ""
	}
	q := map[string]string{}
	for _, kv := range strings.Split(u.RawQuery, "&") {
		k, v, _ := strings.Cut(kv, "=")
		if _, ok := q[k]; !ok {
			q[k] = v
		}
	}
	user, ok1 := q["username"]
	pass, ok2 := q["password"]
	if !ok1 || !ok2 {
		return ""
	}
	return address[:strings.Index(address, "get.php")] + "xmltv.php?username=" + user + "&password=" + pass
}

// Account : l'abonnement « Xtream » d'une adresse « …/get.php?username=…&password=… ».
func Account(address string) (online.Account, bool) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || !(strings.HasSuffix(u.Path, "/get.php") || strings.HasSuffix(u.Path, "/player_api.php")) {
		return online.Account{}, false
	}
	q := u.Query()
	if q.Get("username") == "" || !q.Has("password") {
		return online.Account{}, false
	}
	base := address[:strings.Index(address, u.Path)] + u.Path[:strings.LastIndex(u.Path, "/")+1]
	return online.Account{Base: base, User: q.Get("username"), Pass: q.Get("password")}, true
}

// XtreamURL : l'adresse de la liste d'un abonnement, faite du serveur et des identifiants.
func XtreamURL(server, user, pass string) (string, bool) {
	server = strings.TrimSpace(server)
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || strings.TrimSpace(user) == "" {
		return "", false
	}
	base := u.Scheme + "://" + u.Host + "/"
	a := base + "get.php?" + url.Values{"username": {strings.TrimSpace(user)}, "password": {pass}, "type": {"m3u_plus"}, "output": {"ts"}}.Encode()
	return a, Web(a)
}

// NameFor donne un nom à une liste d'après son adresse, comme le téléphone (Iptv.nameFor).
func NameFor(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return "M3U"
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	var parts []string
	for _, p := range strings.Split(u.Path, "/") {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, p)
		}
	}
	file := ""
	if len(parts) > 0 {
		file = parts[len(parts)-1]
		if i := strings.LastIndex(file, "."); i > 0 {
			file = file[:i]
		}
	}
	owner := ""
	switch {
	case host == "raw.githubusercontent.com" || host == "github.com":
		if len(parts) > 0 {
			owner = parts[0]
		}
	case len(parts) > 0 && parts[0] == "tivicast-chaines":
		owner = "Tivicast"
	case strings.HasSuffix(host, ".github.io"):
		owner = strings.TrimSuffix(host, ".github.io")
	default:
		h := strings.Split(host, ".")
		owner = host
		if len(h) >= 2 {
			owner = h[len(h)-2]
		}
	}
	detail := file
	switch strings.ToLower(file) {
	case "", "playlist", "index", "list", "channels", "tv", "get", "iptv":
		detail = ""
	}
	if len(parts) >= 2 && (parts[len(parts)-2] == "countries" || parts[len(parts)-2] == "languages") {
		detail = strings.ToUpper(file) // la fenêtre écrit le pays ou la langue dans la langue choisie
	}
	out := []string{}
	for _, p := range []string{owner, detail} {
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return host
	}
	return strings.Join(out, " · ")
}

// FreeURL : la liste de chaînes gratuites du pays (celle que le téléphone propose), sinon de la langue.
func FreeURL(country, lang3 string) string {
	const base = "https://guillaumerollando.github.io/tivicast-chaines"
	cc := strings.ToLower(country)
	if cc == "gb" {
		cc = "uk"
	}
	if len(cc) == 2 {
		return base + "/countries/" + cc + ".m3u"
	}
	if len(lang3) != 3 {
		lang3 = "eng"
	}
	return base + "/languages/" + lang3 + ".m3u"
}

// HasFree : la liste gratuite est déjà là, ici ou sur un téléphone (ou celle d'iptv-org qu'on proposait avant).
func (s *Store) HasFree(free string) bool {
	old := strings.Replace(free, "guillaumerollando.github.io/tivicast-chaines", "iptv-org.github.io/iptv", 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.d.Lists {
		if l.URL == free || l.URL == old {
			return true
		}
	}
	for _, p := range s.d.Phones {
		for _, l := range p.Lists {
			if l.URL == free || l.URL == old {
				return true
			}
		}
	}
	return false
}
