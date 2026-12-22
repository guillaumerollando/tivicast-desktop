package relay

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// ftpClient : ce que fait le module FTP de VLC 3.0 (modules/access/ftp.c) : FEAT, USER, EPSV ALL, TYPE I, SIZE, puis pour
// chaque lecture EPSV, TYPE I, REST, connexion de données, RETR ; un saut envoie ABOR et attend deux réponses.
type ftpClient struct {
	t  *testing.T
	c  net.Conn
	in *bufio.Reader
}

func (f *ftpClient) reply() string {
	f.t.Helper()
	_ = f.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		l, err := f.in.ReadString('\n')
		if err != nil {
			f.t.Fatal(err)
		}
		if len(l) >= 4 && l[3] == ' ' {
			return strings.TrimSpace(l)
		}
	}
}

func (f *ftpClient) cmd(c, want string) string {
	f.t.Helper()
	fmt.Fprintf(f.c, "%s\r\n", c)
	r := f.reply()
	if !strings.HasPrefix(r, want) {
		f.t.Fatalf("%s : %q", c, r)
	}
	return r
}

// open lance une lecture à partir de « from » et rend la connexion de données.
func (f *ftpClient) open(p string, from int) net.Conn {
	f.t.Helper()
	r := f.cmd("EPSV", "229")
	var port int
	fmt.Sscanf(r[strings.Index(r, "|||")+3:], "%d", &port)
	f.cmd("TYPE I", "200")
	if from > 0 {
		f.cmd(fmt.Sprint("REST ", from), "350")
	}
	d, err := net.Dial("tcp4", fmt.Sprint("127.0.0.1:", port))
	if err != nil {
		f.t.Fatal(err)
	}
	f.cmd("RETR "+p, "150")
	return d
}

// Retour du 22/12 : dans le VLC de snap, un film libre ne se mettait pas en pause (module avio). Il lui arrive en FTP : la
// taille, la lecture depuis un endroit (saut, reprise), l'arrêt d'une lecture (ABOR) dans l'ordre que VLC attend.
func TestFTP(t *testing.T) {
	film := bytes.Repeat([]byte("0123456789"), 100000)
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/download/film/film.mp4":
			http.Redirect(w, q, "/1/items/film/film.mp4", http.StatusFound)
		case "/1/items/film/film.mp4":
			http.ServeContent(w, q, "", time.Unix(1, 0), bytes.NewReader(film))
		default:
			w.WriteHeader(404)
		}
	}))
	defer far.Close()
	r := &Relay{}
	local, err := r.Open(far.URL+"/download/film/film.mp4", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(local)
	if err != nil || u.Scheme != "ftp" || u.Hostname() != "127.0.0.1" || !strings.HasSuffix(u.Path, "/video.mp4") {
		t.Fatal(local)
	}
	if list, _ := r.Open(far.URL+"/l.m3u8", nil, true); !strings.HasPrefix(list, "http://") {
		t.Fatal("une liste HLS reste en HTTP :", list)
	}
	c, err := net.Dial("tcp4", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	f := &ftpClient{t, c, bufio.NewReader(c)}
	if r := f.reply(); !strings.HasPrefix(r, "220") {
		t.Fatal(r)
	}
	f.cmd("FEAT", "211")
	f.cmd("USER anonymous", "230")
	f.cmd("EPSV ALL", "200")
	f.cmd("TYPE I", "200")
	p := strings.TrimPrefix(u.Path, "/") // VLC donne le chemin sans la barre du début
	if r := f.cmd("SIZE "+p, "213"); r != "213 1000000" {
		t.Fatal(r)
	}
	f.cmd("SIZE "+strings.Replace(p, "video", "autre", 1), "550")

	// Une lecture entière, depuis 999 990.
	d := f.open(p, 999990)
	b, _ := io.ReadAll(d)
	d.Close()
	if string(b) != "0123456789" {
		t.Fatal(string(b))
	}
	if r := f.reply(); !strings.HasPrefix(r, "226") {
		t.Fatal(r)
	}

	// Un saut au milieu d'une lecture : ABOR, la fin de la lecture (426 ou 226), puis la réponse à ABOR.
	d = f.open(p, 0)
	head := make([]byte, 10)
	if _, err := io.ReadFull(d, head); err != nil || string(head) != "0123456789" {
		t.Fatal(err, string(head))
	}
	d.Close()
	fmt.Fprintf(c, "ABOR\r\n")
	if r := f.reply(); !strings.HasPrefix(r, "426") && !strings.HasPrefix(r, "226") {
		t.Fatal(r)
	}
	if r := f.reply(); !strings.HasPrefix(r, "226") {
		t.Fatal(r)
	}
	d = f.open(p, 500003)
	if _, err := io.ReadFull(d, head); err != nil || string(head) != "3456789012" {
		t.Fatal(err, string(head))
	}
	d.Close()
	// La lecture interrompue d'abord (426, ou 226 si elle a eu le temps de finir), puis la réponse à ABOR.
	fmt.Fprintf(c, "ABOR\r\n")
	if r := f.reply(); !strings.HasPrefix(r, "426") && !strings.HasPrefix(r, "226") {
		t.Fatal(r)
	}
	if r := f.reply(); !strings.HasPrefix(r, "226") {
		t.Fatal(r)
	}
	f.cmd("RETR "+p, "425") // sans EPSV
	f.cmd("QUIT", "221")
}

// Un chemin sans la clé du relais n'ouvre rien.
func TestFTPSansCle(t *testing.T) {
	r := &Relay{}
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.Write([]byte("film")) }))
	defer far.Close()
	local, _ := r.Open(far.URL+"/film.mp4", nil, true)
	u, _ := url.Parse(local)
	c, err := net.Dial("tcp4", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	f := &ftpClient{t, c, bufio.NewReader(c)}
	f.reply()
	f.cmd("SIZE AUTRECLE/video.mp4", "550")
	f.cmd("SIZE "+strings.TrimPrefix(u.Path, "/"), "213 4")
}
