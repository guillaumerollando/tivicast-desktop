// tivicast-engine : le partage seul, sans fenêtre ni icône (serveur, NAS, essais). Un code d'appairage est affiché dans
// le terminal avec --pair.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/engine"
)

func main() {
	dir, _ := config.DefaultDir()
	flag.StringVar(&dir, "data", dir, "dossier de données du programme")
	folder := flag.String("folder", "", "dossier à partager (retenu pour la suite)")
	pair := flag.Bool("pair", false, "afficher un code pour relier un téléphone")
	flag.Parse()
	if err := run(dir, *folder, *pair); err != nil {
		fmt.Fprintln(os.Stderr, "tivicast-engine :", err)
		os.Exit(1)
	}
}

func run(dir, folder string, pair bool) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	e, err := engine.Start(engine.Options{Dir: dir, Log: engine.NewLog(dir, os.Stderr)})
	if err != nil {
		return err
	}
	defer e.Close()
	if folder != "" {
		if err := e.AddFolder(folder); err != nil && apierr.From(err) != apierr.FolderShared {
			return err
		}
	}
	if pair {
		s := e.Pairing.Start()
		fmt.Printf("lien %s\ncode %s-%s\n", e.PairLink(s), s.Code[:4], s.Code[4:])
	}
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	<-c
	return nil
}
