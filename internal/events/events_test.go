package events

import "testing"

func TestRattrapage(t *testing.T) {
	h := NewHub(100)
	for range 3 {
		h.Publish(Event{Type: CatalogChanged})
	}
	_, seq, missed, ok := h.Subscribe(101)
	if seq != 103 || !ok || len(missed) != 2 || missed[0].Seq != 102 {
		t.Fatal(seq, ok, missed)
	}
	if _, _, m, ok := h.Subscribe(100); !ok || len(m) != 3 {
		t.Fatal(ok, m)
	}
	if _, _, m, ok := h.Subscribe(103); !ok || len(m) != 0 {
		t.Fatal(ok, m)
	}
	for _, s := range []int64{99, 104, 0} {
		if _, _, _, ok := h.Subscribe(s); ok {
			t.Errorf("since=%d : rattrapage impossible annoncé comme complet", s)
		}
	}
	for range kept {
		h.Publish(Event{Type: CatalogChanged})
	}
	if _, _, _, ok := h.Subscribe(102); ok {
		t.Error("événements perdus non signalés")
	}
	if _, _, m, ok := h.Subscribe(103); !ok || len(m) != kept {
		t.Error("rattrapage au bord :", ok, len(m))
	}
}

func TestTelephoneLent(t *testing.T) {
	h := NewHub(0)
	s, _, _, _ := h.Subscribe(-1)
	for range buffer + 1 {
		h.Publish(Event{Type: CatalogChanged})
	}
	n := 0
	for range s.C {
		n++
	}
	if n != buffer || h.Listeners() != 0 {
		t.Fatal(n, h.Listeners())
	}
	h.Unsubscribe(s)
}
