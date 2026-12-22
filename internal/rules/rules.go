// Package rules : les règles de rangement des dossiers partagés de ce PC (onglet Dossiers). Aucune n'est active au départ :
// l'utilisateur en choisit une pour un dossier, puis elle s'applique toute seule. Tivicast ne supprime jamais rien,
// n'écrase jamais un fichier, attend la fin d'une lecture, emmène les sous-titres et les affiches avec la vidéo, et garde
// la vidéo dans le catalogue (même identifiant : reprise, coche « vu » et fiche conservées). Chaque déplacement est noté
// dans un journal et peut être annulé.
//
// Seulement pour les disques de ce PC : ni disque réseau, ni téléphone.
package rules

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// Erreurs montrées par la fenêtre (errors.<code> dans internal/lang).
var (
	ErrRemote = &apierr.Error{Status: http.StatusConflict, Code: "regle_disque_reseau", Message: "Les règles de rangement ne s'appliquent qu'aux disques de ce PC."}
	ErrBusy   = &apierr.Error{Status: http.StatusConflict, Code: "fichier_en_lecture", Message: "Une vidéo concernée est en cours de lecture."}
	ErrUndo   = &apierr.Error{Status: http.StatusConflict, Code: "annulation_impossible", Message: "Ce rangement ne peut plus être annulé."}
	// ErrOutside : la destination choisie n'est dans aucun dossier partagé de ce PC (la vidéo sortirait de Tivicast et
	// perdrait sa reprise et sa coche « vu »).
	ErrOutside = &apierr.Error{Status: http.StatusBadRequest, Code: "regle_hors_dossiers", Message: "Choisis un dossier qui se trouve dans un de tes dossiers partagés."}
	// ErrSame : la destination choisie est le dossier lui-même.
	ErrSame    = &apierr.Error{Status: http.StatusBadRequest, Code: "regle_meme_dossier", Message: "Choisis un autre dossier que celui-ci."}
	ErrBadRule = apierr.BadRequest
)

// Formats de nom proposés.
const (
	Spaces = "spaces" // « Titre (Année).mkv », « Série - S01E02 - Titre de l'épisode.mkv »
	Dots   = "dots"   // « Titre.Année.mkv »
	Snake  = "snake"  // « titre_annee.mkv »
	Kebab  = "kebab"  // « titre-annee.mkv »
)

// Formats est la liste des formats, dans l'ordre montré.
var Formats = []string{Spaces, Dots, Snake, Kebab}

// Rules : les règles d'un dossier partagé. Rien n'est actif tant que l'utilisateur ne l'a pas choisi.
type Rules struct {
	Seen    *Seen   `json:"seen,omitempty"`
	Rename  *Rename `json:"rename,omitempty"`
	Series  bool    `json:"series,omitempty"`  // « Série/Saison 1/… »
	Doubles bool    `json:"doubles,omitempty"` // signaler les doublons, sans jamais rien supprimer
}

// Seen : ranger les vidéos vues dans Dir, un sous-dossier du dossier partagé Folder (vide : le même).
//
// La fenêtre envoie Path, le dossier choisi avec le sélecteur du système ; il est gardé sous la forme Folder + Dir (le
// dossier partagé qui le contient, et le chemin dedans), et rendu en Path par View. Folder + Dir seuls restent acceptés
// (règles enregistrées avant le sélecteur).
type Seen struct {
	Path   string `json:"path,omitempty"`
	Folder string `json:"folder,omitempty"`
	Dir    string `json:"dir,omitempty"`
	Season bool   `json:"season,omitempty"` // séries : seulement quand toute la saison est vue
}

// Rename : renommer d'après le film reconnu.
type Rename struct {
	Format string `json:"format"`
}

func (r Rules) active() bool { return r.Seen != nil || r.Rename != nil || r.Series || r.Doubles }
func (r Rules) moves() bool  { return r.Seen != nil || r.Rename != nil || r.Series }

// Folder est un dossier partagé de ce PC.
type Folder struct {
	ID, Name, Root string
}

