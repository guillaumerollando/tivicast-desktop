//go:build windows

package main

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// La vue du site sous Windows : un deuxième contrôleur WebView2, dans une fenêtre enfant de celle de l'appli posée sur
// la zone que la page lui réserve (pixels de la page × échelle de l'écran).
//
//   - Même moteur que celui de Wails (EmbeddedBrowserWebView.dll, déjà chargé par la fenêtre), mais son propre dossier
//     de données (<données>/navigateur/webview2) : les cookies et connexions des sites y restent d'un lancement à
//     l'autre, à part de la page de l'appli.
//   - hook.js puis sniff.js sont ajoutés à chaque document (cadres compris). WebView2 n'a pas de monde isolé : les deux
//     tournent dans le monde du site, qui peut donc lui aussi envoyer des messages (chrome.webview.postMessage). Rien
//     de grave : tout message est traité comme venant d'un inconnu (web_pane.go), il peut au plus proposer une vidéo.
//   - Le site ne charge que des pages web (NavigationStarting), n'ouvre aucune fenêtre (NewWindowRequested : lien
//     cliqué ouvert ici, sinon bloquée et signalée), ne télécharge rien (DownloadStarting).

var pageLoaded = events.Windows.WebViewNavigationCompleted

var (
	user32                = windows.NewLazySystemDLL("user32.dll")
	procRegisterClassEx   = user32.NewProc("RegisterClassExW")
	procCreateWindowEx    = user32.NewProc("CreateWindowExW")
	procDefWindowProc     = user32.NewProc("DefWindowProcW")
	procSetWindowPos      = user32.NewProc("SetWindowPos")
	procShowWindow        = user32.NewProc("ShowWindow")
	procGetClientRect     = user32.NewProc("GetClientRect")
	procGetDpiForWindow   = user32.NewProc("GetDpiForWindow")
	ole32                 = windows.NewLazySystemDLL("ole32.dll")
	procCreateStream      = ole32.NewProc("CreateStreamOnHGlobal")
	procGetHGlobal        = ole32.NewProc("GetHGlobalFromStream")
	kernel32              = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandle   = kernel32.NewProc("GetModuleHandleW")
	procGlobalLock        = kernel32.NewProc("GlobalLock")
	procGlobalUnlock      = kernel32.NewProc("GlobalUnlock")
	gdi32                 = windows.NewLazySystemDLL("gdi32.dll")
	procCreateSolidBrush  = gdi32.NewProc("CreateSolidBrush")
	iidICoreWebView2_2    = windows.GUID{Data1: 0x9e8f0cf8, Data2: 0xe670, Data3: 0x4b5e, Data4: [8]byte{0xb2, 0xbc, 0x73, 0xe0, 0x61, 0xe3, 0x18, 0x4c}}
	iidICoreWebView2_4    = windows.GUID{Data1: 0x20d02d59, Data2: 0x6df2, Data3: 0x42dc, Data4: [8]byte{0xbd, 0x06, 0xf9, 0x8a, 0x69, 0x4b, 0x13, 0x02}}
	webView2Dll           = "EmbeddedBrowserWebView.dll"
	createEnvironmentProc = "CreateWebViewEnvironmentWithOptionsInternal"
)

// ---------------------------------------------------------------- COM, sans bibliothèque

// com : un objet COM (pointeur vers sa table de méthodes).
type com struct{ p unsafe.Pointer }

// call appelle la méthode i de la table (0 à 2 : celles d'IUnknown) ; rend le HRESULT.
//
//go:uintptrescapes
func (o com) call(i int, args ...uintptr) uintptr {
	if o.p == nil {
		return 0x80004003 // E_POINTER
	}
	vt := *(*unsafe.Pointer)(o.p)
	fn := *(*uintptr)(unsafe.Add(vt, uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(o.p)}, args...)...)
	return uintptr(uint32(r)) // HRESULT, ULONG : 32 bits
}

func (o com) release() {
	if o.p != nil {
		o.call(2)
	}
}

func (o com) addRef() { o.call(1) }

// object : une méthode qui rend un objet (get_…).
func (o com) object(i int) com {
	var p unsafe.Pointer
	if o.call(i, uintptr(unsafe.Pointer(&p))) != 0 {
		return com{}
	}
	return com{p}
}

