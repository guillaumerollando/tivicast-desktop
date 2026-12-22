package subs

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// Store sert à la télé les sous-titres choisis pour la vidéo en cours, déjà décalés : /t/{jeton}/{version}/subtitles.srt
// (DLNA) ou .vtt (Google Cast). Une nouvelle version à chaque changement : la télé ne garde pas l'ancienne en cache.
type Store struct {
	mu    sync.Mutex
	token string
	ver   int
	cues  []Cue
	shift int64
}

// Set choisit les sous-titres (aucun : nil) et leur décalage, et rend leurs chemins, vides s'il n'y en a pas.
func (s *Store) Set(cues []Cue, shift int64) (srt, vtt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		s.token = hex.EncodeToString(b)
	}
	s.ver++
	s.cues, s.shift = cues, shift
	if len(cues) == 0 {
		return "", ""
	}
	base := "/t/" + s.token + "/" + strconv.Itoa(s.ver) + "/subtitles"
	return base + ".srt", base + ".vtt"
}

// Current rend les sous-titres en cours, en SRT ou en WebVTT ; nil s'il n'y en a pas.
func (s *Store) Current(vtt bool) []byte {
	s.mu.Lock()
	cues, shift := s.cues, s.shift
	s.mu.Unlock()
	if len(cues) == 0 {
		return nil
	}
	if vtt {
		return VTT(cues, shift)
	}
	return SRT(cues, shift)
}

// ServeHTTP répond à la télé.
func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/t/"), "/")
	s.mu.Lock()
	ok := len(parts) == 3 && s.token != "" && parts[0] == s.token && parts[1] == strconv.Itoa(s.ver)
	s.mu.Unlock()
	if !ok || r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		http.NotFound(w, r)
		return
	}
	Serve(w, r, s.Current(strings.HasSuffix(parts[2], ".vtt")), strings.HasSuffix(parts[2], ".vtt"))
}

// Serve envoie des sous-titres, avec les en-têtes que le lecteur Google Cast exige.
func Serve(w http.ResponseWriter, r *http.Request, b []byte, vtt bool) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "*")
	h.Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if b == nil {
		http.NotFound(w, r)
		return
	}
	if vtt {
		h.Set("Content-Type", "text/vtt; charset=utf-8")
	} else {
		h.Set("Content-Type", "text/srt; charset=utf-8")
	}
	h.Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(b)
	}
}
