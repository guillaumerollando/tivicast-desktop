// tivicast-client joue le rôle du téléphone, pour essayer le partage sans appli : il se relie, lit le catalogue, attend
// un nouveau fichier, puis lit une vidéo avec avance rapide.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/client"
	"github.com/rollandostudio/tivicast-desktop/internal/events"
)

func main() {
	link := flag.String("link", "", "lien du QR code")
	addr := flag.String("addr", "", "adresse du PC (hôte:port), avec -code")
	code := flag.String("code", "", "code affiché par le PC")
	wait := flag.Duration("wait", 0, "attendre l'arrivée d'un nouveau fichier")
	flag.Parse()
	if err := run(*link, *addr, *code, *wait); err != nil {
		fmt.Fprintln(os.Stderr, "ÉCHEC :", err)
		os.Exit(1)
	}
}

func run(link, addr, code string, wait time.Duration) error {
	var pc *client.PC
	var err error
	if link != "" {
		pc, err = client.PairLink(link, "Client d'essai")
	} else {
		pc, err = client.PairCode(addr, code, "Client d'essai")
	}
	if err != nil {
		return err
	}
	fmt.Println("relié à", pc.Addr)
	cat, err := pc.Catalog("", 0)
	if err != nil {
		return err
	}
	fmt.Printf("catalogue : %d dossier(s), %d vidéo(s)\n", len(cat.Folders), len(cat.Items))
	if wait > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		evs, stop, err := pc.Events(ctx, cat.Seq)
		if err != nil {
			return err
		}
		defer stop()
		fmt.Println("à l'écoute")
		for found := false; !found; {
			e, ok := <-evs
			if !ok {
				return fmt.Errorf("aucun nouveau fichier en %s", wait)
			}
			fmt.Println("événement", e.Seq, e.Type)
			if e.Type != events.CatalogChanged {
				continue
			}
			d, err := pc.Catalog(cat.Epoch, cat.Seq)
			if err != nil {
				return err
			}
			for _, it := range d.Items {
				fmt.Println("  nouveau ou modifié :", it.Path)
				found = true
			}
			d.Items, cat = append(d.Items, cat.Items...), d
			cat.Items = d.Items
		}
	}
	if len(cat.Items) == 0 {
		return nil
	}
	it := cat.Items[0]
	t := time.Now()
	p, err := pc.Play(it.ID)
	if err != nil {
		return err
	}
	fmt.Println("lecture de", it.Path)
	for _, from := range []int64{0, p.Size / 2, p.Size - 1} {
		r, _ := http.NewRequest("GET", p.URL, nil)
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			return err
		}
		n, err := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if err != nil {
			return err
		}
		fmt.Printf("  à partir de %d : %s, %d octets, %s, %s\n", from, res.Status, n, res.Header.Get("Content-Range"), time.Since(t).Round(time.Millisecond))
		if res.StatusCode != http.StatusPartialContent || n != p.Size-from {
			return fmt.Errorf("morceau inattendu")
		}
	}
	return nil
}