// text : une méthode qui rend une chaîne (LPWSTR à libérer).
func (o com) text(i int) string {
	var p *uint16
	if o.call(i, uintptr(unsafe.Pointer(&p))) != 0 || p == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p)
}

func (o com) number(i int) int32 {
	var v int32
	o.call(i, uintptr(unsafe.Pointer(&v)))
	return v
}

func (o com) flag(i int) bool { return o.number(i) != 0 }

func (o com) setFlag(i int, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	o.call(i, v)
}

func (o com) withText(i int, s string, more ...uintptr) uintptr {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return 0x80070057 // E_INVALIDARG
	}
	r := o.call(i, append([]uintptr{uintptr(unsafe.Pointer(p))}, more...)...)
	runtime.KeepAlive(p)
	return r
}

func (o com) query(iid *windows.GUID) com {
	var p unsafe.Pointer
	if o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&p))) != 0 {
		return com{}
	}
	return com{p}
}

// putRect passe un RECT par valeur, selon l'architecture.
func (o com) putRect(i int, r windows.Rect) {
	switch runtime.GOARCH {
	case "amd64": // plus de 8 octets : par adresse
		o.call(i, uintptr(unsafe.Pointer(&r)))
	case "arm64": // dans deux registres
		lo := uint64(uint32(r.Left)) | uint64(uint32(r.Top))<<32
		hi := uint64(uint32(r.Right)) | uint64(uint32(r.Bottom))<<32
		o.call(i, uintptr(lo), uintptr(hi))
	default: // 386 : sur la pile
		o.call(i, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	}
}

// handler : un objet COM écrit ici, pour les rappels de WebView2 (Invoke(émetteur, arguments) ou Invoke(HRESULT,
// résultat) : la même forme pour tous). Gardés pour toute la vie du programme (WebView2 garde leur adresse).
type comHandler struct {
	vtbl *[4]uintptr
	fn   func(a, b unsafe.Pointer) uintptr
}

var (
	handlerOnce sync.Once
	handlerVtbl *[4]uintptr
	handlers    []*comHandler
)

func newComHandler(fn func(a, b unsafe.Pointer) uintptr) *comHandler {
	handlerOnce.Do(func() {
		handlerVtbl = &[4]uintptr{
			windows.NewCallback(func(this *comHandler, iid *windows.GUID, out *unsafe.Pointer) uintptr {
				// Ni IMarshal ni IAgileObject : l'objet ne sert que sur le fil de l'interface.
				if iid != nil && (iid.Data1 == 0x00000003 || iid.Data1 == 0x94ea2b94) {
					*out = nil
					return 0x80004002 // E_NOINTERFACE
				}
				*out = unsafe.Pointer(this)
				return 0
			}),
			windows.NewCallback(func(*comHandler) uintptr { return 1 }),
			windows.NewCallback(func(*comHandler) uintptr { return 1 }),
			windows.NewCallback(func(this *comHandler, a, b unsafe.Pointer) uintptr { return this.fn(a, b) }),
		}
	})
	h := &comHandler{vtbl: handlerVtbl, fn: fn}
	handlers = append(handlers, h)
	return h
}

func (h *comHandler) ptr() uintptr { return uintptr(unsafe.Pointer(h)) }

// failed : un HRESULT d'échec, reçu dans un rappel (seuls les 32 bits du bas comptent).
func failed(hr unsafe.Pointer) bool { return uint32(uintptr(hr)) != 0 }

// unsafePointer : une adresse rendue par Windows (GlobalLock), en pointeur.
func unsafePointer(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// Méthodes utilisées (rang dans la table, d'après WebView2.idl).
const (
	envCreateController = 3

	ctlPutIsVisible     = 4
	ctlPutBounds        = 6
	ctlNotifyMoved      = 23
	ctlGetCoreWebView2  = 25
	settingsDevTools    = 12
	settingsHostObjects = 16
	settingsErrorPage   = 20

	wvGetSettings          = 3
	wvGetSource            = 4
	wvNavigate             = 5
	wvAddNavStarting       = 7
	wvAddContentLoading    = 9
	wvAddSourceChanged     = 11
	wvAddHistoryChanged    = 13
	wvAddNavCompleted      = 15
	wvAddProcessFailed     = 25
	wvAddScript            = 27
	wvExecuteScript        = 29
	wvCapturePreview       = 30
	wvReload               = 31
	wvAddWebMessage        = 34
	wvCanGoBack            = 38
	wvCanGoForward         = 39
	wvGoBack               = 40
	wvGoForward            = 41
	wvStop                 = 43
	wvAddNewWindow         = 44
	wvAddTitleChanged      = 46
	wvGetTitle             = 48
	wvAddFullScreenChanged = 52
	wvGetFullScreen        = 54
	wv4AddDownloadStarting = 75

	navStartingUri       = 3
	navStartingPutCancel = 8
	navCompletedSuccess  = 3
	navCompletedStatus   = 4
	newWindowUri         = 3
	newWindowPutHandled  = 6
	newWindowUser        = 8
	webMessageSource     = 3
	webMessageString     = 5
	downloadPutCancel    = 5
	processFailedKind    = 3
)

// ---------------------------------------------------------------- la vue du site

type wv2Site struct {
	p          *pane
	b          *browser
	main, host windows.HWND
	ctl, view  com
	loading    bool
	progress   float64
	target     string // adresse du chargement en cours (pour dire laquelle a échoué)
	noop       *comHandler
}

// buildSite crée la vue du site ; done(false) si WebView2 n'est pas là (fil de l'interface).
func buildSite(b *browser, w *application.WebviewWindow, p *pane, done func(bool)) {
	main := windows.HWND(uintptr(w.NativeWindow()))
	var dll windows.Handle
	name, _ := windows.UTF16PtrFromString(webView2Dll)
	if main == 0 || windows.GetModuleHandleEx(0, name, &dll) != nil {
		done(false)
		return
	}
	create, err := windows.GetProcAddress(dll, createEnvironmentProc)
	if err != nil {
		done(false)
		return
	}
	dir := filepath.Join(b.dir, "navigateur", "webview2")
	_ = os.MkdirAll(dir, 0o700)
	host := newHostWindow(main)
	if host == 0 {
		done(false)
		return
	}
	s := &wv2Site{p: p, b: b, main: main, host: host}
	s.noop = newComHandler(func(_, _ unsafe.Pointer) uintptr { return 0 })
	controllerDone := newComHandler(func(hr, ctl unsafe.Pointer) uintptr {
		if failed(hr) || ctl == nil {
			done(false)
			return 0
		}
		s.ctl = com{ctl}
		s.ctl.addRef()
		s.view = s.ctl.object(ctlGetCoreWebView2)
		if s.view.p == nil {
			done(false)
			return 0
		}
		s.setUp()
		p.e = s
		done(true)
		return 0
	})
	envDone := newComHandler(func(hr, env unsafe.Pointer) uintptr {
		if failed(hr) || env == nil {
			done(false)
			return 0
		}
		if (com{env}).call(envCreateController, uintptr(host), controllerDone.ptr()) != 0 {
			done(false)
		}
		return 0
	})
	folder, _ := windows.UTF16PtrFromString(dir)
	// (1, runtime installé, dossier de données, sans options, rappel) : comme le chargeur de WebView2.
	r, _, _ := syscall.SyscallN(create, 1, 0, uintptr(unsafe.Pointer(folder)), 0, envDone.ptr())
	runtime.KeepAlive(folder)
	if uint32(r) != 0 {
		done(false)
		return
	}
	w.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			if s.ctl.p != nil {
				s.ctl.call(ctlNotifyMoved)
			}
		})
	})
}

