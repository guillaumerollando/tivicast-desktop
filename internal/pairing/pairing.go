// Package pairing relie un téléphone au PC, puis reconnaît les téléphones reliés.
//
// Deux façons de se relier, une seule fois et pendant 5 minutes :
//   - le QR code : il contient l'empreinte du certificat et un secret long ;
//   - le code tapé à la main, en secours. Le téléphone ne connaît alors pas le certificat : il prouve qu'il a vu le code
//     par un calcul qui inclut l'empreinte qu'il a reçue. Un faux PC placé au milieu ferait échouer ce calcul, et le vrai
//     PC prouve à son tour qu'il connaît le code. Le calcul est lent exprès (PBKDF2) : le code ne peut pas être retrouvé
//     par essais successifs avant d'expirer.
package pairing

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

const (
	// Lifetime est la durée de validité d'un code affiché.
	Lifetime = 5 * time.Minute
	// Rounds est le nombre de tours de PBKDF2 pour le code tapé à la main (voir openapi.yaml).
	Rounds   = 100_000
	maxTries = 5
	// Sans 0/O, 1/I/L ni U : rien qui se confonde à la lecture.
	alphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"
	codeLen  = 8
)

// Session est un code affiché par le PC.
type Session struct {
	Secret  string
	Code    string // « K7QM4XPD », affiché « K7QM-4XPD »
	Expires time.Time
	tries   int
	key     func() []byte
}

// Request est la demande du téléphone.
type Request struct {
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	InstallID string `json:"installId"`
	Secret    string `json:"secret"`
	Nonce     string `json:"nonce"`
	Proof     string `json:"proof"`
}

// Result est ce que le PC donne au téléphone.
type Result struct {
	Device string `json:"device"`
	Key    string `json:"key"`
	Proof  string `json:"proof,omitempty"`
}

// Pairing tient le code en cours et la liste des appareils.
type Pairing struct {
	cfg         *config.Store
	fingerprint [32]byte
	now         func() time.Time

	mu      sync.Mutex
	session *Session
	seen    map[string]time.Time
}

// New prépare l'appairage.
func New(cfg *config.Store, fingerprint [32]byte) *Pairing {
	return &Pairing{cfg: cfg, fingerprint: fingerprint, now: time.Now, seen: map[string]time.Time{}}
}

// Fingerprint est l'empreinte du certificat, telle qu'écrite dans le QR code.
func (p *Pairing) Fingerprint() string { return base64.RawURLEncoding.EncodeToString(p.fingerprint[:]) }

// Start affiche un nouveau code ; le précédent ne vaut plus rien.
func (p *Pairing) Start() Session {
	s := &Session{Secret: config.RandomID(24), Code: newCode(), Expires: p.now().Add(Lifetime)}
	s.key = sync.OnceValue(func() []byte { return CodeKey(s.Code, p.fingerprint) })
	p.mu.Lock()
	defer p.mu.Unlock()
	p.session = s
	return *s
}

// Stop retire le code affiché.
func (p *Pairing) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.session = nil
}

// Current rend le code affiché, s'il vaut encore quelque chose.
func (p *Pairing) Current() (Session, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.session == nil || !p.now().Before(p.session.Expires) {
		return Session{}, false
	}
	return *p.session, true
}

func newCode() string {
	b := make([]byte, 0, codeLen)
	for r := make([]byte, 1); len(b) < codeLen; {
		_, _ = rand.Read(r)
		if int(r[0]) < 256/len(alphabet)*len(alphabet) { // sans favoriser les premières lettres
			b = append(b, alphabet[int(r[0])%len(alphabet)])
		}
	}
	return string(b)
}

// CleanCode : le code tel que tapé, sans tiret ni espace, en majuscules.
func CleanCode(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(s))
}

// CodeKey tire une clé du code et de l'empreinte du certificat.
func CodeKey(code string, fingerprint [32]byte) []byte {
	k, err := pbkdf2.Key(sha256.New, code, append([]byte("tivicast-pair-v1"), fingerprint[:]...), Rounds, 32)
	if err != nil {
		panic(err) // paramètres fixes
	}
	return k
}

