package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rollandostudio/tivicast-desktop/internal/apierr"
	"github.com/rollandostudio/tivicast-desktop/internal/nas"
	"github.com/rollandostudio/tivicast-desktop/internal/sources"
)

// Les écrans « Listes TV » et « Réseau » de la fenêtre (frontend/sources.js) : ajouter, renommer et retirer des listes
// de chaînes et des abonnements, trouver les disques réseau, s'y connecter et montrer leurs dossiers sur l'accueil.
// Tout ce qui change ici part aussi sur les téléphones reliés (internal/sources). La fenêtre ne voit jamais une adresse
// de liste ni un mot de passe.

var (
	notList     = &apierr.Error{Status: http.StatusBadRequest, Code: "liste_invalide", Message: "Ce n'est pas une liste de chaînes."}
	listLoad    = &apierr.Error{Status: http.StatusBadGateway, Code: "liste_illisible", Message: "La liste n'a pas pu être lue."}
	nasLogin    = &apierr.Error{Status: http.StatusUnauthorized, Code: "nas_identifiant", Message: "L'appareil demande un identifiant, ou refuse celui-ci."}
	nasDenied   = &apierr.Error{Status: http.StatusForbidden, Code: "nas_refuse", Message: "Le compte est accepté, mais pas pour ce dossier."}
	nasOff      = &apierr.Error{Status: http.StatusBadGateway, Code: "nas_injoignable", Message: "L'appareil ne répond pas."}
	nasNotFound = &apierr.Error{Status: http.StatusNotFound, Code: "nas_absent", Message: "Aucun dossier partagé à cette adresse."}
)

// net : ce que l'écran « Réseau » a trouvé, et les comptes donnés sans « se souvenir de moi ».
var net0 = struct {
	sync.Mutex
	found     []nas.Host
	searching bool
	temp      map[string]nas.Host
}{temp: map[string]nas.Host{}}

func listError(err error) error {
	switch {
	case errors.Is(err, sources.ErrNotList):
		return notList
	case errors.Is(err, sources.ErrLoad):
		return listLoad
	case errors.Is(err, sources.ErrUnknown):
		return apierr.NotFound
	}
	return err
}

func nasError(err error) error {
	switch nas.Failure(err) {
	case nil:
		return nil
	case nas.ErrLogin:
		return nasLogin
	case nas.ErrDenied:
		return nasDenied
	case nas.ErrUnreachable:
		return nasOff
	}
	return &apierr.Error{Status: http.StatusBadGateway, Code: "nas_erreur", Message: nas.Failure(err).Error()}
}

// country : le pays du système (« fr_FR.UTF-8 » → « FR »), pour proposer ses chaînes gratuites comme le téléphone.
func country() string {
	l := strings.NewReplacer("-", "_", ".", "_", "@", "_").Replace(systemLang())
	if p := strings.Split(l, "_"); len(p) > 1 && len(p[1]) == 2 {
		return strings.ToUpper(p[1])
	}
	return ""
}

var lang3 = map[string]string{"en": "eng", "fr": "fra", "es": "spa", "de": "deu", "it": "ita", "nl": "nld", "pt": "por", "cs": "ces", "id": "ind",
	"pl": "pol", "ro": "ron", "sv": "swe", "tr": "tur", "vi": "vie", "ru": "rus", "uk": "ukr", "ar": "ara", "hi": "hin", "th": "tha", "ja": "jpn",
	"ko": "kor", "zh": "zho"}

func (s *Server) freeList() string {
	l, _, _ := strings.Cut(s.lang(), "-")
	return sources.FreeURL(country(), lang3[l])
}

// host retrouve un appareil : un compte donné pour cette fois, puis ceux retenus, puis ceux trouvés sur le réseau.
func (s *Server) nasHost(id string) (nas.Host, bool) {
	net0.Lock()
	h, ok := net0.temp[id]
	net0.Unlock()
	if ok {
		return h, true
	}
	if h, ok := s.Engine.Sources.Host(id); ok {
		return h, true
	}
	net0.Lock()
	defer net0.Unlock()
	for _, h := range net0.found {
		if sources.HostID(h) == id {
			return h, true
		}
	}
	return nas.Host{}, false
}

type shownFound struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
}

type sourcesView struct {
	sources.View
	Free      bool         `json:"free"` // la liste gratuite du pays est déjà là
	FreeName  string       `json:"freeName"`
	Country   string       `json:"country,omitempty"`
	Found     []shownFound `json:"found"`
	Searching bool         `json:"searching"`
	Key       string       `json:"key"`
}

