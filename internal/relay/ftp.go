package relay

// Un fichier vidéo pour le VLC de « snap », servi en FTP (lecture seule, sur ce PC seulement).
//
// Pourquoi : dans ce VLC, seuls deux modules passent pour lire en réseau, l'ancien module HTTP et celui de FFmpeg (avio).
// L'ancien module HTTP ne sait pas sauter dans un fichier (sa fonction Seek échoue toujours, modules/access/http.c de
// VLC 3.0) : un saut lisait tout le film jusqu'au point voulu. Le module avio saute, mais VLC n'y autorise pas la pause :
// il la permet seulement si FFmpeg sait suspendre la source (read_pause, qui n'existe que pour RTSP et RTMP), si bien
// qu'une pause dans VLC ne faisait rien (retour du 22/12). Le module FTP de VLC fait les deux : il saute (REST, puis une
// nouvelle lecture à l'endroit voulu) et accepte la pause ; au retour de la pause, il redemande le fichier là où il en
// était, si bien qu'une longue pause ne coupe rien. Il passe dans le snap, comme l'ancien module HTTP.
//
// Ce serveur ne fait que traduire : chaque lecture (RETR) est une demande du lecteur au relais (ServeHTTP), avec la plage
// qui commence à l'endroit voulu. Il ne répond qu'aux adresses du relais, avec leur clé tirée au hasard.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// listenFTP ouvre le serveur FTP sur ce PC seulement (127.0.0.1), une fois, et rend son adresse (« ftp://127.0.0.1:port »).
func (r *Relay) listenFTP() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ftp == "" {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		r.ftp = "ftp://" + l.Addr().String()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					if ne, ok := err.(net.Error); ok && ne.Timeout() {
						continue
					}
					return
				}
				go r.serveFTP(c)
			}
		}()
	}
	return r.ftp, nil
}

// ftpConn : une connexion de commande. Les réponses partent d'un seul endroit à la fois : la fin d'une lecture (226 ou 426)
// arrive d'une autre goroutine.
type ftpConn struct {
	r    *Relay
	c    net.Conn
	mu   sync.Mutex
	pasv net.Listener
	rest int64
	// la lecture en cours : cancel l'arrête, done est fermé quand sa réponse finale est partie
	cancel context.CancelFunc
	done   chan struct{}
}

func (f *ftpConn) say(format string, a ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, _ = fmt.Fprintf(f.c, format+"\r\n", a...)
}

func (r *Relay) serveFTP(c net.Conn) {
	f := &ftpConn{r: r, c: c}
	defer func() {
		f.stop()
		if f.pasv != nil {
			f.pasv.Close()
		}
		c.Close()
	}()
	in := textproto.NewReader(bufio.NewReaderSize(io.LimitReader(c, 1<<20), 4096))
	f.say("220 Tivicast")
	for {
		// Pas de limite d'attente : un VLC en pause ne dit plus rien, parfois pendant des heures, puis reprend ici.
		l, err := in.ReadLine()
		if err != nil || len(l) > 4096 {
			return
		}
		cmd, arg, _ := strings.Cut(l, " ")
		switch strings.ToUpper(cmd) {
		case "USER", "PASS":
			f.say("230 Bienvenue")
		case "FEAT":
			f.say("211-Extensions\r\n SIZE\r\n REST STREAM\r\n EPSV\r\n211 Fin")
		case "SYST":
			f.say("215 UNIX Type: L8")
		case "TYPE", "MODE", "STRU", "OPTS", "NOOP":
			f.say("200 OK")
		case "PWD":
			f.say(`257 "/"`)
		case "CWD":
			f.say("550 Pas un dossier")
		case "SIZE":
			if n, ok := f.size(arg); ok {
				f.say("213 %d", n)
			} else {
				f.say("550 Introuvable")
			}
		case "EPSV", "PASV":
			if strings.EqualFold(arg, "ALL") {
				f.say("200 OK")
				continue
			}
			if f.pasv != nil {
				f.pasv.Close()
			}
			if f.pasv, err = net.Listen("tcp4", "127.0.0.1:0"); err != nil {
				f.pasv = nil
				f.say("425 Pas de connexion")
				continue
			}
			port := f.pasv.Addr().(*net.TCPAddr).Port
			if strings.EqualFold(cmd, "EPSV") {
				f.say("229 Mode passif (|||%d|)", port)
			} else {
				f.say("227 Mode passif (127,0,0,1,%d,%d)", port>>8, port&255)
			}
		case "REST":
			n, err := strconv.ParseInt(arg, 10, 64)
			if err != nil || n < 0 {
				f.say("501 Position invalide")
				continue
			}
			f.rest = n
			f.say("350 Reprise à %d", n)
		case "RETR":
			f.retr(arg)
		case "ABOR":
			f.stop()
			f.say("226 Arrêté")
		case "QUIT":
			f.say("221 Au revoir")
			return
		default:
			f.say("502 Non")
		}
	}
}

