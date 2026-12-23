// Package events : les événements envoyés aux téléphones. Tous portent un numéro qui ne fait que monter, le même que
// celui du catalogue : après une coupure, l'appli demande ce qui a changé depuis le dernier numéro reçu.
package events

import (
	"sync"
	"time"
)

// Types d'événements. Une appli doit ignorer un type qu'elle ne connaît pas.
const (
	Hello             = "hello"
	Resync            = "resync"
	CatalogChanged    = "catalog_changed"
	FolderAdded       = "folder_added"
	FolderRemoved     = "folder_removed"
	FolderUnavailable = "folder_unavailable"
	FolderAvailable   = "folder_available"
	SharingPaused     = "sharing_paused"
	SharingResumed    = "sharing_resumed"
	DeviceRemoved     = "device_removed"
	HistoryChanged    = "history_changed"
	CastChanged       = "cast_changed"      // ce que ce PC passe sur une télé : relire /v1/cast
	SourcesChanged    = "sources_changed"   // une source ajoutée, changée ou retirée sur le PC : relire /v1/sources
	HomeChanged       = "home_changed"      // un favori de l'accueil changé sur le PC : relire /v1/home
	ProfilesChanged   = "profiles_changed"  // la liste des profils a changé sur le PC : refaire POST /v1/profiles
	LookChanged       = "look_changed"      // la personnalisation a changé sur le PC : refaire POST /v1/look
	WatchlistChanged  = "watchlist_changed" // « À voir » a changé sur le PC : refaire POST /v1/watchlist
	PCSleeping        = "pc_sleeping"
	PCStopping        = "pc_stopping"
)

// Event dit seulement ce qui a changé ; l'appli relit ensuite cette partie par l'API.
type Event struct {
	Seq    int64  `json:"seq"`
	Type   string `json:"type"`
	Time   int64  `json:"time"`
	Folder string `json:"folder,omitempty"`
	Code   string `json:"code,omitempty"`
	Epoch  string `json:"epoch,omitempty"`
	Paused *bool  `json:"paused,omitempty"`
}

const (
	kept   = 256 // événements gardés pour le rattrapage
	buffer = 64
)

// Sub est l'abonnement d'un téléphone. C est fermé si le téléphone ne suit plus (il se reconnecte et rattrape).
type Sub struct{ C chan Event }

// Hub numérote et distribue les événements.
type Hub struct {
	mu   sync.Mutex
	seq  int64
	from int64 // numéro à partir duquel tout est encore gardé
	ring []Event
	subs map[*Sub]struct{}
}

// NewHub reprend la numérotation après seq.
func NewHub(seq int64) *Hub {
	return &Hub{seq: seq, from: seq, subs: map[*Sub]struct{}{}}
}

// Seq est le dernier numéro donné.
func (h *Hub) Seq() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seq
}

// Publish numérote l'événement et l'envoie à tout le monde, sans jamais attendre un téléphone lent.
func (h *Hub) Publish(e Event) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	e.Seq, e.Time = h.seq, time.Now().UnixMilli()
	h.ring = append(h.ring, e)
	if len(h.ring) > kept {
		h.from = h.ring[0].Seq
		h.ring = append(h.ring[:0], h.ring[1:]...)
	}
	for s := range h.subs {
		select {
		case s.C <- e:
		default:
			delete(h.subs, s)
			close(s.C)
		}
	}
	return h.seq
}

// Subscribe abonne un téléphone. missed : événements après since ; ok est faux si certains sont perdus (tout relire).
// since < 0 : pas de rattrapage demandé.
func (h *Hub) Subscribe(since int64) (s *Sub, seq int64, missed []Event, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s = &Sub{C: make(chan Event, buffer)}
	h.subs[s] = struct{}{}
	if since < 0 {
		return s, h.seq, nil, true
	}
	if since < h.from || since > h.seq {
		return s, h.seq, nil, false
	}
	for _, e := range h.ring {
		if e.Seq > since {
			missed = append(missed, e)
		}
	}
	return s, h.seq, missed, true
}

// Unsubscribe retire un abonnement (sans effet s'il l'est déjà).
func (h *Hub) Unsubscribe(s *Sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		close(s.C)
	}
}

// Listeners est le nombre de téléphones à l'écoute.
func (h *Hub) Listeners() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}
