//go:build darwin

package main

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// La vue du site sous macOS : un deuxième WKWebView, sous-vue de la fenêtre de l'appli, posé au-dessus d'elle sur la
// zone que la page lui réserve (pixels de la page = points de l'écran). Sans cgo (purego), pour les deux façons de
// construire la fenêtre.
//
//   - Repérage des vidéos (sniff.js) dans un monde à part (WKContentWorld « tivicast », macOS 11 et plus), qui seul
//     parle au programme (gestionnaire « tivicast ») ; hook.js dans le monde du site, comme sous Linux.
//   - Le site ne charge que des pages web, n'ouvre aucune fenêtre (lien cliqué : ouvert ici ; sinon bloquée et
//     signalée), ne télécharge rien (type que la vue ne sait pas montrer : refusé).
//   - Cookies et connexions : le magasin de données par défaut de WebKit, gardé d'un lancement à l'autre.

var pageLoaded = events.Mac.WebViewDidFinishNavigation

type nsPoint struct{ X, Y float64 }
type nsSize struct{ W, H float64 }
type nsRect struct {
	Origin nsPoint
	Size   nsSize
}

var sel = objc.RegisterName

func cls(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func nsStr(s string) objc.ID { return cls("NSString").Send(sel("stringWithUTF8String:"), s) }

func goStr(o objc.ID) string {
	if o == 0 {
		return ""
	}
	n := objc.Send[uint](o, sel("lengthOfBytesUsingEncoding:"), uint(4)) // NSUTF8StringEncoding
	p := objc.Send[*byte](o, sel("UTF8String"))
	if p == nil || n == 0 {
		return ""
	}
	return string(unsafe.Slice(p, n))
}

func responds(o objc.ID, name string) bool {
	return o != 0 && objc.Send[bool](o, sel("respondsToSelector:"), sel(name))
}

// callBlock appelle un bloc reçu de WebKit (décision à rendre) : sa fonction est à l'octet 16 du bloc.
func callBlock(block objc.ID, args ...uintptr) {
	if block == 0 {
		return
	}
	invoke := *(*uintptr)(unsafe.Add(*(*unsafe.Pointer)(unsafe.Pointer(&block)), 16))
	purego.SyscallN(invoke, append([]uintptr{uintptr(block)}, args...)...)
}

type wkSite struct {
	p             *pane
	b             *browser
	content, view objc.ID
	app           objc.ID // vue de la page de l'appli
	target        string
	snapping      bool
}

var (
	wkSites     *wkSite
	wkClassOnce sync.Once
	wkClass     objc.Class
)

func urlOf(o objc.ID) string { // NSURL → texte
	if o == 0 {
		return ""
	}
	return goStr(o.Send(sel("absoluteString")))
}

func actionURL(action objc.ID) string { return urlOf(action.Send(sel("request")).Send(sel("URL"))) }

func delegateClass() objc.Class {
	wkClassOnce.Do(func() {
		var protocols []*objc.Protocol
		for _, n := range []string{"WKNavigationDelegate", "WKUIDelegate", "WKScriptMessageHandler"} {
			if p := objc.GetProtocol(n); p != nil {
				protocols = append(protocols, p)
			}
		}
		site := func() *wkSite { return wkSites }
		methods := []objc.MethodDef{
			{Cmd: sel("userContentController:didReceiveScriptMessage:"), Fn: func(_ objc.ID, _ objc.SEL, _, msg objc.ID) {
				body := msg.Send(sel("body"))
				if s := site(); s != nil && body != 0 && objc.Send[bool](body, sel("isKindOfClass:"), cls("NSString")) {
					s.p.message(goStr(body))
				}
			}},
			{Cmd: sel("webView:decidePolicyForNavigationAction:decisionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, action, decide objc.ID) {
				allow := uintptr(0) // WKNavigationActionPolicyCancel
				if navAllowed(actionURL(action)) {
					allow = 1
				}
				callBlock(decide, allow)
			}},
			{Cmd: sel("webView:decidePolicyForNavigationResponse:decisionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, response, decide objc.ID) {
				allow := uintptr(0) // pas de téléchargement
				if objc.Send[bool](response, sel("canShowMIMEType")) {
					allow = 1
				}
				callBlock(decide, allow)
			}},
			{Cmd: sel("webView:didStartProvisionalNavigation:"), Fn: func(_ objc.ID, _ objc.SEL, wv, _ objc.ID) {
				if s := site(); s != nil {
					s.target = urlOf(wv.Send(sel("URL")))
					s.p.started()
				}
			}},
			{Cmd: sel("webView:didCommitNavigation:"), Fn: func(objc.ID, objc.SEL, objc.ID, objc.ID) {
				if s := site(); s != nil {
					s.p.refresh()
				}
			}},
			{Cmd: sel("webView:didFinishNavigation:"), Fn: func(objc.ID, objc.SEL, objc.ID, objc.ID) {
				if s := site(); s != nil {
					s.p.refresh()
				}
			}},
			{Cmd: sel("webView:didFailProvisionalNavigation:withError:"), Fn: func(_ objc.ID, _ objc.SEL, _, _, err objc.ID) {
				if s := site(); s != nil {
					s.failed(err)
				}
			}},
			{Cmd: sel("webView:didFailNavigation:withError:"), Fn: func(_ objc.ID, _ objc.SEL, _, _, err objc.ID) {
				if s := site(); s != nil {
					s.failed(err)
				}
			}},
			{Cmd: sel("webViewWebContentProcessDidTerminate:"), Fn: func(objc.ID, objc.SEL, objc.ID) {
				if s := site(); s != nil {
					s.p.crashed()
				}
			}},
			{Cmd: sel("webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:"),
				Fn: func(_ objc.ID, _ objc.SEL, _, _, action, _ objc.ID) objc.ID {
					if s := site(); s != nil { // WKNavigationTypeLinkActivated : un lien cliqué
						s.p.newWindow(actionURL(action), objc.Send[int](action, sel("navigationType")) == 0)
					}
					return 0 // jamais de fenêtre à part
				}},
			{Cmd: sel("observeValueForKeyPath:ofObject:change:context:"), Fn: func(_ objc.ID, _ objc.SEL, _, _, _ objc.ID, _ unsafe.Pointer) {
				if s := site(); s != nil {
					s.p.refresh()
				}
			}},
		}
		c, err := objc.RegisterClass("TivicastSiteDelegate", objc.GetClass("NSObject"), protocols, nil, methods)
		if err == nil {
			wkClass = c
		}
	})
	return wkClass
}

// buildSite crée la vue du site (fil de l'interface).
func buildSite(b *browser, w *application.WebviewWindow, p *pane, done func(bool)) {
	for _, fw := range []string{"/System/Library/Frameworks/AppKit.framework/AppKit", "/System/Library/Frameworks/WebKit.framework/WebKit"} {
		if _, err := purego.Dlopen(fw, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			done(false)
			return
		}
	}
	np := w.NativeWindow()
	c := delegateClass()
	if np == nil || c == 0 || objc.GetClass("WKWebView") == 0 {
		done(false)
		return
	}
	win := objc.ID(uintptr(np))
	content := win.Send(sel("contentView"))
	if content == 0 {
		done(false)
		return
	}
	del := objc.ID(c).Send(sel("new"))
	config := cls("WKWebViewConfiguration").Send(sel("new"))
	ucc := cls("WKUserContentController").Send(sel("new"))
	script := func(src string, world objc.ID) objc.ID {
		s := cls("WKUserScript").Send(sel("alloc"))
		if world != 0 {
			return s.Send(sel("initWithSource:injectionTime:forMainFrameOnly:inContentWorld:"), nsStr(src), 0, false, world)
		}
		return s.Send(sel("initWithSource:injectionTime:forMainFrameOnly:"), nsStr(src), 0, false) // au début du document
	}
	if worlds := cls("WKContentWorld"); worlds != 0 { // macOS 11 et plus : le repérage à part du site
		isolated := worlds.Send(sel("worldWithName:"), nsStr(world))
		ucc.Send(sel("addUserScript:"), script(hookScript, worlds.Send(sel("pageWorld"))))
		ucc.Send(sel("addUserScript:"), script(sniffScript, isolated))
		ucc.Send(sel("addScriptMessageHandler:contentWorld:name:"), del, isolated, nsStr(world))
	} else {
		ucc.Send(sel("addUserScript:"), script(hookScript, 0))
		ucc.Send(sel("addUserScript:"), script(sniffScript, 0))
		ucc.Send(sel("addScriptMessageHandler:name:"), del, nsStr(world))
	}
	config.Send(sel("setUserContentController:"), ucc)
	config.Send(sel("setWebsiteDataStore:"), cls("WKWebsiteDataStore").Send(sel("defaultDataStore")))
	// Les sites reconnaissent Safari (sans « Version/… Safari/… », certains se disent « navigateur non pris en charge »).
	config.Send(sel("setApplicationNameForUserAgent:"), nsStr("Version/18.0 Safari/605.1.15"))
	if prefs := config.Send(sel("preferences")); responds(prefs, "setElementFullscreenEnabled:") {
		prefs.Send(sel("setElementFullscreenEnabled:"), true)
	}
	view := cls("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), nsRect{}, config)
	view.Send(sel("setNavigationDelegate:"), del)
	view.Send(sel("setUIDelegate:"), del)
	view.Send(sel("setHidden:"), true)
	s := &wkSite{p: p, b: b, content: content, view: view, app: appView(content, view)}
	content.Send(sel("addSubview:positioned:relativeTo:"), view, 1 /* NSWindowAbove */, objc.ID(0))
	for _, key := range []string{"title", "URL", "estimatedProgress", "loading", "canGoBack", "canGoForward"} {
		view.Send(sel("addObserver:forKeyPath:options:context:"), del, nsStr(key), uint(1) /* New */, unsafe.Pointer(nil))
	}
	wkSites = s
	p.e = s
	done(true)
}

// appView : la vue de la page de l'appli (le premier WKWebView sous la vue de la fenêtre, sauf le nôtre).
func appView(content, mine objc.ID) objc.ID {
	wk := cls("WKWebView")
	var find func(v objc.ID, depth int) objc.ID
	find = func(v objc.ID, depth int) objc.ID {
		subs := v.Send(sel("subviews"))
		for i, n := 0, objc.Send[uint](subs, sel("count")); i < int(n); i++ {
			c := subs.Send(sel("objectAtIndex:"), uint(i))
			if c != mine && objc.Send[bool](c, sel("isKindOfClass:"), wk) {
				return c
			}
			if depth < 3 {
				if f := find(c, depth+1); f != 0 {
					return f
				}
			}
		}
		return 0
	}
	return find(content, 0)
}

func (s *wkSite) failed(err objc.ID) {
	if err == 0 {
		return
	}
	u := s.target
	if info := err.Send(sel("userInfo")); info != 0 {
		if f := goStr(info.Send(sel("objectForKey:"), nsStr("NSErrorFailingURLStringKey"))); f != "" {
			u = f
		}
	}
	s.p.fail(u, cocoaFail(goStr(err.Send(sel("domain"))), objc.Send[int](err, sel("code"))))
	s.p.refresh()
}

func (s *wkSite) load(u string) {
	address := cls("NSURL").Send(sel("URLWithString:"), nsStr(u))
	if address != 0 {
		s.view.Send(sel("loadRequest:"), cls("NSURLRequest").Send(sel("requestWithURL:"), address))
	}
}
func (s *wkSite) back()    { s.view.Send(sel("goBack")) }
func (s *wkSite) forward() { s.view.Send(sel("goForward")) }
func (s *wkSite) reload()  { s.view.Send(sel("reload")) }
func (s *wkSite) stop()    { s.view.Send(sel("stopLoading")) }

func (s *wkSite) info() pageInfo {
	return pageInfo{
		URL:      urlOf(s.view.Send(sel("URL"))),
		Title:    goStr(s.view.Send(sel("title"))),
		Progress: objc.Send[float64](s.view, sel("estimatedProgress")),
		Loading:  objc.Send[bool](s.view, sel("isLoading")),
		Back:     objc.Send[bool](s.view, sel("canGoBack")),
		Forward:  objc.Send[bool](s.view, sel("canGoForward")),
	}
}

func (s *wkSite) run(js string) {
	if worlds := cls("WKContentWorld"); worlds != 0 {
		s.view.Send(sel("evaluateJavaScript:inFrame:inContentWorld:completionHandler:"), nsStr(js), objc.ID(0),
			worlds.Send(sel("worldWithName:"), nsStr(world)), objc.ID(0))
		return
	}
	s.view.Send(sel("evaluateJavaScript:completionHandler:"), nsStr(js), objc.ID(0))
}

func (s *wkSite) show(r rect, full bool) {
	f := objc.Send[nsRect](s.content, sel("bounds"))
	if !full {
		// r est donné dans la page de l'appli : dans sa vue, puis dans celle de la fenêtre (origine en bas à gauche
		// pour une vue qui n'est pas « retournée »).
		ref := s.app
		if ref == 0 {
			ref = s.content
		}
		in := objc.Send[nsRect](ref, sel("bounds"))
		f = nsRect{Origin: nsPoint{r.X, r.Y}, Size: nsSize{r.W, r.H}}
		if !objc.Send[bool](ref, sel("isFlipped")) {
			f.Origin.Y = in.Size.H - r.Y - r.H
		}
		if ref != s.content {
			f = objc.Send[nsRect](s.content, sel("convertRect:fromView:"), f, ref)
		}
	}
	s.view.Send(sel("setFrame:"), f)
	s.view.Send(sel("setHidden:"), false)
}

func (s *wkSite) hide() { s.view.Send(sel("setHidden:"), true) }

func (s *wkSite) snapshot(done func([]byte)) {
	var block objc.Block
	block = objc.NewBlock(func(_ objc.Block, img, _ objc.ID) {
		defer block.Release()
		done(pngOf(img))
	})
	s.view.Send(sel("takeSnapshotWithConfiguration:completionHandler:"), objc.ID(0), block)
}

// pngOf : une NSImage en PNG.
func pngOf(img objc.ID) []byte {
	if img == 0 {
		return nil
	}
	tiff := img.Send(sel("TIFFRepresentation"))
	rep := cls("NSBitmapImageRep").Send(sel("imageRepWithData:"), tiff)
	if rep == 0 {
		return nil
	}
	data := rep.Send(sel("representationUsingType:properties:"), uint(4) /* PNG */, cls("NSDictionary").Send(sel("dictionary")))
	if data == 0 {
		return nil
	}
	n := objc.Send[uint](data, sel("length"))
	p := objc.Send[*byte](data, sel("bytes"))
	if p == nil || n == 0 || n > 64<<20 {
		return nil
	}
	return append([]byte(nil), unsafe.Slice(p, n)...)
}

// clearCookies : les cookies du magasin de données de la vue du site (WKWebsiteDataTypeCookies, depuis toujours).
func (s *wkSite) clearCookies() bool {
	store := s.view.Send(sel("configuration")).Send(sel("websiteDataStore"))
	if store == 0 {
		return false
	}
	types := cls("NSSet").Send(sel("setWithObject:"), nsStr("WKWebsiteDataTypeCookies"))
	var block objc.Block
	block = objc.NewBlock(func(objc.Block) { block.Release() })
	store.Send(sel("removeDataOfTypes:modifiedSince:completionHandler:"), types, cls("NSDate").Send(sel("distantPast")), block)
	return true
}

func (s *wkSite) focusApp() {
	if s.app != 0 {
		s.content.Send(sel("window")).Send(sel("makeFirstResponder:"), s.app)
	}
}