// Env relie les règles au reste du programme. Tout est donné par control ; les tests en font un faux.
type Env struct {
	Dir     string // dossier des données : rangement.json
	Log     *slog.Logger
	Folders func() []Folder
	Items   func() []catalog.Item
	// Move dit au catalogue qu'une vidéo a changé de place : elle garde son identifiant.
	Move func(id, folder, rel string, subs []catalog.Subtitle) error
	// Seen dit si une vidéo est vue, et depuis quand on n'en a plus de nouvelles.
	Seen func(id string) (done bool, at time.Time)
	// Title : le film ou la série reconnus pour ce nom ; fixed : choisi par l'utilisateur.
	Title func(g titles.Guess) (m titles.Meta, fixed, ok bool)
	// Episode rend le titre d'un épisode (TMDB, gardé sur le disque).
	Episode func(ctx context.Context, show, season, episode int) (string, error)
	// Alias garde la fiche d'une vidéo renommée.
	Alias func(fromKey, toKey string)
	// Busy : vidéo en cours de lecture ou de partage (télé, téléphone).
	Busy func(id string, paths []string) bool
	// Text : une phrase dans la langue choisie (« Saison {0} »).
	Text  func(key string, values ...string) string
	Touch func()
	// Changed : comme Engine.Changed, pour se réveiller quand quelque chose bouge.
	Changed func() (int64, <-chan struct{})
}

// isRemote : Remote, remplacé dans les tests.
var isRemote = Remote

// Quiet : délai après les dernières nouvelles d'une lecture avant de ranger la vidéo (le générique peut encore défiler).
var Quiet = time.Minute

const (
	maxActions = 100
	retryAfter = 30 * time.Minute
	minPass    = 3 * time.Second
)

// Pair : un fichier déplacé, chemins relatifs à leur dossier partagé.
type Pair struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Move : une vidéo déplacée avec ses fichiers compagnons. Files[0] est la vidéo.
type Move struct {
	Video      string   `json:"video"`
	Title      string   `json:"title"`
	FromFolder string   `json:"fromFolder"`
	ToFolder   string   `json:"toFolder"`
	Files      []Pair   `json:"files"`
	Kinds      []string `json:"kinds"`              // règles appliquées : seen, rename, series
	Numbered   bool     `json:"numbered,omitempty"` // la place était prise : « (2) » ajouté
}

// Skip : un fichier laissé tel quel, et pourquoi (code traduit par la fenêtre).
type Skip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Action : une ligne du journal (« Dernières actions »).
type Action struct {
	ID      string `json:"id"`
	At      int64  `json:"at"`
	Rule    string `json:"rule"` // seen, rename, series, mixed, undo
	Folder  string `json:"folder"`
	Moves   []Move `json:"moves"`
	Skipped []Skip `json:"skipped,omitempty"`
	Undone  int64  `json:"undone,omitempty"`
}

type saved struct {
	Version int              `json:"version"`
	Folders map[string]Rules `json:"folders"`
	// Pinned : « vidéo|règle » remis en place à la main (Annuler) : cette règle n'y touche plus, sauf si l'utilisateur la
	// réactive.
	Pinned  map[string]int64 `json:"pinned,omitempty"`
	Actions []Action         `json:"actions"`
}

// Service applique les règles, en fond.
type Service struct {
	env  Env
	file string
	kick chan struct{}
	quit chan struct{}
	done chan struct{}
	once sync.Once

	work sync.Mutex // une seule passe ou annulation à la fois

	mu      sync.Mutex
	data    saved
	failed  map[string]time.Time // vidéo → prochain essai
	waiting map[string]bool      // vidéos qui attendent la fin d'une lecture
}

// New relit les règles gardées dans env.Dir. Run les applique.
func New(env Env) *Service {
	s := &Service{env: env, file: filepath.Join(env.Dir, "rangement.json"), kick: make(chan struct{}, 1), quit: make(chan struct{}), done: make(chan struct{}),
		failed: map[string]time.Time{}, waiting: map[string]bool{}}
	if s.env.Log == nil {
		s.env.Log = slog.New(slog.DiscardHandler)
	}
	if b, err := os.ReadFile(s.file); err == nil {
		if json.Unmarshal(b, &s.data) != nil {
			s.env.Log.Warn("règles de rangement illisibles, mises de côté")
			_ = os.Rename(s.file, s.file+".illisible")
			s.data = saved{}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.env.Log.Warn("règles de rangement non lues", "err", err)
	}
	// Version 1 : même forme (règles par dossier partagé, destination des vus en Folder + Dir) ; rien à convertir.
	s.data.Version = 2
	if s.data.Folders == nil {
		s.data.Folders = map[string]Rules{}
	}
	if s.data.Pinned == nil {
		s.data.Pinned = map[string]int64{}
	}
	return s
}

// Run applique les règles jusqu'à Close : au départ, quand quelque chose change, et chaque minute.
func (s *Service) Run() {
	defer close(s.done)
	last := time.Time{}
	for {
		if wait := minPass - time.Since(last); wait > 0 {
			select {
			case <-s.quit:
				return
			case <-time.After(wait):
			}
		}
		last = time.Now()
		s.Pass(context.Background())
		var changed <-chan struct{}
		if s.env.Changed != nil {
			_, changed = s.env.Changed()
		}
		select {
		case <-s.quit:
			return
		case <-s.kick:
		case <-changed:
		case <-time.After(time.Minute):
		}
	}
}

// Close arrête Run.
func (s *Service) Close() {
	s.once.Do(func() { close(s.quit) })
	select {
	case <-s.done:
	case <-time.After(10 * time.Second): // une copie vers un autre disque peut être longue : elle finira seule
	}
}

// Kick demande une passe tout de suite.
func (s *Service) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) save() {
	b, err := json.Marshal(s.data)
	if err == nil {
		err = config.WriteFile(s.file, b)
	}
	if err != nil {
		s.env.Log.Error("règles de rangement non enregistrées", "err", err)
	}
}

