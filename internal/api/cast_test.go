package api

import "testing"

// Le téléphone reçoit de quoi reprendre la vidéo lui-même, jamais une adresse (celle d'un abonnement a un mot de passe).
func TestCleCommuneDeLaTele(t *testing.T) {
	for key, want := range map[string]string{
		"pc:iS-hWV4Rmfh_9OS48Ufcxb":            "pc:iS-hWV4Rmfh_9OS48Ufcxb",
		"smb:192.168.1.5:445/Films/Dune.mkv":   "smb:192.168.1.5:445/Films/Dune.mkv",
		"http://abo.example/movie/u/mdp/1.mkv": "",
		"https://exemple.org/video.m3u8":       "",
		"":                                     "",
	} {
		if got := sharedKey(key); got != want {
			t.Errorf("sharedKey(%q) = %q, attendu %q", key, got, want)
		}
	}
}
