//go:build windows || darwin

package main

// Windows et macOS : effacer les cookies des sites (webprefs.go), ceux de la vue du site (WebView2 : son gestionnaire
// de cookies, web_windows.go ; WKWebView : son magasin de données, web_darwin.go).
const webCanClear = true

// webClearCookies : vrai si l'effacement est lancé (il se fait en tâche de fond dans la vue).
func webClearCookies() bool {
	p := currentPane()
	if p == nil {
		return false
	}
	c, ok := p.e.(interface{ clearCookies() bool })
	if !ok {
		return false
	}
	done := make(chan bool, 1)
	p.invoke(func() { done <- c.clearCookies() })
	return <-done
}
