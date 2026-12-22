package main

import (
	"crypto/sha256"
	"regexp"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// Listes HLS fabriquées dans la page affichée (lecteurs qui montent leur liste en mémoire et chiffrent eux-mêmes leurs
// morceaux, internal/control/inline.go), commun à Linux (web_linux.go) et aux autres systèmes (web_pane.go). Le
// repérage transmet la liste (« inline ») et la clé AES que la page a donnée au navigateur (« aeskey ») ; le
// programme qui partage en fait une liste HLS servie par son relais, proposée comme une vidéo repérée. Comme le
// téléphone : la clé arrive souvent avant la liste, ou après ; la dernière liste est gardée et reprise avec la clé.

var aesHex = regexp.MustCompile(`^[0-9a-f]{32}$`)

type inlineFeed struct {
	text, frame, ua, key string
	gen                  int               // page : une réponse tardive ne va pas sur la suivante
	asked                map[[32]byte]bool // liste et clé déjà demandées
	done                 map[[32]byte]bool // listes déjà proposées (avec ou sans clé)
	found                []webFound
}

// inlineAsk : une demande à faire au programme qui partage, hors du verrou de la vue.
type inlineAsk struct {
	gen  int
	list [32]byte
	q    control.InlineList
}

func (f *inlineFeed) reset() { *f = inlineFeed{gen: f.gen + 1} }

// list : la page vient de monter une liste ; rend la demande à faire, s'il y en a une.
func (f *inlineFeed) list(text, frame, ua string) *inlineAsk {
	if !strings.HasPrefix(text, "#EXTM3U") || len(text) > 4<<20 || !webAddress(frame) {
		return nil
	}
	f.text, f.frame, f.ua = text, frame, clip(ua, 400)
	return f.ask()
}

// setKey : la page a donné une clé AES ; la dernière liste est reprise avec elle.
func (f *inlineFeed) setKey(k string) *inlineAsk {
	if !aesHex.MatchString(k) || k == f.key {
		return nil
	}
	f.key = k
	if f.text == "" {
		return nil
	}
	return f.ask()
}

func (f *inlineFeed) ask() *inlineAsk {
	list := sha256.Sum256([]byte(f.frame + "\x00" + f.text))
	id := sha256.Sum256(append(list[:], f.key...))
	if f.done[list] || f.asked[id] {
		return nil
	}
	if f.asked == nil {
		f.asked, f.done = map[[32]byte]bool{}, map[[32]byte]bool{}
	}
	f.asked[id] = true
	return &inlineAsk{f.gen, list, control.InlineList{Text: f.text, Frame: f.frame, Key: f.key, UA: f.ua}}
}

// got : la réponse du programme ; vrai si une vidéo s'ajoute à la liste de la page.
func (f *inlineFeed) got(a *inlineAsk, x control.InlineFound, title string) bool {
	if a.gen != f.gen || f.done[a.list] || !webAddress(x.URL) {
		return false
	}
	f.done[a.list] = true
	host := ""
	if i := strings.Index(a.q.Frame, "://"); i >= 0 {
		host, _, _ = strings.Cut(a.q.Frame[i+3:], "/")
		host = strings.TrimPrefix(host, "www.")
	}
	label := strings.TrimSpace(title)
	if label == "" {
		label = host
	}
	f.found = append(f.found, webFound{URL: x.URL, HLS: true, Dur: x.Dur, Label: clip(label, 120), Host: clip(host, 80), Q: x.Q, H: x.H})
	return true
}

// with : les vidéos de la page, celles fabriquées dans la page d'abord (le lecteur principal), 15 au plus.
func (f *inlineFeed) with(list []webFound) []webFound {
	out := append(append([]webFound{}, f.found...), list...)
	if len(out) > 15 {
		out = out[:15]
	}
	return out
}

// messageSize : un message du repérage tient en 128 Ko, sauf une liste fabriquée dans la page (4 Mo et ses variantes).
func messageSize(msg string) bool {
	return len(msg) <= 128<<10 || len(msg) <= 6<<20 && strings.HasPrefix(msg, `{"do":"inline"`)
}

// countBlocked compte une fenêtre de pub bloquée, par site. Rend une nouvelle table : l'état déjà donné à la page de
// l'appli (copié hors du verrou) ne change pas sous elle.
func countBlocked(old map[string]int, to string) map[string]int {
	host := to
	if i := strings.Index(to, "://"); i >= 0 {
		host, _, _ = strings.Cut(to[i+3:], "/")
	}
	host = clip(strings.TrimPrefix(strings.ToLower(host), "www."), 80)
	m := make(map[string]int, len(old)+1)
	for k, v := range old {
		m[k] = v
	}
	if _, ok := m[host]; ok || len(m) < 30 {
		m[host]++
	}
	return m
}
