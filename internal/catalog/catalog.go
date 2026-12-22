// Package catalog : la liste des vidéos partagées. Elle est gardée sur le disque, tenue à jour par la surveillance du
// système, et chaque changement porte un numéro pour que l'appli ne relise que ce qui a bougé.
package catalog

import (
	"crypto/sha256"
	"errors"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
)

// Subtitle est un fichier de sous-titres posé à côté d'une vidéo.
type Subtitle struct {
	Path string `json:"path"`
	Lang string `json:"lang,omitempty"`
}

// Item est une vidéo. Path part du dossier partagé, avec des « / » sur tous les systèmes.
type Item struct {
	ID        string     `json:"id"`
	Folder    string     `json:"folder"`
	Path      string     `json:"path"`
	Kind      string     `json:"kind"`
	Mime      string     `json:"mime"`
	Size      int64      `json:"size"`
	Modified  int64      `json:"modified"`
	Subtitles []Subtitle `json:"subtitles,omitempty"`
	Seq       int64      `json:"seq"`
}

func (a *Item) same(b *Item) bool {
	if a.Size != b.Size || a.Modified != b.Modified || a.Mime != b.Mime || len(a.Subtitles) != len(b.Subtitles) {
		return false
	}
	for i := range a.Subtitles {
		if a.Subtitles[i] != b.Subtitles[i] {
			return false
		}
	}
	return true
}

// FolderInfo est un dossier partagé, tel que l'appli le voit (sans son chemin complet sur le PC).
type FolderInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Scanning  bool   `json:"scanning"`
	Code      string `json:"code,omitempty"`
	Writable  bool   `json:"writable"`
	Items     int    `json:"items"`
}

// Page est la réponse de GET /v1/catalog.
type Page struct {
	Epoch   string       `json:"epoch"`
	Seq     int64        `json:"seq"`
	Full    bool         `json:"full"`
	Folders []FolderInfo `json:"folders"`
	Items   []Item       `json:"items"`
	Removed []string     `json:"removed"`
}

const (
	maxGone = 5000
	// Marge ajoutée au numéro à chaque démarrage : même après une coupure de courant, un numéro déjà donné à un
	// téléphone ne resservira pas.
	seqJump   = 1 << 20
	saveDelay = 3 * time.Second
)

type saved struct {
	Version int              `json:"version"`
	Epoch   string           `json:"epoch"`
	Seq     int64            `json:"seq"`
	Oldest  int64            `json:"oldest"`
	Items   []*Item          `json:"items"`
	Gone    map[string]int64 `json:"gone"`
}

// Catalog est le catalogue de tous les dossiers partagés.
type Catalog struct {
	Hub *events.Hub
	// OnChange est appelé (sans attendre) quand ce que montre la fenêtre a changé.
	OnChange func()

	file string
	log  *slog.Logger

	mu      sync.Mutex
	epoch   string
	oldest  int64 // en dessous, les disparitions ne sont plus connues : il faut tout relire
	items   map[string]*Item
	byPath  map[string]map[string]*Item // dossier → chemin → vidéo
	gone    map[string]int64
	folders map[string]*folder
	order   []string
	timer   *time.Timer
	closed  bool
	moves   int64 // déplacements annoncés par Move : une lecture commencée avant est refaite
}

// Open relit le catalogue gardé dans dir. Les dossiers sont ajoutés ensuite avec AddFolder.
func Open(dir string, log *slog.Logger) *Catalog {
	c := &Catalog{
		file: filepath.Join(dir, "catalog.json"), log: log, OnChange: func() {},
		items: map[string]*Item{}, byPath: map[string]map[string]*Item{}, gone: map[string]int64{}, folders: map[string]*folder{},
	}
	var s saved
	if b, err := os.ReadFile(c.file); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			log.Warn("catalogue illisible, il sera refait", "err", err)
			s = saved{}
		}
	}
	if s.Version != 1 || s.Epoch == "" {
		s = saved{Epoch: config.RandomID(9)}
	}
	c.epoch, c.oldest = s.Epoch, s.Oldest
	for _, it := range s.Items {
		c.put(it)
	}
	if s.Gone != nil {
		c.gone = s.Gone
	}
	c.Hub = events.NewHub(s.Seq + seqJump)
	return c
}

