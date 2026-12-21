// Package client imite l'appli Tivicast : il sert aux tests et à cmd/tivicast-client, et montre comment suivre
// openapi.yaml.
package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
	"github.com/rollandostudio/tivicast-desktop/internal/pairing"
)

// PC est un PC relié.
type PC struct {
	Addr        string // hôte:port
	Fingerprint [32]byte
	Device, Key string
	HTTP        *http.Client
}

// Play est la réponse de /v1/play.
type Play struct {
	URL       string `json:"url"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	Subtitles []struct {
		URL  string `json:"url"`
		Mime string `json:"mime"`
		Lang string `json:"lang"`
	} `json:"subtitles"`
}

type pairReply struct {
	Device string `json:"device"`
	Key    string `json:"key"`
	Proof  string `json:"proof"`
}

// pinned n'accepte que le certificat attendu ; seen reçoit l'empreinte vue.
func pinned(want *[32]byte, seen *[32]byte) *http.Client {
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			got := sha256.Sum256(raw[0])
			if seen != nil {
				*seen = got
			}
			if want != nil && got != *want {
				return errors.New("ce n'est pas le bon PC")
			}
			return nil
		}}}}
}

// PairLink relie avec le lien du QR code.
func PairLink(link, name string) (*PC, error) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "tivicast" || u.Host != "pair" {
		return nil, errors.New("lien d'appairage invalide")
	}
	q := u.Query()
	f, err := base64.RawURLEncoding.DecodeString(q.Get("f"))
	if err != nil || len(f) != 32 {
		return nil, errors.New("empreinte invalide")
	}
	pc := &PC{Fingerprint: [32]byte(f)}
	pc.HTTP = pinned(&pc.Fingerprint, nil)
	var last error = errors.New("aucune adresse")
	for _, a := range strings.Split(q.Get("a"), ",") {
		pc.Addr = net.JoinHostPort(a, q.Get("p"))
		var r pairReply
		if last = pc.Do("POST", "/v1/pair", map[string]string{"name": name, "platform": "essai", "secret": q.Get("s")}, &r); last == nil {
			pc.Device, pc.Key = r.Device, r.Key
			return pc, nil
		}
		var e *apierr.Error
		if errors.As(last, &e) {
			break // le PC a répondu : inutile d'essayer ses autres adresses
		}
	}
	return nil, last
}

// PairCode relie avec le code tapé à la main.
func PairCode(addr, code, name string) (*PC, error) {
	pc := &PC{Addr: addr}
	pc.HTTP = pinned(nil, &pc.Fingerprint)
	if err := pc.Do("GET", "/v1/info", nil, nil); err != nil {
		return nil, err
	}
	seen := pc.Fingerprint
	pc.HTTP = pinned(&seen, nil)
	k := pairing.CodeKey(pairing.CleanCode(code), seen)
	nonce := config.RandomID(18)
	var r pairReply
	if err := pc.Do("POST", "/v1/pair", map[string]string{"name": name, "platform": "essai", "nonce": nonce, "proof": pairing.Proof(k, "phone", nonce)}, &r); err != nil {
		return nil, err
	}
	if r.Proof != pairing.Proof(k, "pc", nonce) {
		return nil, errors.New("le PC n'a pas prouvé qu'il connaît le code")
	}
	pc.Device, pc.Key = r.Device, r.Key
	return pc, nil
}

func (p *PC) auth() http.Header {
	h := http.Header{"Tivicast-Api": {"1"}}
	if p.Key != "" {
		h.Set("Authorization", "Bearer "+p.Device+"."+p.Key)
	}
	return h
}

// Do envoie une demande ; une erreur du PC est rendue comme *apierr.Error.
func (p *PC) Do(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequest(method, "https://"+p.Addr+path, body)
	if err != nil {
		return err
	}
	r.Header = p.auth()
	res, err := p.HTTP.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct{ Error apierr.Error }
		if err := json.NewDecoder(res.Body).Decode(&e); err != nil {
			return fmt.Errorf("réponse %d", res.StatusCode)
		}
		e.Error.Status = res.StatusCode
		return &e.Error
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Catalog lit le catalogue, ou ce qui a changé depuis since.
func (p *PC) Catalog(epoch string, since int64) (catalog.Page, error) {
	var c catalog.Page
	err := p.Do("GET", fmt.Sprintf("/v1/catalog?epoch=%s&since=%d", url.QueryEscape(epoch), since), nil, &c)
	return c, err
}

// Play demande un lien.
func (p *PC) Play(id string) (Play, error) {
	var r Play
	return r, p.Do("POST", "/v1/play", map[string]string{"id": id}, &r)
}

// Events ouvre le WebSocket. since < 0 : sans rattrapage.
func (p *PC) Events(ctx context.Context, since int64) (<-chan events.Event, func(), error) {
	u := "wss://" + p.Addr + "/v1/events"
	if since >= 0 {
		u += fmt.Sprintf("?since=%d", since)
	}
	h := *p.HTTP
	h.Timeout = 0
	c, res, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPClient: &h, HTTPHeader: p.auth()})
	if err != nil {
		if res != nil {
			return nil, nil, fmt.Errorf("réponse %d : %w", res.StatusCode, err)
		}
		return nil, nil, err
	}
	out := make(chan events.Event, 64)
	go func() {
		defer close(out)
		for {
			_, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			var e events.Event
			if json.Unmarshal(b, &e) == nil {
				out <- e
			}
		}
	}()
	return out, func() { c.Close(websocket.StatusNormalClosure, "") }, nil
}
