package titles

import "testing"

func TestNoms(t *testing.T) {
	for _, c := range []struct {
		path, title     string
		year, s, e      int
		series, release bool
	}{
		// Mêmes exemples que l'appli.
		{"Spider-Man.Brand.New.Day.2026.BLURAY.1080p.BluRay.x264.AAC5.1-[YTS.MX].mp4", "Spider-Man Brand New Day", 2026, 0, 0, false, true},
		{"The.Office.US.S02E05.720p.WEB-DL.x265-GROUP.mkv", "The Office US", 0, 2, 5, true, true},
		{"Blade Runner 2049 (2017) [2160p] HDR.mkv", "Blade Runner 2049", 2017, 0, 0, false, true},
		{"dark_1x03_multi_vff.mkv", "dark", 0, 1, 3, true, true},
		{"Le.Fabuleux.Destin.d.Amélie.Poulain.2001.FRENCH.1080p.mkv", "Le Fabuleux Destin d Amélie Poulain", 2001, 0, 0, false, true},
		{"[SubsPlease] Yomi no Tsugai - 05 (1080p) [A1B2C3D4].mkv", "Yomi no Tsugai", 0, 1, 5, true, true},
		{"[Erai-raws] Tsue to Tsurugi no Wistoria 2nd Season - 05 [1080p CR WEB-DL AVC AAC][MultiSub][ABCD].mkv", "Tsue to Tsurugi no Wistoria", 0, 2, 5, true, true},
		{"[ASW] Kaiju No. 8 S2 - 03 [1080p HEVC x265 10Bit][AAC].mkv", "Kaiju No 8", 0, 2, 3, true, true},
		{"One Piece - 1120 [1080p].mkv", "One Piece", 0, 1, 1120, true, false},
		{"Frieren Episode 7 VOSTFR.mp4", "Frieren", 0, 1, 7, true, true},
		{"[Judas] Dandadan - 12v2.mkv", "Dandadan", 0, 1, 12, true, true},
		{"Spider-Man - Into the Spider-Verse 2018 1080p.mkv", "Spider-Man - Into the Spider-Verse", 2018, 0, 0, false, true},
		{"Some Film - 2019 1080p.mkv", "Some Film", 2019, 0, 0, false, true},
		{"Le Cabinet du docteur Caligari (1919).mkv", "Le Cabinet du docteur Caligari", 1919, 0, 0, false, true},
		{"1917 (2019).mkv", "1917", 2019, 0, 0, false, true},
		// Mots courants dans les noms de fichiers, mais aussi dans de vrais titres.
		{"The.English.Patient.1996.1080p.mkv", "The English Patient", 1996, 0, 0, false, true},
		{"A Complete Unknown 2024 MULTi 2160p.mkv", "A Complete Unknown", 2024, 0, 0, false, true},
		{"Sintel FRENCH WEB.mkv", "Sintel", 0, 0, 0, false, false},
		{"2012.mkv", "2012", 0, 0, 0, false, false},
		{"Oppenheimer.2023.MULTi.VFQ.HDR.DV.2160p.UHD.BluRay.DTS-HD.MA.5.1.x265-GROUPE.fit.mkv", "Oppenheimer", 2023, 0, 0, false, true},
		// Le titre est dans le dossier.
		{"Dark (2017)/Saison 1/S01E02.mkv", "Dark", 2017, 1, 2, true, false},
		{"Dark/S01E02 - Mensonges.mkv", "Dark", 0, 1, 2, true, false},
		// Vidéos personnelles : le nom reste entier.
		{"Vacances 2019 à la mer.mp4", "Vacances 2019 à la mer", 0, 0, 0, false, false},
		{"VID_20230714_153012.mp4", "VID 20230714 153012", 0, 0, 0, false, false},
	} {
		g := Parse(c.path)
		if g.Title != c.title || g.Year != c.year || g.Season != c.s || g.Episode != c.e || g.Series != c.series || g.release != c.release {
			t.Errorf("%s\n  lu      %v série %v sortie %v\n  attendu %s (%d) S%02dE%02d %v %v", c.path, g, g.Series, g.release, c.title, c.year, c.s, c.e, c.series, c.release)
		}
	}
}

func TestMemeSerie(t *testing.T) {
	if a, b := Parse("Dark.S01E01.mkv").Key, Parse("DARK S02E03 1080p.mkv").Key; a != b {
		t.Error(a, b)
	}
}
