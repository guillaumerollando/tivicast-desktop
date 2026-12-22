package ambiance

import "testing"

// Sans le pack soutien, comme sur le téléphone : ce qui part sur la télé est une idée toute faite (l'heure affichée),
// les ambiances gardées, radios et musique sont refusées ; les choix gardés reviennent avec le pack.
func TestSansPack(t *testing.T) {
	pack := false
	s := New(Deps{DataDir: t.TempDir(), Pack: func() bool { return pack }})
	defer s.Close()
	s.Update(func(st *Settings) { st.Theme, st.Mood, st.Clock, st.Seconds = "MINE", "NONE", false, 10 })
	got := s.Effective()
	if i := Ideas[0]; got.Theme != i.Theme || got.Mood != i.Mood || got.Seconds != i.Seconds || !got.Clock || !sameSet(got.Viz, i.Viz) {
		t.Fatalf("pas la première idée : %+v", got)
	}
	// Une idée choisie reste celle-là.
	i := Ideas[3]
	s.Update(func(st *Settings) { st.Theme, st.Mood = i.Theme, i.Mood })
	if got := s.Effective(); got.Theme != i.Theme || got.Mood != i.Mood || got.Seconds != i.Seconds || !got.Clock {
		t.Fatalf("idée perdue : %+v", got)
	}
	if s.SavePreset("x") || s.PickRadio(Station{Name: "r", URL: "http://r.test/"}) || s.AddMusic([]Track{{Path: "/a.mp3"}}) {
		t.Fatal("accepté sans le pack")
	}
	if len(s.Settings().Presets) != 0 || len(s.Settings().Radios) != 0 || len(s.Settings().Music) != 0 {
		t.Fatal("gardé sans le pack")
	}
	pack = true
	s.Update(func(st *Settings) { st.Theme, st.Mood, st.Clock, st.Seconds = "MINE", "NONE", false, 10 })
	if got := s.Effective(); got.Theme != "MINE" || got.Clock || got.Seconds != 10 {
		t.Fatalf("réglages pas suivis avec le pack : %+v", got)
	}
	if !s.SavePreset("x") || len(s.Settings().Presets) != 1 {
		t.Fatal("pas gardée avec le pack")
	}
	id := s.Settings().Presets[0].ID
	pack = false
	if s.ApplyPreset(id) || s.CustomizePreset(id, "y", "", 0) {
		t.Fatal("ambiance gardée utilisée sans le pack")
	}
	if len(s.Settings().Presets) != 1 {
		t.Fatal("ambiance gardée effacée en refermant le pack")
	}
}
