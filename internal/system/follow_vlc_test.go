package system

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// fakeVLC imite la page de commande de VLC : une position qui avance, une durée qui peut rester inconnue (HLS), le saut.
type fakeVLC struct {
	mu     sync.Mutex
	at     float64
	length float64
	seeks  []string
}

func (f *fakeVLC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if _, pw, _ := r.BasicAuth(); pw != "mot" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Query().Get("command") == "seek" {
		f.seeks = append(f.seeks, r.URL.Query().Get("val"))
		f.at = 600
	}
	f.at += 10
	_ = json.NewEncoder(w).Encode(map[string]any{"time": f.at, "length": f.length, "state": "playing"})
}

func followFake(t *testing.T, f *fakeVLC, start float64, polls int) ([][2]float64, *fakeVLC) {
	t.Helper()
	s := httptest.NewServer(f)
	defer s.Close()
	var mu sync.Mutex
	var got [][2]float64
	ended := make(chan struct{})
	done := make(chan struct{})
	p := Play{Start: start, Progress: func(pos, dur float64) { mu.Lock(); got = append(got, [2]float64{pos, dur}); mu.Unlock() }}
	go func() { askVLC(s.URL+"/requests/status.json", "mot", p, ended, 5*time.Millisecond); close(done) }()
	time.Sleep(time.Duration(polls) * 5 * time.Millisecond)
	close(ended)
	<-done
	return got, f
}

// Une vidéo HLS dont VLC ne donne pas la durée : la position est notée quand même, à la fermeture de VLC.
func TestFollowVLCUnknownLength(t *testing.T) {
	got, _ := followFake(t, &fakeVLC{length: -1}, 0, 10)
	if len(got) == 0 || got[len(got)-1][0] <= 0 || got[len(got)-1][1] != 0 {
		t.Fatalf("relevés : %v", got)
	}
}

// Reprendre : VLC n'a pas commencé à l'endroit demandé, il y est envoyé ; la durée connue est notée.
func TestFollowVLCSeeksToStart(t *testing.T) {
	got, f := followFake(t, &fakeVLC{length: 5000}, 2100, 10)
	if len(f.seeks) != 1 || f.seeks[0] != "2100" {
		t.Fatalf("sauts : %v", f.seeks)
	}
	if last := got[len(got)-1]; last[0] < 600 || last[1] != 5000 {
		t.Fatalf("relevés : %v", got)
	}
}

// Déjà au bon endroit (--start-time) : pas de saut.
func TestFollowVLCPlaced(t *testing.T) {
	_, f := followFake(t, &fakeVLC{at: 2095, length: 5000}, 2100, 5)
	if len(f.seeks) != 0 {
		t.Fatalf("sauts : %v", f.seeks)
	}
}

// Les options données à VLC : sa page de commande, sur ce PC seulement, avec un mot de passe. Rien si personne n'attend.
func TestFollowVLCArgs(t *testing.T) {
	if a := followVLC(Play{}, nil); a != nil {
		t.Fatalf("sans suivi : %v", a)
	}
	ended := make(chan struct{})
	defer close(ended)
	a := followVLC(Play{Progress: func(float64, float64) {}}, ended)
	if len(a) != 4 || a[0] != "--extraintf=http" || a[1] != "--http-host=127.0.0.1" || len(a[3]) < len("--http-password=")+10 {
		t.Fatalf("options : %v", a)
	}
}
