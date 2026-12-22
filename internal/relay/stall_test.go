package relay

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Un serveur qui se tait au milieu d'un morceau, ou ne répond pas : le relais redemande la suite sur une nouvelle connexion,
// et sinon coupe, pour que VLC passe à la suite au lieu de rester figé (vu après un saut lointain dans un film d'Arte).
func TestServeurQuiSeTait(t *testing.T) {
	old := stall
	stall = 300 * time.Millisecond
	defer func() { stall = old }()
	data := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // 1 Mo
	var hits atomic.Int32
	mode := ""
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		n := hits.Add(1)
		switch {
		case mode == "muet" && n == 1:
			<-q.Context().Done() // aucune réponse
			return
		case mode == "coupe" && n == 1:
			http.ServeContent(w, q, "m.m4s", far2, &silent{bytes.NewReader(data), 300000, q.Context().Done()})
			return
		case mode == "toujours":
			w.Header().Set("Content-Length", "1048576")
			w.WriteHeader(200)
			w.Write(data[:300000])
			w.(http.Flusher).Flush()
			<-q.Context().Done()
			return
		}
		http.ServeContent(w, q, "m.m4s", far2, bytes.NewReader(data))
	}))
	defer far.Close()
	r := &Relay{}
	start, _ := r.Open(far.URL+"/l.m3u8", nil, true)
	seg := strings.TrimSuffix(start, "chaine.m3u8") + "http/" + strings.TrimPrefix(far.URL, "http://") + "/m.m4s"
	for _, c := range []struct{ mode, rq, want string }{
		{"coupe", "", string(data)},
		{"coupe", "bytes=100-", string(data[100:])},
		{"muet", "", string(data)},
	} {
		mode = c.mode
		hits.Store(0)
		code, b := get(t, seg, map[string]string{"Range": c.rq})
		if code/100 != 2 || b != c.want || hits.Load() != 2 {
			t.Errorf("%s %q : %d, %d octets sur %d, %d demandes", c.mode, c.rq, code, len(b), len(c.want), hits.Load())
		}
	}
	// Le serveur ne répond jamais en entier : le lecteur reçoit une erreur en peu de temps, pas une attente sans fin.
	mode = "toujours"
	t0 := time.Now()
	res, err := http.Get(seg)
	if err == nil {
		_, err = io.ReadAll(res.Body)
		res.Body.Close()
	}
	if err == nil || time.Since(t0) > 5*stall {
		t.Errorf("morceau incomplet servi sans erreur (%v) ou trop tard (%v)", err, time.Since(t0))
	}
}

// Un lecteur qui lit lentement (une télé dont la mémoire est pleine) ne fait pas tenir le serveur pour muet.
func TestLecteurLent(t *testing.T) {
	old := stall
	stall = 200 * time.Millisecond
	defer func() { stall = old }()
	data := bytes.Repeat([]byte("x"), 32<<20)
	var hits atomic.Int32
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		http.ServeContent(w, q, "film.mp4", far2, bytes.NewReader(data))
	}))
	defer far.Close()
	r := &Relay{}
	start, _ := r.Open(far.URL+"/l.m3u8", nil, false)
	res, err := http.Get(strings.TrimSuffix(start, "chaine.m3u8") + "http/" + strings.TrimPrefix(far.URL, "http://") + "/film.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	time.Sleep(4 * stall)
	b, err := io.ReadAll(res.Body)
	if err != nil || len(b) != len(data) || hits.Load() != 1 {
		t.Errorf("%v, %d octets, %d demandes", err, len(b), hits.Load())
	}
}

// silent se tait après « left » octets, jusqu'à la fin de la requête.
type silent struct {
	*bytes.Reader
	left int
	done <-chan struct{}
}

func (s *silent) Read(p []byte) (int, error) {
	if s.left <= 0 {
		<-s.done
		return 0, io.ErrUnexpectedEOF
	}
	p = p[:min(len(p), s.left)]
	n, err := s.Reader.Read(p)
	s.left -= n
	return n, err
}