// newHostWindow : la fenêtre enfant, cachée, qui porte la vue du site.
func newHostWindow(parent windows.HWND) windows.HWND {
	const (
		wsChild        = 0x40000000
		wsClipChildren = 0x02000000
		wsClipSiblings = 0x04000000
	)
	class, _ := windows.UTF16PtrFromString("TivicastSite")
	inst, _, _ := procGetModuleHandle.Call(0)
	brush, _, _ := procCreateSolidBrush.Call(0x0015110f) // fond de l'appli (#0f1115), avant que la page ne s'affiche
	wc := struct {
		size, style            uint32
		proc                   uintptr
		clsExtra, wndExtra     int32
		inst, icon, cursor, bg uintptr
		menu, name             *uint16
		iconSm                 uintptr
	}{proc: procDefWindowProc.Addr(), inst: inst, bg: brush, name: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))) // déjà fait : sans importance
	h, _, _ := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0, wsChild|wsClipChildren|wsClipSiblings,
		0, 0, 0, 0, uintptr(parent), 0, inst, 0)
	runtime.KeepAlive(class)
	return windows.HWND(h)
}

func (s *wv2Site) setUp() {
	if st := s.view.object(wvGetSettings); st.p != nil {
		st.setFlag(settingsErrorPage, false) // l'écran du navigateur dit lui-même ce qui ne va pas
		st.setFlag(settingsHostObjects, false)
		st.setFlag(settingsDevTools, false)
		st.release()
	}
	var token int64
	add := func(i int, fn func(a, b unsafe.Pointer) uintptr) {
		s.view.call(i, newComHandler(fn).ptr(), uintptr(unsafe.Pointer(&token)))
	}
	add(wvAddNavStarting, func(_, args unsafe.Pointer) uintptr {
		a := com{args}
		to := a.text(navStartingUri)
		if !navAllowed(to) {
			a.setFlag(navStartingPutCancel, true)
			return 0
		}
		s.loading, s.progress, s.target = true, .1, to
		s.p.started()
		return 0
	})
	add(wvAddContentLoading, func(_, _ unsafe.Pointer) uintptr {
		s.progress = .5
		s.p.refresh()
		return 0
	})
	refresh := func(_, _ unsafe.Pointer) uintptr { s.p.refresh(); return 0 }
	add(wvAddSourceChanged, refresh)
	add(wvAddHistoryChanged, refresh)
	add(wvAddTitleChanged, refresh)
	add(wvAddNavCompleted, func(_, args unsafe.Pointer) uintptr {
		a := com{args}
		s.loading, s.progress = false, 1
		if !a.flag(navCompletedSuccess) {
			s.p.fail(s.target, webView2Fail(a.number(navCompletedStatus)))
		}
		s.p.refresh()
		return 0
	})
	add(wvAddProcessFailed, func(_, args unsafe.Pointer) uintptr {
		switch (com{args}).number(processFailedKind) {
		case 0, 1, 2: // navigateur, page arrêtés, page qui ne répond plus
			s.loading = false
			s.p.crashed()
		}
		return 0
	})
	add(wvAddWebMessage, func(_, args unsafe.Pointer) uintptr {
		a := com{args}
		if webAddress(a.text(webMessageSource)) {
			s.p.message(a.text(webMessageString))
		}
		return 0
	})
	add(wvAddNewWindow, func(_, args unsafe.Pointer) uintptr {
		a := com{args}
		a.setFlag(newWindowPutHandled, true) // jamais de fenêtre à part
		s.p.newWindow(a.text(newWindowUri), a.flag(newWindowUser))
		return 0
	})
	add(wvAddFullScreenChanged, func(sender, _ unsafe.Pointer) uintptr {
		s.p.fullscreen(com{sender}.flag(wvGetFullScreen))
		return 0
	})
	if v4 := s.view.query(&iidICoreWebView2_4); v4.p != nil {
		v4.call(wv4AddDownloadStarting, newComHandler(func(_, args unsafe.Pointer) uintptr {
			com{args}.setFlag(downloadPutCancel, true)
			return 0
		}).ptr(), uintptr(unsafe.Pointer(&token)))
		v4.release()
	}
	// Le monde du site d'abord (lecture des réponses), puis le repérage.
	s.view.withText(wvAddScript, hookScript, s.noop.ptr())
	s.view.withText(wvAddScript, sniffScript, s.noop.ptr())
	s.hide()
}