// Proof est la preuve de connaissance du code ; side vaut « phone » ou « pc ».
func Proof(key []byte, side, nonce string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(side + "|" + nonce))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// Pair relie un téléphone. Le code ne sert qu'une fois.
func (p *Pairing) Pair(r Request) (Result, error) {
	r.Name = clip(r.Name, 60)
	if r.Name == "" || (r.Secret == "") == (r.Proof == "") || (r.Proof != "" && (len(r.Nonce) < 16 || len(r.Nonce) > 128)) {
		return Result{}, apierr.BadRequest
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.session
	switch {
	case s == nil:
		return Result{}, apierr.PairingClosed
	case !p.now().Before(s.Expires):
		p.session = nil
		return Result{}, apierr.PairingExpired
	}
	ok := false
	if r.Secret != "" {
		ok = equal(r.Secret, s.Secret)
	} else {
		ok = equal(r.Proof, Proof(s.key(), "phone", r.Nonce))
	}
	if !ok {
		if s.tries++; s.tries >= maxTries {
			p.session = nil
			return Result{}, apierr.TooManyTries
		}
		return Result{}, apierr.PairingWrong
	}
	key := config.RandomID(32)
	now := p.now().UnixMilli()
	d := config.Device{ID: config.RandomID(9), Name: r.Name, Platform: clip(r.Platform, 20), InstallID: clip(r.InstallID, 64),
		KeyHash: hashKey(key), Created: now, LastSeen: now}
	err := p.cfg.Update(func(c *config.Data) error {
		// Le même téléphone qui se relie à nouveau remplace son ancienne entrée.
		if d.InstallID != "" {
			kept := c.Devices[:0]
			for _, o := range c.Devices {
				if o.InstallID != d.InstallID {
					kept = append(kept, o)
				}
			}
			c.Devices = kept
		}
		c.Devices = append(c.Devices, d)
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	p.session = nil
	res := Result{Device: d.ID, Key: key}
	if r.Proof != "" {
		res.Proof = Proof(s.key(), "pc", r.Nonce)
	}
	return res, nil
}

func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// La clé fait 256 bits aléatoires : une empreinte simple suffit, il n'y a rien à deviner.
func hashKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// Check reconnaît un appareil à son en-tête « Authorization: Bearer <appareil>.<clé> ».
func (p *Pairing) Check(authorization string) (config.Device, error) {
	tok, ok := strings.CutPrefix(authorization, "Bearer ")
	id, key, ok2 := strings.Cut(tok, ".")
	if !ok || !ok2 {
		return config.Device{}, apierr.AuthRequired
	}
	for _, d := range p.cfg.Get().Devices {
		if d.ID == id && equal(d.KeyHash, hashKey(key)) {
			p.touch(d.ID)
			return d, nil
		}
	}
	return config.Device{}, apierr.DeviceRemoved
}

// touch note la dernière connexion, sans écrire sur le disque plus d'une fois toutes les 5 minutes.
func (p *Pairing) touch(id string) {
	now := p.now()
	p.mu.Lock()
	write := now.Sub(p.seen[id]) > 5*time.Minute
	if write {
		p.seen[id] = now
	}
	p.mu.Unlock()
	if write {
		_ = p.cfg.Update(func(c *config.Data) error {
			for i := range c.Devices {
				if c.Devices[i].ID == id {
					c.Devices[i].LastSeen = now.UnixMilli()
				}
			}
			return nil
		})
	}
}

// Remove retire un appareil. Rend faux s'il n'existait pas.
func (p *Pairing) Remove(id string) (bool, error) {
	found := false
	err := p.cfg.Update(func(c *config.Data) error {
		kept := c.Devices[:0]
		for _, d := range c.Devices {
			if d.ID == id {
				found = true
			} else {
				kept = append(kept, d)
			}
		}
		c.Devices = kept
		return nil
	})
	return found, err
}

// Link est le contenu du QR code, ouvert par l'appareil photo du téléphone.
func (p *Pairing) Link(s Session, name string, ips []netip.Addr, port int) string {
	list := make([]string, len(ips))
	for i, ip := range ips {
		list[i] = ip.String()
	}
	c := p.cfg.Get()
	// Écrit à la main pour garder les virgules lisibles et le QR code petit.
	return "tivicast://pair?v=1&id=" + c.PCID + "&n=" + url.QueryEscape(clip(name, 40)) + "&a=" + strings.Join(list, ",") +
		"&p=" + strconv.Itoa(port) + "&f=" + p.Fingerprint() + "&s=" + s.Secret
}
