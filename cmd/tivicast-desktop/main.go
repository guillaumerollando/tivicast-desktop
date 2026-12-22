// tivicast-desktop : le programme qui reste allumé. Il partage les dossiers et tient l'icône près de l'horloge ; la
// fenêtre est un autre programme (tivicast-window), lancé seulement quand on l'ouvre, pour ne rien coûter au repos.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"fyne.io/systray"

	"github.com/rollandostudio/tivicast-desktop/assets"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/control"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
	"github.com/rollandostudio/tivicast-desktop/internal/lang"
	"github.com/rollandostudio/tivicast-desktop/internal/system"
)

func main() {
	dir, err := config.DefaultDir()
	if err != nil {
		fail(err)
	}
	flag.StringVar(&dir, "data", dir, "dossier de données du programme")
	background := flag.Bool("background", false, "démarrer sans ouvrir la fenêtre (lancement avec la session)")
	quit := flag.Bool("quit", false, "arrêter le programme déjà lancé")
	version := flag.Bool("version", false, "afficher la version")
	flag.Parse()
	switch {
	case *version:
		fmt.Println(engine.Version)
		return
	case *quit:
		if err := control.Call(dir, "/api/quit"); err != nil {
			fail(err)
		}
		return
	}
	// Déjà lancé : on montre sa fenêtre.
	path := "/api/show"
	if *background {
		path = "/api/verify"
	}
	if control.Call(dir, path) == nil {
		return
	}
	if err := run(dir, *background); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "Tivicast :", err)
	os.Exit(1)
}

func run(dir string, background bool) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	log := engine.NewLog(dir, nil)
	e, err := engine.Start(engine.Options{Dir: dir, Log: log})
	if err != nil {
		log.Error("démarrage impossible", "err", err)
		return err
	}
	defer e.Close()
	e.TV.Watch = true // pendant que la fenêtre est ouverte, l'état des télés est revu (allumée, éteinte), comme le téléphone
	if def, err := config.DefaultDir(); err == nil && def == dir {
		// Seulement pour le vrai dossier : un moteur d'essai (--data ailleurs) ne remplace pas le lancement automatique.
		if system.Autostart() {
			_ = system.SetAutostart(true) // le programme a pu changer de place depuis
		}
		if err := system.MenuEntry(assets.Icon, dir); err != nil {
			log.Warn("programme absent de la liste des applications", "err", err)
		}
	}
	w := &window{dir: dir, engine: e}
	quit := sync.OnceFunc(systray.Quit)
	srv := &control.Server{Engine: e, Show: w.show, Quit: quit, Tray: system.TrayAvailable}
	if err := srv.Serve(dir); err != nil {
		return err
	}
	defer srv.Close()
	defer w.close()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; quit() }()

	systray.Run(func() {
		tray(e, w, srv, quit)
		if !background {
			w.show()
		}
	}, nil)
	return nil
}

// tray tient l'icône et son menu à jour, seulement quand quelque chose change.
func tray(e *engine.Engine, w *window, srv *control.Server, quit func()) {
	systray.SetOnTapped(w.show)
	status := systray.AddMenuItem("", "")
	status.Disable()
	systray.AddSeparator()
	open := systray.AddMenuItem("", "")
	pair := systray.AddMenuItem("", "")
	pause := systray.AddMenuItem("", "")
	settings := systray.AddMenuItem("", "")
	systray.AddSeparator()
	stop := systray.AddMenuItem("", "")

	go func() {
		last := ""
		// Sous Linux, fyne/systray lance onReady pendant qu'il s'annonce sur D-Bus : une icône donnée dans cet
		// intervalle se perd (image vide de 0 × 0, barre transparente, une fois sur deux ; vu le 2026-12-22). Elle est
		// donc renvoyée toutes les 2 secondes pendant les 30 premières.
		renvois := 15
		for {
			_, changed := e.Changed()
			c := e.Config.Get()
			code := control.Lang(c.Lang)
			t := func(key string, v ...string) string { return lang.Text(code, key, v...) }
			line, icon, action := t("ready"), assets.Tray, t("pause")
			switch {
			case len(c.Folders) == 0 && len(c.Devices) == 0:
				line = t("setup")
			case c.Paused:
				line, icon, action = t("paused"), assets.TrayPaused, t("resume")
			case len(e.Addresses()) == 0:
				line, icon = t("no_network"), assets.TrayPaused
			case system.CheckFirewall() == system.FirewallBlocked:
				line, icon = t("blocked"), assets.TrayPaused
			default:
				if p := e.Media.Playing(); len(p) > 0 {
					line = t("playing", p[0].Title())
				}
			}
			if key := code + line + action; key == last {
				if renvois > 0 {
					systray.SetIcon(icon)
				}
			} else {
				last = key
				systray.SetIcon(icon)
				systray.SetTooltip(t("title") + " – " + line)
				status.SetTitle(line)
				open.SetTitle(t("open"))
				pair.SetTitle(t("addPhone"))
				pause.SetTitle(action)
				settings.SetTitle(t("settings"))
				stop.SetTitle(t("quit"))
				if len(c.Folders) == 0 && len(c.Devices) == 0 {
					pause.Disable()
				} else {
					pause.Enable()
				}
			}
			if renvois > 0 {
				renvois--
				select {
				case <-changed:
				case <-time.After(2 * time.Second):
				}
			} else {
				<-changed
			}
		}
	}()
	go func() {
		for {
			select {
			case <-open.ClickedCh:
				w.show()
			case <-settings.ClickedCh:
				srv.AskSettings()
				w.show()
			case <-pair.ClickedCh:
				if err := e.StartPairing(); err != nil {
					e.Log.Error("relier un téléphone : échec", "err", err)
				}
				w.show()
			case <-pause.ClickedCh:
				if err := e.SetPaused(!e.Config.Get().Paused); err != nil {
					e.Log.Error("pause en échec", "err", err)
				}
			case <-stop.ClickedCh:
				quit()
				return
			}
		}
	}()
}

