// Package config : ce que le programme retient d'une fois sur l'autre (dossiers, appareils reliés, réglages).
package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// Folder est un dossier partagé.
type Folder struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Name string `json:"name"`
}

// Device est un téléphone relié. Sa clé n'est gardée que hachée.
type Device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Platform  string `json:"platform,omitempty"`
	InstallID string `json:"installId,omitempty"`
	KeyHash   string `json:"keyHash"`
	Created   int64  `json:"created"`
	LastSeen  int64  `json:"lastSeen"`
}

// TV est une télé de la maison. Location et Cast disent où la joindre (DLNA, Google Cast).
type TV struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location,omitempty"`
	Cast     string `json:"cast,omitempty"`
}

// Data est le contenu de config.json.
type Data struct {
	PCID      string   `json:"pcId"`
	Name      string   `json:"name"`
	Lang      string   `json:"lang,omitempty"`
	APIPort   int      `json:"apiPort"`
	VideoPort int      `json:"videoPort"`
	Paused    bool     `json:"paused"`
	Folders   []Folder `json:"folders"`
	Devices   []Device `json:"devices"`
	// AutostartSet : le lancement avec la session a déjà été réglé une fois (on ne le remet pas si on l'a coupé).
	AutostartSet bool `json:"autostartSet"`
	// NoTitles : pas d'affiches ni de résumés, donc aucune demande à TMDB.
	NoTitles bool `json:"noTitles,omitempty"`
	// FreeFilms : les films libres (domaine public) sur l'accueil ; coupés tant qu'on ne les a pas demandés.
	FreeFilms bool `json:"freeFilms,omitempty"`
	// NoEmbedSubs : ne pas intégrer les sous-titres aux vidéos MP4 envoyées à une télé DLNA (intégrés par défaut, comme le
	// réglage « Sous-titres intégrés » du téléphone).
	NoEmbedSubs bool `json:"noEmbedSubs,omitempty"`
	// SmoothSlides : l'album part à la télé comme une seule vidéo en direct, avec un fondu entre les photos (réglage
	// expérimental « Diaporama fluide » du téléphone, désactivé par défaut comme lui ; il faut le FFmpeg de l'Ambiance).
	SmoothSlides bool `json:"smoothSlides,omitempty"`
	// Accent et Oled : la couleur de la fenêtre et le noir intégral, réservés au pack soutien comme sur le téléphone
	// (Look.kt) ; sans le pack, ils restent gardés mais la fenêtre reprend l'ambre d'origine.
	Accent string `json:"accent,omitempty"`
	Oled   bool   `json:"oled,omitempty"`
	// LookAt : quand la couleur ou le noir intégral ont été choisis (millisecondes), ici ou sur un téléphone relié (look.go).
	LookAt int64 `json:"lookAt,omitempty"`
	// Player : le lecteur vidéo choisi. Vide : Tivicast en trouve un.
	Player string `json:"player,omitempty"`
	// TV : la télé choisie dans la fenêtre. Vide : les vidéos se lisent sur ce PC.
	TV TV `json:"tv,omitzero"`
	// SlowDraw : la carte graphique de ce PC ne sait pas dessiner la fenêtre, le processeur s'en charge (Linux).
	SlowDraw bool `json:"slowDraw,omitempty"`
}

// Store garde la configuration et l'écrit à chaque changement.
type Store struct {
	mu   sync.Mutex
	dir  string
	data Data
}

// DefaultDir est le dossier de données de l'utilisateur, sans droits particuliers.
func DefaultDir() (string, error) {
	if runtime.GOOS == "linux" {
		if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
			return filepath.Join(d, "tivicast-desktop"), nil
		}
		home, err := os.UserHomeDir()
		return filepath.Join(home, ".local", "share", "tivicast-desktop"), err
	}
	if runtime.GOOS == "windows" {
		// Dossier local, pas « itinérant » : le catalogue et le certificat sont propres à ce PC.
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "Tivicast"), nil
		}
	}
	d, err := os.UserConfigDir()
	return filepath.Join(d, "Tivicast"), err
}

// Open lit la configuration, ou en crée une neuve.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	b, err := os.ReadFile(s.path())
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.data); err != nil {
			// Illisible : on la met de côté plutôt que de l'écraser, et on repart de zéro.
			_ = os.Rename(s.path(), s.path()+".illisible")
			s.data = Data{}
		}
	}
	if s.data.PCID == "" {
		// Sert aussi de nom d'hôte sur le réseau : chiffres et lettres simples seulement.
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		s.data.PCID = hex.EncodeToString(b)
	}
	if s.data.Name == "" {
		s.data.Name, _ = os.Hostname()
		if s.data.Name == "" {
			s.data.Name = "PC"
		}
	}
	return s, s.save()
}

func (s *Store) path() string { return filepath.Join(s.dir, "config.json") }

// Dir est le dossier de données.
func (s *Store) Dir() string { return s.dir }

// Get rend une copie de la configuration.
func (s *Store) Get() Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data
	d.Folders = append([]Folder(nil), d.Folders...)
	d.Devices = append([]Device(nil), d.Devices...)
	return d
}

// Update modifie la configuration et l'écrit. Si fn rend une erreur, rien ne change.
func (s *Store) Update(fn func(*Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.data
	d := s.data
	d.Folders = append([]Folder(nil), d.Folders...)
	d.Devices = append([]Device(nil), d.Devices...)
	if err := fn(&d); err != nil {
		return err
	}
	s.data = d
	if err := s.save(); err != nil {
		s.data = old
		return err
	}
	return nil
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(s.path(), b)
}

// WriteFile écrit un fichier d'un coup (fichier temporaire puis renommage), lisible par l'utilisateur seul.
func WriteFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // créé en 0600
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("écriture de %s : %w", filepath.Base(path), err)
	}
	return nil
}

// RandomID rend n octets aléatoires, écrits pour une adresse web.
func RandomID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // ne rend jamais d'erreur
	return base64.RawURLEncoding.EncodeToString(b)
}