func (c *Catalog) put(it *Item) {
	c.items[it.ID] = it
	m := c.byPath[it.Folder]
	if m == nil {
		m = map[string]*Item{}
		c.byPath[it.Folder] = m
	}
	m[it.Path] = it
}

// Epoch change si le catalogue est refait de zéro : l'appli doit alors tout relire.
func (c *Catalog) Epoch() string { return c.epoch }

// FolderID est stable : partager à nouveau le même dossier redonne les mêmes identifiants, donc la reprise de lecture.
func FolderID(pcID, dir string) string { return hash("dossier", pcID, dir)[:12] }

func hash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// newID : tiré du dossier et du chemin, donc retrouvé même si le catalogue est perdu.
func (c *Catalog) newID(folder, rel string) string {
	for n := 0; ; n++ {
		id := hash("video", folder, rel, strconv.Itoa(n))[:22]
		if _, used := c.items[id]; !used {
			return id
		}
	}
}

// Since rend ce qui a changé après le numéro since, ou tout si ce n'est pas possible.
func (c *Catalog) Since(epoch string, since int64) Page {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := Page{Epoch: c.epoch, Seq: c.Hub.Seq(), Folders: c.infos(), Items: []Item{}, Removed: []string{}}
	p.Full = epoch != c.epoch || since < c.oldest || since <= 0 || since > p.Seq
	for _, it := range c.items {
		if c.folders[it.Folder] != nil && (p.Full || it.Seq > since) {
			p.Items = append(p.Items, *it)
		}
	}
	if !p.Full {
		for id, seq := range c.gone {
			if seq > since {
				p.Removed = append(p.Removed, id)
			}
		}
	}
	sort.Slice(p.Items, func(i, j int) bool {
		a, b := &p.Items[i], &p.Items[j]
		if a.Folder != b.Folder {
			return a.Folder < b.Folder
		}
		return a.Path < b.Path
	})
	return p
}

// Folders décrit les dossiers partagés.
func (c *Catalog) Folders() []FolderInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.infos()
}

func (c *Catalog) infos() []FolderInfo {
	out := []FolderInfo{}
	for _, id := range c.order {
		f := c.folders[id]
		i := FolderInfo{ID: id, Name: f.name, Available: f.fault == nil, Scanning: f.scanning, Items: len(c.byPath[id])}
		if f.fault != nil {
			i.Code = f.fault.Code
		}
		out = append(out, i)
	}
	return out
}

// Find rend une vidéo et le dossier du PC où elle se trouve.
func (c *Catalog) Find(id string) (Item, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it := c.items[id]
	if it == nil || c.folders[it.Folder] == nil {
		return Item{}, "", apierr.FileNotFound
	}
	f := c.folders[it.Folder]
	if f.fault != nil {
		return Item{}, "", f.fault
	}
	return *it, f.root, nil
}

// Has dit si une vidéo est toujours dans le catalogue, même si son disque est débranché.
func (c *Catalog) Has(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items[id] != nil
}

// Alone dit si une vidéo est la seule de son sous-dossier.
func (c *Catalog) Alone(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	it := c.items[id]
	if it == nil {
		return false
	}
	dir := dirOf(it.Path)
	for p, o := range c.byPath[it.Folder] {
		if o != it && dirOf(p) == dir {
			return false
		}
	}
	return true
}

