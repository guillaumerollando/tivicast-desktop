package system

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLecteurs(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_DATA_DIRS", t.TempDir())
	apps := filepath.Join(data, "applications")
	_ = os.MkdirAll(apps, 0o755)
	put := func(id, body string) {
		if err := os.WriteFile(filepath.Join(apps, id), []byte("[Desktop Entry]\n"+body+"\n[Desktop Action x]\nName=Autre\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("montage.desktop", "Name=Montage\nExec=montage %F\nCategories=AudioVideo;Video;AudioVideoEditing;\nMimeType=video/x-matroska;video/mp4;")
	put("un.desktop", "Name=Alpha\nExec=alpha %f\nCategories=AudioVideo;Player;\nMimeType=video/x-matroska;")
	put("deux.desktop", "Name=Bravo\nExec=bravo %U\nCategories=AudioVideo;Player;\nMimeType=video/mp4;")
	put("musique.desktop", "Name=Musique\nExec=m\nCategories=AudioVideo;Player;\nMimeType=audio/mpeg;")
	list := []launcher{}
	for _, l := range launchers() { // sans les lecteurs vraiment installés sur cette machine
		if l.ID == "un.desktop" || l.ID == "deux.desktop" || l.ID == "montage.desktop" || l.ID == "musique.desktop" {
			list = append(list, l)
		}
	}
	if len(list) != 2 || list[0].Name != "Alpha" || list[1].Name != "Bravo" {
		t.Fatal(list)
	}
	for _, c := range []struct{ id, mkv, mp4, want string }{
		{"", "montage.desktop", "deux.desktop", "Bravo"}, // le bureau propose un montage : le lecteur des MP4 prend la suite
		{"", "montage.desktop", "", "Alpha"},
		{"", "un.desktop", "deux.desktop", "Alpha"},
		{"deux.desktop", "un.desktop", "", "Bravo"},
		{"parti.desktop", "", "", "Alpha"},
	} {
		l, ok := choose(list, c.id, "video/x-matroska", func(m string) string {
			if m == "video/mp4" {
				return c.mp4
			}
			return c.mkv
		})
		if !ok || l.Name != c.want {
			t.Errorf("%+v : %s", c, l.Name)
		}
	}
	if _, ok := choose(nil, "", "video/mp4", func(string) string { return "" }); ok {
		t.Error("lecteur inventé")
	}
}

func TestCommande(t *testing.T) {
	f := "/films/L'été à 100% $(x).mkv"
	for line, want := range map[string][]string{
		"/snap/bin/vlc --started-from-file %U":     {"/snap/bin/vlc", "--started-from-file", "file:///films/L%27%C3%A9t%C3%A9%20%C3%A0%20100%25%20$%28x%29.mkv"},
		`"/opt/Mon lecteur/lire" --titre="a b" %f`: {"/opt/Mon lecteur/lire", "--titre=a b", f},
		"lire %i %c": {"lire", f},
	} {
		if got := command(line, f); !reflect.DeepEqual(got, want) {
			t.Errorf("%q\n%q", got, want)
		}
	}
}

func TestLecteurReconnu(t *testing.T) {
	for name, want := range map[string]bool{`C:\Program Files\VideoLAN\VLC\vlc.exe`: true, "Microsoft.ZuneMusic_8wekyb3d8bbwe!Microsoft.ZuneMusic": true,
		"Lecteur multimédia": true, "IINA.app": true, "": false, `C:\Program Files\FilmCraft\filmcraft.exe`: false, "Adobe Premiere Pro": false,
		"DaVinci Resolve.app": false, "Clipchamp": false, "iMovie.app": false, "Photos": false} {
		if isPlayer(name) != want {
			t.Error(name)
		}
	}
}
