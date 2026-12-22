//go:build !linux

package main

// Windows et macOS : effacer les cookies des sites n'est pas encore branché (webprefs.go). Pour le brancher : passer
// webCanClear à vrai et faire effacer les cookies de la vue du site par webClearCookies (vrai : c'est fait).
const webCanClear = false

func webClearCookies() bool { return false }