// AddFolder partage un dossier et commence à le lire, sans attendre la fin.
func (c *Catalog) AddFolder(id, name, root string, announce bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.folders[id] != nil || c.closed {
		return
	}
	f := newFolder(c, id, name, root)
	c.folders[id] = f
	c.order = append(c.order, id)
	if announce {
		c.Hub.Publish(events.Event{Type: events.FolderAdded, Folder: id})
	}
	go f.run()
	c.saveLater()
}

// RemoveFolder arrête de partager un dossier. Rien n'est touché sur le disque.
func (c *Catalog) RemoveFolder(id string) {
	c.mu.Lock()
	f := c.folders[id]
	if f != nil {
		delete(c.folders, id)
		for i, o := range c.order {
			if o == id {
				c.order = append(c.order[:i:i], c.order[i+1:]...)
				break
			}
		}
		seq := c.Hub.Publish(events.Event{Type: events.FolderRemoved, Folder: id})
		for _, it := range c.byPath[id] {
			delete(c.items, it.ID)
			c.gone[it.ID] = seq
		}
		delete(c.byPath, id)
		c.trimGone()
		c.saveLater()
	}
	c.mu.Unlock()
	if f != nil {
		f.stop()
	}
}

// Verify relit les dossiers si la dernière vérification date de plus de age : la surveillance du système peut manquer
// des changements (disque réseau, très gros dossiers). Appelé quand l'appli ou la fenêtre s'ouvre.
func (c *Catalog) Verify(age time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range c.folders {
		if f.fault != nil || time.Since(f.verified) > age {
			f.wake()
		}
	}
}

// Close écrit le catalogue et arrête la surveillance des dossiers.
func (c *Catalog) Close() {
	c.mu.Lock()
	c.closed = true
	fs := make([]*folder, 0, len(c.folders))
	for _, f := range c.folders {
		fs = append(fs, f)
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	c.save()
	c.mu.Unlock()
	for _, f := range fs {
		f.stop()
	}
}

func (c *Catalog) saveLater() {
	if c.timer == nil && !c.closed {
		c.timer = time.AfterFunc(saveDelay, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.timer = nil
			if !c.closed {
				c.save()
			}
		})
	}
	go c.OnChange()
}

func (c *Catalog) save() {
	s := saved{Version: 1, Epoch: c.epoch, Seq: c.Hub.Seq(), Oldest: c.oldest, Gone: c.gone, Items: make([]*Item, 0, len(c.items))}
	for _, it := range c.items {
		if c.folders[it.Folder] != nil {
			s.Items = append(s.Items, it)
		}
	}
	b, err := json.Marshal(s)
	if err == nil {
		err = config.WriteFile(c.file, b)
	}
	if err != nil {
		c.log.Error("catalogue non enregistré", "err", err)
	}
}

// ErrTaken : une autre vidéo est déjà connue à ce chemin.
var ErrTaken = errors.New("chemin déjà pris par une autre vidéo")

// Move note qu'une vidéo a été déplacée ou renommée par Tivicast lui-même (règles de rangement) : elle garde son
// identifiant, donc sa reprise, sa coche « vu » et sa fiche, même si elle change de dossier partagé. À appeler juste après
// le déplacement sur le disque ; une lecture du dossier commencée avant est jetée et refaite.
func (c *Catalog) Move(id, folder, rel string, subs []Subtitle) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	it := c.items[id]
	if it == nil || c.folders[folder] == nil {
		return apierr.FileNotFound
	}
	if o := c.byPath[folder][rel]; o != nil && o != it {
		return ErrTaken
	}
	c.moves++
	delete(c.byPath[it.Folder], it.Path)
	it.Folder, it.Path, it.Subtitles = folder, rel, subs
	c.put(it)
	it.Seq = c.Hub.Publish(events.Event{Type: events.CatalogChanged, Folder: folder})
	c.saveLater()
	return nil
}

// Moves rend le nombre de déplacements annoncés, à donner à une lecture qui commence.
func (c *Catalog) Moves() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.moves
}

