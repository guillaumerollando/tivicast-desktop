package main

import (
	"testing"

	"github.com/rollandostudio/tivicast-desktop/internal/control"
)

// Clé avant la liste, clé après la liste, liste redonnée : une seule vidéo proposée, et rien pour la page suivante.
func TestListeFabriqueeDansLaPage(t *testing.T) {
	const list, frame, key = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\ndata:,x\n", "https://lecteur.test/e/1", "00112233445566778899aabbccddeeff"
	answer := control.InlineFound{URL: "http://127.0.0.1:9/x/A/master.m3u8", Dur: 60, Q: 2, H: 720}

	// Clé d'abord : rien à demander ; la liste arrive : demandée avec la clé.
	var f inlineFeed
	if f.setKey(key) != nil {
		t.Fatal("clé seule demandée")
	}
	a := f.list(list, frame, "UA")
	if a == nil || a.q.Key != key || a.q.Frame != frame || f.list(list, frame, "UA") != nil {
		t.Fatal("liste après la clé", a)
	}
	if !f.got(a, answer, "Le film") || len(f.found) != 1 || f.found[0].Label != "Le film" || f.found[0].Host != "lecteur.test" || !f.found[0].HLS {
		t.Fatal(f.found)
	}
	if f.list(list, frame, "UA") != nil || f.setKey("ffeeddccbbaa99887766554433221100") != nil {
		t.Error("liste déjà proposée redemandée")
	}

	// Liste d'abord, sans clé (le programme répond « clé attendue ») ; la clé arrive après : la liste est reprise.
	f = inlineFeed{}
	if a = f.list(list, frame, ""); a == nil || a.q.Key != "" {
		t.Fatal("liste sans clé")
	}
	b := f.setKey(key)
	if b == nil || b.q.Key != key || b.q.Text != list {
		t.Fatal("clé après la liste", b)
	}
	if !f.got(b, answer, "") || f.got(a, answer, "") || len(f.found) != 1 || f.found[0].Label != "lecteur.test" {
		t.Error("doublon", f.found)
	}
	if got := f.with([]webFound{{URL: "https://cdn.test/v.mp4"}}); len(got) != 2 || got[0].URL != answer.URL {
		t.Error(got)
	}

	// Réponse tardive pour la page d'avant : ignorée.
	c := f.list(list+"#x\n", frame, "")
	f.reset()
	if f.got(c, answer, "") || len(f.found) != 0 {
		t.Error("page d'avant")
	}
	if f.list("pas une liste", frame, "") != nil || f.list(list, "blob:x", "") != nil || f.setKey("XYZ") != nil {
		t.Error("refus")
	}
}

func TestTailleDesMessages(t *testing.T) {
	big := make([]byte, 200<<10)
	if messageSize(`{"do":"found"` + string(big)) || !messageSize(`{"do":"inline"`+string(big)) || messageSize(`{"do":"inline"`+string(make([]byte, 7<<20))) {
		t.Error("tailles")
	}
	m := countBlocked(nil, "https://www.pub.test/x")
	m2 := countBlocked(m, "https://pub.test/y")
	if m["pub.test"] != 1 || m2["pub.test"] != 2 {
		t.Error(m, m2)
	}
}
