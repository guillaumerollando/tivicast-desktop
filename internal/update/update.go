// Package update cherche une nouvelle version du programme : au plus une fois par jour, la dernière version publiée sur
// GitHub. Il ne télécharge rien : la fenêtre prévient et ouvre la page du projet (pas d'installation automatique tant
// que le programme n'est pas signé partout). Une version de développement ne demande jamais rien.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Latest est l'adresse de la dernière version publiée (les préversions n'y figurent pas).
const Latest = "https://api.github.com/repos/guillaumerollando/tivicast-desktop/releases/latest"

// Page est la page du projet, où l'on télécharge la nouvelle version.
const Page = "https://rollandostudio.com/tivicast/pc/"

// Every est l'écart entre deux demandes.
const Every = 24 * time.Hour

// saved est ce qui reste sur le disque d'un lancement à l'autre.
type saved struct {
	Checked   int64  `json:"checked"`             // dernière demande réussie (millisecondes)
	Latest    string `json:"latest,omitempty"`    // dernière version publiée, sans « v »
	Dismissed string `json:"dismissed,omitempty"` // version dont le message a été fermé
}

// Checker cherche la nouvelle version et retient celle dont on a fermé le message.
type Checker struct {
	Current  string       // version de ce programme
	URL      string       // Latest si vide
	Client   *http.Client // http.DefaultClient si vide
	Log      *slog.Logger
	OnChange func() // une nouvelle version est connue, ou son message fermé
	Now      func() time.Time

	path string
	mu   sync.Mutex
	data saved
	stop chan struct{}
	once sync.Once
}

// New lit ce qui a été retenu dans le dossier de données.
func New(dir, current string) *Checker {
	c := &Checker{Current: current, path: filepath.Join(dir, "nouvelle-version.json"), stop: make(chan struct{})}
	if b, err := os.ReadFile(c.path); err == nil {
		_ = json.Unmarshal(b, &c.data)
	}
	return c
}

// Enabled dit si ce programme cherche une nouvelle version : pas une version de développement (« 0.1.0-dev… »).
func Enabled(current string) bool {
	_, ok := parse(current)
	return ok && !strings.Contains(current, "-")
}

// Newer rend la version plus récente à annoncer, ou rien (aucune, ou son message a été fermé).
func (c *Checker) Newer() string {
	if !Enabled(c.Current) {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data.Latest == "" || c.data.Latest == c.data.Dismissed || !newer(c.data.Latest, c.Current) {
		return ""
	}
	return c.data.Latest
}

// Dismiss ferme le message de cette version : il ne revient qu'à la suivante.
func (c *Checker) Dismiss(version string) error {
	c.mu.Lock()
	if version == "" || version == c.data.Dismissed {
		c.mu.Unlock()
		return nil
	}
	c.data.Dismissed = version
	err := c.save()
	c.mu.Unlock()
	c.changed()
	return err
}

// Start cherche tout de suite si la dernière demande date de plus d'un jour, puis une fois par jour tant que le programme
// tourne (il reste souvent lancé des semaines).
func (c *Checker) Start() {
	if !Enabled(c.Current) {
		return
	}
	go func() {
		t := time.NewTimer(c.wait())
		defer t.Stop()
		for {
			select {
			case <-c.stop:
				return
			case <-t.C:
			}
			if err := c.Check(context.Background()); err != nil {
				if c.Log != nil {
					c.Log.Info("nouvelle version non vérifiée", "err", err)
				}
				t.Reset(time.Hour) // pas de réseau, GitHub injoignable : on réessaie plus tard, sans insister
				continue
			}
			t.Reset(c.wait())
		}
	}()
}

// Close arrête les demandes.
func (c *Checker) Close() { c.once.Do(func() { close(c.stop) }) }

// wait rend le temps jusqu'à la prochaine demande : un jour après la dernière réussie.
func (c *Checker) wait() time.Duration {
	c.mu.Lock()
	last := time.UnixMilli(c.data.Checked)
	c.mu.Unlock()
	d := last.Add(Every).Sub(c.now())
	if d < 0 || d > Every { // horloge reculée : on ne la croit pas
		return 0
	}
	return d
}

// Check demande la dernière version publiée et la retient.
func (c *Checker) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	u := c.URL
	if u == "" {
		u = Latest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Tivicast-PC/"+c.Current)
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var r struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	switch res.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&r); err != nil {
			return err
		}
	case http.StatusNotFound: // aucune version publiée : rien à annoncer, on redemandera demain
	default:
		return errors.New(res.Status)
	}
	v := strings.TrimPrefix(r.Tag, "v")
	if _, ok := parse(v); !ok || strings.Contains(v, "-") || r.Draft || r.Prerelease {
		v = "" // pas une version sortie : rien à annoncer
	}
	c.mu.Lock()
	was := c.data.Latest
	c.data.Checked = c.now().UnixMilli()
	if v != "" {
		c.data.Latest = v
	}
	err = c.save()
	c.mu.Unlock()
	if v != "" && v != was {
		c.changed()
	}
	return err
}

func (c *Checker) save() error {
	b, _ := json.Marshal(c.data)
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

func (c *Checker) changed() {
	if c.OnChange != nil {
		c.OnChange()
	}
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// parse lit « 1.2.3 » (ou « v1.2.3 », suivi ou non de « -… » ou « +… »).
func parse(v string) ([3]int, bool) {
	var n [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return n, false
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return n, false
		}
		n[i] = x
	}
	return n, true
}

// newer dit si a est plus récente que b.
func newer(a, b string) bool {
	x, ok1 := parse(a)
	y, ok2 := parse(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}