// apply compare ce qui vient d'être lu à ce qu'on savait, et publie un seul événement s'il y a une différence.
func (c *Catalog) apply(f *folder, r *result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.folders[f.id] != f {
		return
	}
	if r.moves != c.moves { // Tivicast a déplacé une vidéo pendant la lecture : ce qu'elle a vu est peut-être d'avant
		f.wake()
		return
	}
	known := c.byPath[f.id]
	var gone []*Item
	for p, it := range known {
		if r.found[p] == nil && r.covers(p) {
			gone = append(gone, it)
		}
	}
	var fresh, changed []*Item
	for p, it := range r.found {
		if old := known[p]; old == nil {
			fresh = append(fresh, it)
		} else if !old.same(it) {
			it.ID = old.ID
			changed = append(changed, it)
		}
	}
	if len(gone)+len(fresh)+len(changed) == 0 {
		return
	}
	for _, it := range gone {
		delete(c.items, it.ID)
		delete(known, it.Path)
	}
	// Même taille, même date, même type : c'est le même film, renommé ou déplacé. Il garde son identifiant, donc sa
	// reprise de lecture.
	type print struct {
		size, date int64
		mime       string
	}
	moved := map[print][]*Item{}
	twins := map[print]int{}
	for _, it := range gone {
		k := print{it.Size, it.Modified, it.Mime}
		moved[k] = append(moved[k], it)
	}
	for _, it := range fresh {
		twins[print{it.Size, it.Modified, it.Mime}]++
	}
	kept := map[string]bool{}
	for _, it := range fresh {
		k := print{it.Size, it.Modified, it.Mime}
		if m := moved[k]; len(m) == 1 && twins[k] == 1 && it.Size > 0 {
			it.ID = m[0].ID
			kept[it.ID] = true
			c.put(it)
		}
	}
	for _, it := range fresh {
		if it.ID == "" {
			it.ID = c.newID(f.id, it.Path)
			c.put(it)
		}
	}
	for _, it := range changed {
		c.put(it)
	}
	seq := c.Hub.Publish(events.Event{Type: events.CatalogChanged, Folder: f.id})
	for _, it := range append(fresh, changed...) {
		it.Seq = seq
		delete(c.gone, it.ID)
	}
	for _, it := range gone {
		if !kept[it.ID] && c.items[it.ID] == nil {
			c.gone[it.ID] = seq
		}
	}
	c.trimGone()
	c.log.Info("catalogue à jour", "dossier", f.id, "nouveaux", len(fresh), "modifiés", len(changed), "disparus", len(gone))
	c.saveLater()
}

func (c *Catalog) trimGone() {
	if len(c.gone) <= maxGone {
		return
	}
	seqs := make([]int64, 0, len(c.gone))
	for _, s := range c.gone {
		seqs = append(seqs, s)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	c.oldest = seqs[len(seqs)-maxGone/2]
	for id, s := range c.gone {
		if s <= c.oldest {
			delete(c.gone, id)
		}
	}
}

// setState note si le dossier est lisible et si une lecture est en cours.
func (c *Catalog) setState(f *folder, fault *apierr.Error, scanning bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.folders[f.id] != f {
		return
	}
	before, wasScanning := f.fault, f.scanning
	f.fault, f.scanning = fault, scanning
	if !scanning {
		f.verified = time.Now()
	}
	switch {
	case before == nil && fault != nil:
		c.Hub.Publish(events.Event{Type: events.FolderUnavailable, Folder: f.id, Code: fault.Code})
	case before != nil && fault == nil:
		c.Hub.Publish(events.Event{Type: events.FolderAvailable, Folder: f.id})
	case wasScanning && !scanning && f.first:
		// Première lecture finie, même si rien n'a été trouvé : l'appli arrête son indicateur.
		c.Hub.Publish(events.Event{Type: events.CatalogChanged, Folder: f.id})
	}
	if !scanning {
		f.first = false
	}
	if before != fault || wasScanning != scanning {
		go c.OnChange()
	}
}

func dirOf(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}