// local rend les dossiers partagés sur les disques de ce PC, et la raison de ceux qui n'en sont pas.
func (s *Service) local() (map[string]Folder, map[string]bool) {
	ok, remote := map[string]Folder{}, map[string]bool{}
	for _, f := range s.env.Folders() {
		if isRemote(f.Root) {
			remote[f.ID] = true
		} else {
			ok[f.ID] = f
		}
	}
	return ok, remote
}

// Set change les règles d'un dossier. Des règles vides les retirent toutes.
func (s *Service) Set(folder string, r Rules) error {
	local, remote := s.local()
	if remote[folder] {
		return ErrRemote
	}
	if _, ok := local[folder]; !ok {
		return apierr.FolderNotFound
	}
	if err := s.check(&r, folder, local); err != nil {
		return err
	}
	items := s.env.Items()
	s.mu.Lock()
	old := s.data.Folders[folder]
	// Une règle activée (ou un autre format choisi) est une nouvelle décision : elle vaut aussi pour les vidéos remises en
	// place à la main avant.
	fresh := map[string]bool{"seen": old.Seen == nil && r.Seen != nil, "series": !old.Series && r.Series,
		"rename": r.Rename != nil && (old.Rename == nil || old.Rename.Format != r.Rename.Format)}
	for _, it := range items {
		if it.Folder == folder {
			for k, on := range fresh {
				if on {
					delete(s.data.Pinned, it.ID+"|"+k)
				}
			}
		}
	}
	if r.active() {
		s.data.Folders[folder] = r
	} else {
		delete(s.data.Folders, folder)
	}
	s.save()
	s.mu.Unlock()
	s.env.Log.Info("règles de rangement changées", "dossier", folder)
	s.Kick()
	if s.env.Touch != nil {
		s.env.Touch()
	}
	return nil
}

// check vérifie des règles reçues de la fenêtre et les met au propre.
func (s *Service) check(r *Rules, folder string, local map[string]Folder) error {
	if r.Rename != nil && !contains(Formats, r.Rename.Format) {
		return ErrBadRule
	}
	if r.Seen != nil {
		c := *r.Seen // jamais la règle gardée elle-même
		r.Seen = &c
		if c.Path != "" {
			to, dir, err := resolve(c.Path, folder, local)
			if err != nil {
				return err
			}
			r.Seen.Path, r.Seen.Folder, r.Seen.Dir = "", to, dir
			if to == folder {
				r.Seen.Folder = ""
			}
			return nil
		}
		if r.Seen.Folder == "" || r.Seen.Folder == folder {
			r.Seen.Folder = ""
		} else if _, ok := local[r.Seen.Folder]; !ok {
			return ErrBadRule
		}
		if r.Seen.Folder != "" && strings.Trim(r.Seen.Dir, "/ ") == "" {
			r.Seen.Dir = "" // la racine d'un autre dossier partagé
			return nil
		}
		d, ok := cleanDir(r.Seen.Dir)
		if !ok {
			return ErrBadRule
		}
		r.Seen.Dir = d
	}
	return nil
}