func (s *wv2Site) load(u string) { s.view.withText(wvNavigate, u) }
func (s *wv2Site) back()         { s.view.call(wvGoBack) }
func (s *wv2Site) forward()      { s.view.call(wvGoForward) }
func (s *wv2Site) reload()       { s.view.call(wvReload) }
func (s *wv2Site) stop()         { s.view.call(wvStop) }

func (s *wv2Site) info() pageInfo {
	return pageInfo{URL: s.view.text(wvGetSource), Title: s.view.text(wvGetTitle), Progress: s.progress, Loading: s.loading,
		Back: s.view.flag(wvCanGoBack), Forward: s.view.flag(wvCanGoForward)}
}

func (s *wv2Site) run(js string) { s.view.withText(wvExecuteScript, js, s.noop.ptr()) }

func (s *wv2Site) show(r rect, full bool) {
	const swpNoActivate, swpShowWindow = 0x0010, 0x0040
	var client windows.Rect
	procGetClientRect.Call(uintptr(s.main), uintptr(unsafe.Pointer(&client)))
	scale := 1.0
	if dpi, _, _ := procGetDpiForWindow.Call(uintptr(s.main)); dpi > 0 {
		scale = float64(dpi) / 96
	}
	px := func(v float64) int32 { return int32(math.Round(math.Max(v, 0) * scale)) }
	x, y, w, h := px(r.X), px(r.Y), px(r.W), px(r.H)
	cw, ch := client.Right-client.Left, client.Bottom-client.Top
	if full {
		x, y, w, h = 0, 0, cw, ch
	} else {
		// Fenêtre sans cadre : ses bords se tirent depuis la page de l'appli (le « runtime » de Wails) ; le site en
		// laisse quelques pixels à droite et en bas, sinon il les couvrirait.
		edge := px(6)
		w, h = min(w, cw-edge-x), min(h, ch-edge-y)
	}
	if w < 1 || h < 1 {
		s.hide()
		return
	}
	procSetWindowPos.Call(uintptr(s.host), 0 /* HWND_TOP */, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoActivate|swpShowWindow)
	s.ctl.putRect(ctlPutBounds, windows.Rect{Right: w, Bottom: h})
	s.ctl.setFlag(ctlPutIsVisible, true)
}

