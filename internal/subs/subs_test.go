package subs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/inside"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

func TestFormats(t *testing.T) {
	srt := "1\r\n00:00:01,000 --> 00:00:02,500\r\nBonjour <font color=red>toi</font>\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\n<i>Salut</i>\r\n"
	vtt := "WEBVTT\n\nNOTE x\n\n00:01.000 --> 00:02.500 align:start\nBonjour <c.yellow>toi</c>\n\n00:00:03.000 --> 00:00:04.000\n<i>Salut</i>\n"
	ass := "[Script Info]\nTitle: x\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:03.00,0:00:04.00,Default,,0,0,0,,<i>Salut</i>\nDialogue: 0,0:00:01.00,0:00:02.50,Default,,0,0,0,,{\\an8}Bonjour, toi\n"
	ttml := `<?xml version="1.0"?><tt xmlns="http://www.w3.org/ns/ttml"><body><div><p begin="00:00:01.000" end="00:00:02.500">Bonjour<br/>toi</p><p begin="3s" dur="1s">Salut</p></div></body></tt>`
	for name, in := range map[string]string{"srt": srt, "vtt": vtt, "ass": ass, "ttml": ttml} {
		c := Parse([]byte(in))
		if len(c) != 2 || c[0].Start != 1000 || c[0].End != 2500 || c[1].Start != 3000 || c[1].End != 4000 || !strings.HasPrefix(c[0].Text, "Bonjour") {
			t.Errorf("%s : %+v", name, c)
		}
	}
	if c := Parse([]byte(vtt)); c[0].Text != "Bonjour toi" || c[1].Text != "<i>Salut</i>" {
		t.Errorf("balises : %q %q", c[0].Text, c[1].Text)
	}
	if c := Parse([]byte("1\n00:00:01,000 --> 00:00:02,000\nD\xe9j\xe0\n")); c[0].Text != "Déjà" {
		t.Errorf("Windows-1252 : %q", c[0].Text)
	}
}

func TestShift(t *testing.T) {
	c := Parse([]byte("1\n00:00:00,500 --> 00:00:01,000\nA\n\n2\n00:00:02,000 --> 00:00:03,000\nB\n"))
	if s := string(SRT(c, -1500)); s != "\uFEFF1\n00:00:00,500 --> 00:00:01,500\nB\n\n" {
		t.Errorf("SRT : %q", s)
	}
	if s := string(VTT(c, 1000)); !strings.Contains(s, "00:00:01.500 --> 00:00:02.000\nA") || !strings.HasPrefix(s, "WEBVTT") {
		t.Errorf("VTT : %q", s)
	}
}

func TestNorm(t *testing.T) {
	for in, want := range map[string]string{"fre": "fr", "fra": "fr", "eng": "en", "ger": "de", "pob": "pt-BR", "spa": "es", "jpn": "ja", "und": "", "pt-BR": "pt-BR", "zh-TW": "zh-TW"} {
		if got := Norm(in); got != want {
			t.Errorf("%s : %s, pas %s", in, got, want)
		}
	}
}

func TestFind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/catalog/series/"):
			w.Write([]byte(`{"metas":[{"id":"tt0000001","name":"Autre chose"},{"imdb_id":"tt0903747","name":"Breaking Bad","releaseInfo":"2008-2013"}]}`))
		case strings.HasPrefix(r.URL.Path, "/catalog/"):
			w.Write([]byte(`{"metas":[]}`))
		case strings.HasPrefix(r.URL.Path, "/subtitles/series/tt0903747:1:2/"):
			w.Write([]byte(`{"subtitles":[{"url":"https://x/1","lang":"eng"},{"url":"https://x/2","lang":"fre"},{"url":"https://x/3","lang":"fre"},{"url":"https://x/4","lang":"fre"},{"url":"https://x/5","lang":"fre"},{"url":"http://x/6","lang":"spa"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := &Finder{Cinemeta: srv.URL, Kitsu: srv.URL, OpenSubtitles: srv.URL}
	got, err := f.Find(context.Background(), "Séries/Breaking.Bad.S01E02.720p.mkv", 1234, []string{"fr", "en"})
	if err != nil || len(got) != 4 || got[0].URL != "https://x/2" || got[2].URL != "https://x/4" || got[3].Lang != "eng" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestSkips(t *testing.T) {
	f := &Finder{}
	ch := []inside.Chapter{{Start: 0, End: 90, Name: "Opening"}, {Start: 90, Name: "Partie A"}, {Start: 1300, Name: "Ending"}, {Start: 1400, Name: "Aperçu"}}
	s := f.Skips(context.Background(), ch, titles.Guess{}, 0)
	if len(s) != 3 || s[0] != (Segment{"intro", 0, 90}) || s[1] != (Segment{"credits", 1300, 1400}) || s[2] != (Segment{"recap", 1400, 0}) {
		t.Fatalf("%+v", s)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/catalog/series/"):
			w.Write([]byte(`{"metas":[{"imdb_id":"tt0903747","name":"Breaking Bad"}]}`))
		case r.URL.Path == "/v2/media" && r.URL.Query().Get("imdb_id") == "tt0903747" && r.URL.Query().Get("episode") == "2":
			w.Write([]byte(`{"intro":[{"start_ms":30000,"end_ms":95000}],"credits":[{"start_ms":2500000,"end_ms":null}]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	f = &Finder{Cinemeta: srv.URL, Kitsu: srv.URL, IntroDB: srv.URL}
	s = f.Skips(context.Background(), nil, titles.Parse("Breaking.Bad.S01E02.mkv"), 2700)
	if len(s) != 2 || s[0] != (Segment{"intro", 30, 95}) || s[1] != (Segment{"credits", 2500, 0}) {
		t.Fatalf("TheIntroDB : %+v", s)
	}
}
