package pairing

import (
	"strings"
	"testing"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
)

func setup(t *testing.T) (*Pairing, *config.Store, *time.Time) {
	t.Helper()
	cfg, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := New(cfg, [32]byte{1, 2, 3})
	now := time.Now()
	p.now = func() time.Time { return now }
	return p, cfg, &now
}

func want(t *testing.T, err error, e *apierr.Error) {
	t.Helper()
	if err == nil || apierr.From(err) != e {
		t.Fatalf("attendu %s, reçu %v", e.Code, err)
	}
}

func TestSecretUniqueEtExpirant(t *testing.T) {
	p, _, now := setup(t)
	_, err := p.Pair(Request{Name: "Tél", Secret: "x"})
	want(t, err, apierr.PairingClosed)

	s := p.Start()
	r, err := p.Pair(Request{Name: "Tél", Secret: s.Secret})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Pair(Request{Name: "Autre", Secret: s.Secret})
	want(t, err, apierr.PairingClosed)
	if d, err := p.Check("Bearer " + r.Device + "." + r.Key); err != nil || d.Name != "Tél" {
		t.Fatal(d, err)
	}

	s = p.Start()
	*now = now.Add(Lifetime)
	_, err = p.Pair(Request{Name: "Tél", Secret: s.Secret})
	want(t, err, apierr.PairingExpired)

	old := p.Start()
	p.Start()
	_, err = p.Pair(Request{Name: "Tél", Secret: old.Secret})
	want(t, err, apierr.PairingWrong)
}

func TestEssaisLimites(t *testing.T) {
	p, _, _ := setup(t)
	s := p.Start()
	for range maxTries - 1 {
		_, err := p.Pair(Request{Name: "x", Secret: "faux"})
		want(t, err, apierr.PairingWrong)
	}
	_, err := p.Pair(Request{Name: "x", Secret: "faux"})
	want(t, err, apierr.TooManyTries)
	_, err = p.Pair(Request{Name: "x", Secret: s.Secret})
	want(t, err, apierr.PairingClosed)
}

func TestCodeTape(t *testing.T) {
	p, _, _ := setup(t)
	s := p.Start()
	if len(s.Code) != codeLen || strings.Trim(s.Code, alphabet) != "" {
		t.Fatal(s.Code)
	}
	nonce := config.RandomID(18)
	// Un faux PC au milieu a une autre empreinte : la preuve faite pour lui ne vaut rien ici.
	fake := CodeKey(s.Code, [32]byte{9})
	_, err := p.Pair(Request{Name: "Tél", Nonce: nonce, Proof: Proof(fake, "phone", nonce)})
	want(t, err, apierr.PairingWrong)
	k := CodeKey(CleanCode(strings.ToLower(s.Code[:4])+"-"+s.Code[4:]), [32]byte{1, 2, 3})
	// La preuve du PC ne peut pas servir de preuve du téléphone.
	_, err = p.Pair(Request{Name: "Tél", Nonce: nonce, Proof: Proof(k, "pc", nonce)})
	want(t, err, apierr.PairingWrong)
	r, err := p.Pair(Request{Name: "Tél", Nonce: nonce, Proof: Proof(k, "phone", nonce)})
	if err != nil || r.Proof != Proof(k, "pc", nonce) {
		t.Fatal(r, err)
	}
}

// Valeurs fixes, calculées à part avec Python (testdata/reference.py) : les applis Android et iPhone doivent trouver
// exactement les mêmes.
func TestValeursDeReference(t *testing.T) {
	var f [32]byte
	for i := range f {
		f[i] = byte(i)
	}
	k := CodeKey("K7QM4XPD", f)
	if got := Proof(k, "phone", "0123456789abcdef"); got != "PVvlky3MaPPcN8dB4ddq_98zI2HreN7NWELF3bm-XbI" {
		t.Errorf("phone : %s", got)
	}
	if got := Proof(k, "pc", "0123456789abcdef"); got != "hxUEIgZc7jraKH-g-Ql-Mb5uVS_RI_m-bjyecKRjK3I" {
		t.Errorf("pc : %s", got)
	}
}

func TestDemandesInvalides(t *testing.T) {
	p, _, _ := setup(t)
	s := p.Start()
	for _, r := range []Request{{Secret: s.Secret}, {Name: "x"}, {Name: "x", Secret: s.Secret, Proof: "y", Nonce: "0123456789abcdef"},
		{Name: "x", Proof: "y"}, {Name: "\n\t ", Secret: s.Secret}} {
		_, err := p.Pair(r)
		want(t, err, apierr.BadRequest)
	}
}

func TestAppareils(t *testing.T) {
	p, cfg, _ := setup(t)
	pair := func(install string) Result {
		r, err := p.Pair(Request{Name: "Tél", InstallID: install, Secret: p.Start().Secret})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b := pair("un"), pair("un")
	if n := len(cfg.Get().Devices); n != 1 {
		t.Fatalf("%d appareils pour un seul téléphone", n)
	}
	_, err := p.Check("Bearer " + a.Device + "." + a.Key)
	want(t, err, apierr.DeviceRemoved)
	for _, h := range []string{"", "Bearer", "Bearer x", "Basic " + b.Device + "." + b.Key} {
		_, err := p.Check(h)
		want(t, err, apierr.AuthRequired)
	}
	_, err = p.Check("Bearer " + b.Device + ".faux")
	want(t, err, apierr.DeviceRemoved)
	if strings.Contains(cfg.Get().Devices[0].KeyHash, b.Key) {
		t.Fatal("clé gardée en clair")
	}
	if ok, err := p.Remove(b.Device); !ok || err != nil {
		t.Fatal(ok, err)
	}
	_, err = p.Check("Bearer " + b.Device + "." + b.Key)
	want(t, err, apierr.DeviceRemoved)
}

func TestCertificatGarde(t *testing.T) {
	d := t.TempDir()
	_, a, err := Certificate(d)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := Certificate(d)
	if err != nil || a != b {
		t.Fatal("le certificat a changé", err)
	}
}