// resolve : le dossier partagé de ce PC qui contient le dossier choisi p (le plus profond si l'un est dans l'autre), et le
// chemin de p dedans. Le dossier choisi existe déjà : son nom est gardé tel quel.
func resolve(p, folder string, local map[string]Folder) (string, string, error) {
	if !filepath.IsAbs(p) {
		return "", "", ErrBadRule
	}
	p = filepath.Clean(p)
	if i, err := os.Stat(p); err != nil || !i.IsDir() {
		return "", "", apierr.FolderNotFound
	}
	best, rel := "", ""
	for id, f := range local {
		r, err := filepath.Rel(filepath.Clean(f.Root), p)
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			continue
		}
		if best == "" || len(f.Root) > len(local[best].Root) || len(f.Root) == len(local[best].Root) && id == folder {
			best, rel = id, r
		}
	}
	if best == "" {
		return "", "", ErrOutside
	}
	rel = filepath.ToSlash(rel)
	if rel == "." {
		if best == folder {
			return "", "", ErrSame
		}
		return best, "", nil
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return "", "", ErrBadRule // dossier caché : le catalogue ne le lit pas, les vidéos y disparaîtraient
		}
	}
	return best, rel, nil
}

// withPath : les règles d'un dossier pour la fenêtre, avec le chemin complet de la destination des vus (vide si son
// dossier partagé n'est plus là).
func withPath(r Rules, folder string, all map[string]Folder) Rules {
	if r.Seen == nil {
		return r
	}
	c := *r.Seen
	to := c.Folder
	if to == "" {
		to = folder
	}
	c.Path = ""
	if f, ok := all[to]; ok {
		c.Path = f.Join(c.Dir)
	}
	r.Seen = &c
	return r
}

// cleanDir : un sous-dossier écrit par l'utilisateur (« Vus », « Déjà vus/Films »), sans rien qui sorte du dossier.
func cleanDir(d string) (string, bool) {
	d = strings.Trim(strings.ReplaceAll(d, "\\", "/"), "/ ")
	if d == "" || len(d) > 200 {
		return "", false
	}
	parts := []string{}
	for _, p := range strings.Split(d, "/") {
		q := safeName(p)
		if q == "" || q == "." || q == ".." || strings.HasPrefix(q, ".") {
			return "", false
		}
		parts = append(parts, q)
	}
	return strings.Join(parts, "/"), true
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// FolderView : un dossier partagé, pour la fenêtre.
type FolderView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Local  bool   `json:"local"`
	Rules  Rules  `json:"rules"`
	Videos int    `json:"videos"`
}

// View : tout ce que montre le panneau des règles.
type View struct {
	Folders []FolderView `json:"folders"`
	Formats []string     `json:"formats"`
	Actions []Action     `json:"actions"` // du plus récent au plus ancien
	Waiting int          `json:"waiting"` // vidéos qui attendent la fin d'une lecture
	Doubles []Double     `json:"doubles"`
}

// View rend l'état des règles.
func (s *Service) View() View {
	local, remote := s.local()
	count := map[string]int{}
	items := s.env.Items()
	for _, it := range items {
		count[it.Folder]++
	}
	s.mu.Lock()
	v := View{Formats: Formats, Actions: []Action{}, Waiting: len(s.waiting)}
	for _, f := range s.env.Folders() {
		_, ok := local[f.ID]
		v.Folders = append(v.Folders, FolderView{ID: f.ID, Name: f.Name, Local: ok && !remote[f.ID], Rules: withPath(s.data.Folders[f.ID], f.ID, local), Videos: count[f.ID]})
	}
	for i := len(s.data.Actions) - 1; i >= 0; i-- {
		v.Actions = append(v.Actions, s.data.Actions[i])
	}
	doubles := map[string]bool{}
	for id, r := range s.data.Folders {
		if r.Doubles {
			doubles[id] = true
		}
	}
	s.mu.Unlock()
	v.Doubles = s.doubles(items, local, doubles)
	return v
}

// Example : ce qu'une règle ferait d'un fichier, montré avant de l'activer.
type Example struct {
	From string `json:"from"`
	To   string `json:"to"`
	Rule string `json:"rule"`
}

// Preview : des exemples réels, et combien de vidéos seraient touchées tout de suite.
type Preview struct {
	Examples []Example `json:"examples"`
	Count    int       `json:"count"`
	Unsure   int       `json:"unsure"` // non reconnues avec certitude : laissées telles quelles
}

// pending : la destination des vus, tant que l'utilisateur ne l'a pas choisie (aperçu seulement : quelles vidéos
// partiraient). Aucun nom de dossier ne peut le contenir.
const pending = "\x00"

