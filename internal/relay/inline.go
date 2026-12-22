package relay

import (
	"crypto/rand"
	"net/http"
	"strconv"
	"strings"
)

// Listes HLS et clés fabriquées dans une page web : certains lecteurs montent leur liste en mémoire (blob:, variantes
// en data:) et chiffrent eux-mêmes leurs morceaux. Rien n'a d'adresse sur le réseau : le relais les garde et les sert,
// comme le relais du téléphone (ProxyServer.putInline). Elles restent après un envoi (la vidéo repérée reste proposée
// sur la page) ; seules les dernières sont gardées.

const keptInline = 60

type stored struct {
	body []byte
	kind string
}

// Put garde un contenu et rend son adresse sur ce PC (127.0.0.1), « …/x/<clé tirée au hasard>/<name> ». Le serveur
// des vidéos le sert aussi aux télés, sous son propre chemin du relais.
func (r *Relay) Put(body []byte, kind, name string) (string, error) {
	base, err := r.listen()
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inline == nil {
		r.inline = map[string]stored{}
	}
	id := rand.Text()
	r.inline[id] = stored{body, kind}
	if r.kept = append(r.kept, id); len(r.kept) > keptInline {
		delete(r.inline, r.kept[0])
		r.kept = r.kept[1:]
	}
	return base + "/x/" + id + "/" + name, nil
}

// Base : l'adresse du relais sur ce PC, vide tant qu'il n'est pas ouvert.
func (r *Relay) Base() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.base
}

func (r *Relay) serveInline(w http.ResponseWriter, q *http.Request, p []string) {
	r.mu.Lock()
	var s stored
	ok := false
	if len(p) >= 4 {
		s, ok = r.inline[p[2]]
	}
	r.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", s.kind)
	h.Set("Content-Length", strconv.Itoa(len(s.body)))
	h.Set("Cache-Control", "no-store")
	h.Set("Access-Control-Allow-Origin", "*") // le lecteur Google Cast est une page web
	if q.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(s.body)
}

// IsInline dit si une adresse est une liste gardée par ce relais.
func (r *Relay) IsInline(address string) bool {
	r.mu.Lock()
	base := r.base
	r.mu.Unlock()
	if base == "" || !strings.HasPrefix(address, base+"/x/") {
		return false
	}
	id, _, _ := strings.Cut(strings.TrimPrefix(address, base+"/x/"), "/")
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.inline[id]
	return ok
}