func (s *wv2Site) hide() {
	s.ctl.setFlag(ctlPutIsVisible, false)
	procShowWindow.Call(uintptr(s.host), 0) // SW_HIDE
}

func (s *wv2Site) snapshot(done func([]byte)) {
	var stream unsafe.Pointer
	if r, _, _ := procCreateStream.Call(0, 1, uintptr(unsafe.Pointer(&stream))); r != 0 || stream == nil {
		done(nil)
		return
	}
	st := com{stream}
	h := newComHandler(func(hr, _ unsafe.Pointer) uintptr {
		defer st.release()
		if failed(hr) {
			done(nil)
			return 0
		}
		done(streamBytes(st))
		return 0
	})
	if s.view.call(wvCapturePreview, 0 /* PNG */, uintptr(stream), h.ptr()) != 0 {
		st.release()
		done(nil)
	}
}

// streamBytes : ce qui a été écrit dans un flux en mémoire (CreateStreamOnHGlobal).
func streamBytes(st com) []byte {
	var size uint64
	seek := []uintptr{0, 1 /* STREAM_SEEK_CUR */, uintptr(unsafe.Pointer(&size))} // déplacement nul (LARGE_INTEGER)
	if runtime.GOARCH == "386" {
		seek = append([]uintptr{0}, seek...)
	}
	if st.call(5 /* Seek */, seek...) != 0 || size == 0 || size > 64<<20 {
		return nil
	}
	var mem uintptr
	if r, _, _ := procGetHGlobal.Call(uintptr(st.p), uintptr(unsafe.Pointer(&mem))); r != 0 {
		return nil
	}
	p, _, _ := procGlobalLock.Call(mem)
	if p == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(mem)
	return append([]byte(nil), unsafe.Slice((*byte)(unsafePointer(p)), size)...)
}

func (s *wv2Site) focusApp() { go s.b.win.Focus() }

// clearCookies : tous les cookies de la vue du site (ICoreWebView2_2.get_CookieManager, puis DeleteAllCookies).
func (s *wv2Site) clearCookies() bool {
	const getCookieManager, deleteAllCookies = 66, 10
	v2 := s.view.query(&iidICoreWebView2_2)
	if v2.p == nil {
		return false
	}
	defer v2.release()
	m := v2.object(getCookieManager)
	if m.p == nil {
		return false
	}
	defer m.release()
	return m.call(deleteAllCookies) == 0
}