// Preview montre ce que des règles feraient dans un dossier, sans rien toucher. Une règle « vus » sans destination montre
// les vidéos qui partiraient, vers « …/ ».
func (s *Service) Preview(ctx context.Context, folder string, r Rules) (Preview, error) {
	return s.PreviewOf(ctx, folder, r, "")
}

// PreviewOf : comme Preview, mais seulement les vidéos que la règle kind (seen, rename, series) déplace, avec les autres
// règles cochées (l'aperçu d'une règle sous sa case : un épisode déjà rangé dans « Vus » n'en ressort pas).
func (s *Service) PreviewOf(ctx context.Context, folder string, r Rules, kind string) (Preview, error) {
	local, remote := s.local()
	if remote[folder] {
		return Preview{}, ErrRemote
	}
	f, ok := local[folder]
	if !ok {
		return Preview{}, apierr.FolderNotFound
	}
	waiting := r.Seen != nil && r.Seen.Path == "" && r.Seen.Folder == "" && strings.Trim(r.Seen.Dir, "/ ") == ""
	var season bool
	if waiting {
		season = r.Seen.Season
		r.Seen = nil
	}
	if err := s.check(&r, folder, local); err != nil {
		return Preview{}, err
	}
	if waiting {
		r.Seen = &Seen{Dir: pending, Season: season}
	}
	p := Preview{Examples: []Example{}}
	plans, unsure := s.plan(ctx, f, r, local, s.env.Items(), true)
	if kind != "" {
		mine := plans[:0:0]
		for _, pl := range plans {
			if contains(pl.kinds, kind) {
				mine = append(mine, pl)
			}
		}
		plans = mine
		if kind != "rename" {
			unsure = 0
		}
	}
	p.Count, p.Unsure = len(plans), unsure
	for _, pl := range plans {
		if len(p.Examples) == 8 {
			break
		}
		to := pl.to
		if rest, ok := strings.CutPrefix(to, pending+"/"); ok {
			to = "…/" + rest
		} else if pl.toFolder != f.ID {
			to = path.Join(local[pl.toFolder].Name, to)
		}
		p.Examples = append(p.Examples, Example{From: pl.item.Path, To: to, Rule: pl.rule})
	}
	return p, nil
}

// Pass applique les règles de tous les dossiers une fois.
func (s *Service) Pass(ctx context.Context) {
	s.mu.Lock()
	all := map[string]Rules{}
	for id, r := range s.data.Folders {
		if r.moves() {
			all[id] = r
		}
	}
	s.mu.Unlock()
	if len(all) == 0 {
		s.setWaiting(nil)
		return
	}
	s.work.Lock()
	defer s.work.Unlock()
	local, _ := s.local()
	items := s.env.Items()
	open := openFiles()
	waiting := map[string]bool{}
	ids := make([]string, 0, len(all))
	for id := range all {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		f, ok := local[id]
		if !ok {
			continue // disque réseau, ou dossier qui n'est plus partagé
		}
		if _, err := os.Stat(f.Root); err != nil {
			continue // disque débranché : on attend qu'il revienne
		}
		plans, _ := s.plan(ctx, f, all[id], local, items, false)
		s.run(f, plans, local, open, waiting)
	}
	s.setWaiting(waiting)
}

func (s *Service) setWaiting(w map[string]bool) {
	if w == nil {
		w = map[string]bool{}
	}
	s.mu.Lock()
	changed := len(w) != len(s.waiting)
	s.waiting = w
	s.mu.Unlock()
	if changed && s.env.Touch != nil {
		s.env.Touch()
	}
}