func (s *Server) sourcesView() sourcesView {
	e := s.Engine
	v := sourcesView{View: e.Sources.View(e.Config.Get().Devices), Found: []shownFound{}, Country: country()}
	free := s.freeList()
	v.Free, v.FreeName = e.Sources.HasFree(free), sources.NameFor(free)
	net0.Lock()
	for _, h := range net0.found {
		v.Found = append(v.Found, shownFound{sources.HostID(h), h.Name, h.Host})
	}
	v.Searching = net0.searching
	net0.Unlock()
	v.Key = strconv.FormatInt(v.Rev, 36) + "." + strconv.Itoa(len(v.Found)) + "." + strconv.FormatBool(v.Searching)
	for _, sh := range v.Shares {
		v.Key += "." + strconv.Itoa(sh.Count) + strconv.FormatBool(sh.Scanning)
	}
	return v
}

func (s *Server) sourceRoutes(mux *http.ServeMux, do func(string, func(*http.Request) error)) {
	e := s.Engine
	// Avec ?after=clé : attend que quelque chose change (pas d'interrogation en boucle).
	mux.HandleFunc("GET /api/sources", func(w http.ResponseWriter, r *http.Request) {
		after := r.URL.Query().Get("after")
		if after == "" {
			go e.Sources.RefreshStale(context.Background()) // comme le téléphone, à l'ouverture de l'écran
		}
		deadline := time.After(50 * time.Second)
		for {
			v := s.sourcesView()
			if v.Key != after {
				answer(w, v)
				return
			}
			_, ch := e.Changed()
			select {
			case <-ch:
				time.Sleep(50 * time.Millisecond)
			case <-deadline:
				answer(w, v)
				return
			case <-r.Context().Done():
				return
			}
		}
	})
	addList := func(r *http.Request, address, name string) error {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		l, err := e.Sources.AddURL(ctx, address, name)
		if err == nil {
			e.Log.Info("liste ajoutée sur ce PC", "liste", l.ID, "chaînes", l.Count)
		}
		return listError(err)
	}
	do("POST /api/sources/lists", func(r *http.Request) error {
		var q struct{ URL, Name string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		return addList(r, q.URL, q.Name)
	})
	do("POST /api/sources/xtream", func(r *http.Request) error {
		var q struct{ Server, User, Pass, Name string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		a, ok := sources.XtreamURL(q.Server, q.User, q.Pass)
		if !ok {
			return notList
		}
		return addList(r, a, q.Name)
	})
	do("POST /api/sources/free", func(r *http.Request) error { return addList(r, s.freeList(), "") })
	// Une liste choisie sur ce PC : la fenêtre envoie son texte (jusqu'à 64 Mo).
	mux.HandleFunc("POST /api/sources/file", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
		if err != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		l, err := e.Sources.AddFile(r.URL.Query().Get("name"), b)
		if err != nil {
			apierr.Write(w, listError(err))
			return
		}
		e.Log.Info("liste ajoutée sur ce PC", "liste", l.ID, "chaînes", l.Count)
		w.WriteHeader(http.StatusNoContent)
	})
	do("POST /api/sources/{id}/rename", func(r *http.Request) error {
		var q struct{ Name string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		return listError(e.Sources.Rename(r.PathValue("id"), q.Name))
	})
	do("POST /api/sources/{id}/guide", func(r *http.Request) error {
		var q struct{ URL string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		return listError(e.Sources.SetGuide(r.PathValue("id"), q.URL))
	})
	do("POST /api/sources/{id}/update", func(r *http.Request) error {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		return listError(e.Sources.Update(ctx, r.PathValue("id")))
	})
	do("DELETE /api/sources/{id}", func(r *http.Request) error { return listError(e.Sources.Remove(r.PathValue("id"))) })

	// ---- réseau
	do("POST /api/sources/search", func(*http.Request) error {
		net0.Lock()
		if net0.searching {
			net0.Unlock()
			return nil
		}
		net0.searching = true
		net0.Unlock()
		e.Touch()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			nas.Discover(ctx, func(host, name string) {
				net0.Lock()
				h := nas.Host{Host: host, Name: name}
				if !slices.ContainsFunc(net0.found, func(x nas.Host) bool { return x.Host == host }) {
					net0.found = append(net0.found, h)
				}
				net0.Unlock()
				e.Touch()
			})
			net0.Lock()
			net0.searching = false
			net0.Unlock()
			e.Touch()
		}()
		return nil
	})
	// Ajout à la main : « 192.168.1.20 », « nas.local:4450 », « \\NAS\Films ».
	mux.HandleFunc("POST /api/sources/hosts", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Address string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
			apierr.Write(w, apierr.BadRequest)
			return
		}
		h, share, ok := parseAddress(q.Address)
		if !ok {
			apierr.Write(w, nasNotFound)
			return
		}
		ip := h.Host
		if addrs, err := net.DefaultResolver.LookupHost(r.Context(), h.Host); err == nil && len(addrs) > 0 {
			ip = addrs[0]
		}
		port := h.Port
		if port <= 0 {
			port = 445
		}
		c, err := (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext(r.Context(), "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		if err != nil {
			apierr.Write(w, nasNotFound)
			return
		}
		c.Close()
		if ip != h.Host {
			h.Name = h.Host
		} else {
			h.Name = nas.Name(ip)
		}
		h.Host = ip
		if old, ok := e.Sources.Host(sources.HostID(h)); ok {
			h = old
		}
		if err := e.Sources.SaveHost(h); err != nil {
			apierr.Write(w, err)
			return
		}
		answer(w, map[string]string{"id": sources.HostID(h), "name": h.Name, "share": share})
	})
	do("POST /api/sources/hosts/{id}/login", func(r *http.Request) error {
		var q struct {
			User, Pass string
			Remember   bool
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		h, ok := s.nasHost(r.PathValue("id"))
		if !ok {
			return apierr.NotFound
		}
		// « PC\nom » : le domaine à part, comme sur le téléphone (une adresse e-mail reste entière).
		h.User, h.Domain, h.Pass = strings.TrimSpace(q.User), "", q.Pass
		if d, u, ok := strings.Cut(h.User, `\`); ok {
			h.Domain, h.User = strings.TrimSpace(d), strings.TrimSpace(u)
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if err := nas.Login(ctx, h); err != nil {
			return nasError(err)
		}
		id := sources.HostID(h)
		net0.Lock()
		delete(net0.temp, id)
		if !q.Remember {
			net0.temp[id] = h
		}
		net0.Unlock()
		if q.Remember {
			return e.Sources.SaveHost(h)
		}
		return nil
	})
	mux.HandleFunc("GET /api/sources/hosts/{id}/list", func(w http.ResponseWriter, r *http.Request) {
		h, ok := s.nasHost(r.PathValue("id"))
		if !ok {
			apierr.Write(w, apierr.NotFound)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		list, err := nas.List(ctx, h, r.URL.Query().Get("path"))
		if err != nil {
			apierr.Write(w, nasError(err))
			return
		}
		answer(w, map[string]any{"name": h.Name, "user": h.User, "entries": list})
	})
	do("DELETE /api/sources/hosts/{id}", func(r *http.Request) error {
		id := r.PathValue("id")
		net0.Lock()
		delete(net0.temp, id)
		net0.Unlock()
		return e.Sources.Forget(id)
	})
	do("POST /api/sources/shares", func(r *http.Request) error {
		var q struct{ Host, Ref, Title string }
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			return apierr.BadRequest
		}
		h, ok := s.nasHost(q.Host)
		if !ok {
			return apierr.NotFound
		}
		if _, ok := e.Sources.Host(q.Host); !ok { // un dossier sur l'accueil : l'appareil est retenu
			if err := e.Sources.SaveHost(h); err != nil {
				return err
			}
		}
		_, err := e.Sources.AddShare(h, q.Ref, q.Title)
		return err
	})
	do("POST /api/sources/rescan", func(*http.Request) error { e.Sources.ScanAll(); return nil })
}

// parseAddress lit l'adresse tapée : hôte, port facultatif, et partage facultatif.
func parseAddress(a string) (nas.Host, string, bool) {
	a = strings.TrimSpace(strings.ReplaceAll(a, `\`, "/"))
	a = strings.TrimPrefix(strings.TrimPrefix(a, "smb:"), "//")
	a = strings.TrimLeft(a, "/")
	host, share, _ := strings.Cut(a, "/")
	h := nas.Host{Host: host}
	if hh, p, err := net.SplitHostPort(host); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nas.Host{}, "", false
		}
		h.Host, h.Port = hh, n
	}
	if h.Host == "" || strings.ContainsAny(h.Host, " /?#@") {
		return nas.Host{}, "", false
	}
	return h, strings.Trim(share, "/"), true
}