// target : la demande au relais pour ce chemin FTP (le même que celui de l'adresse HTTP du relais).
func (f *ftpConn) target(ctx context.Context, p, rq string) (*http.Request, error) {
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if _, err := url.ParseRequestURI(p); err != nil {
		return nil, err
	}
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://relais"+p, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("User-Agent", "VLC/3.0 LibVLC/3.0")
	if rq != "" {
		q.Header.Set("Range", rq)
	}
	return q, nil
}

// size : la taille du fichier, d'après la réponse du serveur à une demande de son premier octet.
func (f *ftpConn) size(p string) (int64, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	q, err := f.target(ctx, p, "bytes=0-0")
	if err != nil {
		return 0, false
	}
	w := &toFTP{h: http.Header{}, data: io.Discard, head: true}
	f.serve(w, q)
	switch w.code {
	case http.StatusPartialContent:
		_, total, ok := strings.Cut(w.h.Get("Content-Range"), "/")
		n, err := strconv.ParseInt(total, 10, 64)
		return n, ok && err == nil && n > 0
	case http.StatusOK:
		n, err := strconv.ParseInt(w.h.Get("Content-Length"), 10, 64)
		return n, err == nil && n > 0
	}
	return 0, false
}

// serve fait répondre le relais ; un morceau incomplet le fait s'arrêter net (http.ErrAbortHandler), ici comme ailleurs.
func (f *ftpConn) serve(w *toFTP, q *http.Request) {
	defer func() {
		if v := recover(); v != nil && v != http.ErrAbortHandler {
			panic(v)
		} else if v != nil {
			w.broken = true
		}
	}()
	f.r.ServeHTTP(w, q)
}

// retr envoie le fichier, à partir de la position donnée par REST, sur la connexion de données ouverte par EPSV ou PASV.
func (f *ftpConn) retr(p string) {
	f.stop()
	from, l := f.rest, f.pasv
	f.rest, f.pasv = 0, nil
	if l == nil {
		f.say("425 Demander EPSV ou PASV d'abord")
		return
	}
	rq := ""
	if from > 0 {
		rq = "bytes=" + strconv.FormatInt(from, 10) + "-"
	}
	ctx, cancel := context.WithCancel(context.Background())
	q, err := f.target(ctx, p, rq)
	if err != nil {
		cancel()
		l.Close()
		f.say("550 Introuvable")
		return
	}
	f.say("150 Envoi")
	done := make(chan struct{})
	f.cancel, f.done = cancel, done
	go func() {
		defer close(done)
		defer cancel()
		_ = l.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second))
		d, err := l.Accept()
		l.Close()
		if err != nil {
			f.say("425 Pas de connexion de données")
			return
		}
		stop := context.AfterFunc(ctx, func() { d.Close() })
		defer stop()
		w := &toFTP{h: http.Header{}, data: d}
		f.serve(w, q)
		d.Close()
		switch {
		case w.code >= 300 && w.code != 0:
			f.say("550 Le serveur refuse (%d)", w.code)
		case w.broken || w.err != nil || ctx.Err() != nil || w.code == 0:
			f.say("426 Interrompu")
		default:
			f.say("226 Fini")
		}
	}()
}

// stop arrête la lecture en cours, et attend que sa réponse finale soit partie : ABOR y répond ensuite, dans l'ordre que
// VLC attend.
func (f *ftpConn) stop() {
	if f.cancel != nil {
		f.cancel()
		<-f.done
		f.cancel, f.done = nil, nil
	}
}

// toFTP : la réponse du relais, dont le contenu part sur la connexion de données. head : seuls les en-têtes comptent.
type toFTP struct {
	h      http.Header
	code   int
	data   io.Writer
	head   bool
	err    error
	broken bool
}

func (w *toFTP) Header() http.Header { return w.h }

func (w *toFTP) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
}

var errHeadOnly = errors.New("en-têtes seulement")

func (w *toFTP) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	switch {
	case w.head:
		return 0, errHeadOnly // le relais s'arrête là, sans redemander la suite au serveur
	case w.code >= 300:
		return 0, errHeadOnly
	}
	n, err := w.data.Write(p)
	if err != nil {
		w.err = err
	}
	return n, err
}