// run fait les déplacements prévus dans un dossier, et les note : une ligne par vidéo vue (ou par saison), une seule
// pour tout ce que les autres règles ont rangé d'un coup.
func (s *Service) run(f Folder, plans []plan, local map[string]Folder, open map[string]bool, waiting map[string]bool) {
	batch := Action{Folder: f.ID}
	seen := map[string]*Action{}
	var order []*Action
	now := time.Now()
	for _, p := range plans {
		s.mu.Lock()
		next, failed := s.failed[p.item.ID]
		s.mu.Unlock()
		if failed && now.Before(next) {
			continue
		}
		m, skip, err := s.move(p, local, open)
		a := &batch
		if p.seen {
			key := p.group
			if seen[key] == nil {
				seen[key] = &Action{Folder: f.ID, Rule: "seen"}
				order = append(order, seen[key])
			}
			a = seen[key]
		}
		switch {
		case errors.Is(err, ErrBusy):
			waiting[p.item.ID] = true
		case err != nil:
			s.env.Log.Warn("rangement impossible", "dossier", f.ID, "err", err)
			s.mu.Lock()
			s.failed[p.item.ID] = now.Add(retryAfter)
			s.mu.Unlock()
			a.Skipped = append(a.Skipped, Skip{Name: path.Base(p.item.Path), Reason: reason(err)})
		case skip != "":
			s.mu.Lock()
			s.failed[p.item.ID] = now.Add(retryAfter)
			s.mu.Unlock()
			a.Skipped = append(a.Skipped, Skip{Name: path.Base(p.item.Path), Reason: skip})
		default:
			a.Moves = append(a.Moves, m)
			if a == &batch && batch.Rule != p.rule {
				if batch.Rule == "" {
					batch.Rule = p.rule
				} else {
					batch.Rule = "mixed"
				}
			}
		}
	}
	if batch.Rule == "" && len(batch.Skipped) > 0 {
		batch.Rule = "mixed"
	}
	order = append(order, &batch)
	for _, a := range order {
		if len(a.Moves)+len(a.Skipped) > 0 {
			s.note(*a)
		}
	}
}

// note ajoute une ligne au journal.
func (s *Service) note(a Action) {
	a.ID, a.At = config.RandomID(9), time.Now().UnixMilli()
	s.mu.Lock()
	s.data.Actions = append(s.data.Actions, a)
	if n := len(s.data.Actions); n > maxActions {
		s.data.Actions = append([]Action(nil), s.data.Actions[n-maxActions:]...)
	}
	s.save()
	s.mu.Unlock()
	s.env.Log.Info("rangement", "règle", a.Rule, "dossier", a.Folder, "déplacés", len(a.Moves), "laissés", len(a.Skipped))
	if s.env.Touch != nil {
		s.env.Touch()
	}
}

func reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "denied"
	case errors.Is(err, errShort):
		return "copy"
	case errors.Is(err, fs.ErrExist):
		return "taken"
	}
	return "error"
}

// Undo remet en place tout ce qu'une ligne du journal a déplacé. Les vidéos remises en place ne sont plus touchées par
// les règles (sinon elles repartiraient aussitôt).
func (s *Service) Undo(id string) error {
	s.work.Lock()
	defer s.work.Unlock()
	s.mu.Lock()
	var a *Action
	for i := range s.data.Actions {
		if s.data.Actions[i].ID == id {
			a = &s.data.Actions[i]
		}
	}
	if a == nil || a.Undone != 0 || len(a.Moves) == 0 {
		s.mu.Unlock()
		return ErrUndo
	}
	moves := append([]Move(nil), a.Moves...)
	s.mu.Unlock()
	local, _ := s.local()
	open := openFiles()
	for _, m := range moves {
		from, okf := local[m.ToFolder]
		if !okf {
			return ErrUndo
		}
		var paths []string
		for _, p := range m.Files {
			paths = append(paths, from.Join(p.To))
		}
		if s.busy(m.Video, paths, open) {
			return ErrBusy
		}
	}
	back := Action{Rule: "undo", Folder: a.Folder}
	for i := len(moves) - 1; i >= 0; i-- {
		m := moves[i]
		done, skips := s.back(m, local)
		back.Skipped = append(back.Skipped, skips...)
		if len(done.Files) > 0 {
			back.Moves = append(back.Moves, done)
		}
		s.mu.Lock()
		for _, k := range m.Kinds {
			s.data.Pinned[m.Video+"|"+k] = time.Now().UnixMilli()
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	for i := range s.data.Actions {
		if s.data.Actions[i].ID == id {
			s.data.Actions[i].Undone = time.Now().UnixMilli()
		}
	}
	s.mu.Unlock()
	if len(back.Skipped) > 0 {
		s.note(back) // ce qui n'a pas pu revenir est dit
	} else {
		s.mu.Lock()
		s.save()
		s.mu.Unlock()
		if s.env.Touch != nil {
			s.env.Touch()
		}
	}
	return nil
}

// Join rend le chemin complet d'un fichier du dossier.
func (f Folder) Join(rel string) string { return filepath.Join(f.Root, filepath.FromSlash(rel)) }

// text : une phrase traduite, ou def si la langue n'en a pas.
func (s *Service) text(key, def string, values ...string) string {
	if s.env.Text != nil {
		if t := s.env.Text(key, values...); t != "" {
			return t
		}
	}
	for i, v := range values {
		def = strings.ReplaceAll(def, "{"+strconv.Itoa(i)+"}", v)
	}
	return def
}