// window lance la fenêtre et la retrouve si elle est déjà ouverte.
type window struct {
	dir    string
	engine *engine.Engine
	mu     sync.Mutex
	cmd    *exec.Cmd
	closed bool
}

// drawing choisit comment la fenêtre passe ses images à l'écran sous Linux (DMA-BUF : partagées avec la carte). Avec le pilote
// NVIDIA, ce partage donne la vidéo des sites en vert, figée, et fait planter l'image du site prise sous un menu : on fait
// alors comme Wails, sans partage (le défilement est moins fluide, mais tout s'affiche juste). Ailleurs, le partage, et le
// processeur seulement si la fenêtre s'arrête dès l'ouverture. Rend vrai si le partage est essayé.
func drawing(c *exec.Cmd, slow bool) bool {
	const key = "WEBKIT_DISABLE_DMABUF_RENDERER"
	if runtime.GOOS != "linux" || os.Getenv(key) != "" {
		return false
	}
	v := "0"
	if slow || nvidia() {
		v = "1"
	}
	c.Env = append(os.Environ(), key+"="+v)
	return v == "0"
}

// nvidia : le pilote propriétaire NVIDIA est chargé.
func nvidia() bool {
	_, err := os.Stat("/sys/module/nvidia")
	return err == nil
}

func windowPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	name := "tivicast-window"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(filepath.Dir(exe), name), nil
}

// show ouvre la fenêtre, ou la ramène devant.
func (w *window) show() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cmd != nil {
		// Déjà ouverte : un deuxième lancement la ramène devant, puis s'arrête (instance unique de Wails).
		if p, err := windowPath(); err == nil {
			c := exec.Command(p, "--data", w.dir)
			if c.Start() == nil {
				go func() { _ = c.Wait() }()
			}
		}
		return
	}
	p, err := windowPath()
	if err != nil {
		w.engine.Log.Error("fenêtre introuvable", "err", err)
		return
	}
	c := exec.Command(p, "--data", w.dir)
	c.Stderr = os.Stderr
	fast := drawing(c, w.engine.Config.Get().SlowDraw)
	opened := time.Now()
	if err := c.Start(); err != nil {
		w.engine.Log.Error("fenêtre impossible à ouvrir", "err", err)
		return
	}
	w.cmd = c
	go func() {
		err := c.Wait()
		w.mu.Lock()
		w.cmd = nil
		closed := w.closed
		w.mu.Unlock()
		if err != nil && !closed {
			w.engine.Log.Warn("fenêtre arrêtée", "err", err)
			if fast && time.Since(opened) < 15*time.Second {
				_ = w.engine.Config.Update(func(c *config.Data) error { c.SlowDraw = true; return nil })
				w.show()
				return
			}
		}
		w.engine.Pairing.Stop() // plus de code affiché, plus de code valable
		w.engine.Touch()
	}()
}

func (w *window) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.cmd != nil {
		_ = w.cmd.Process.Kill()
	}
}
