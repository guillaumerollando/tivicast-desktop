//go:build !linux

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// Ailleurs, la page d'erreur du système (WebView2, WKWebView) reste celle du site : la barre y est ajoutée.
func (b *browser) watchFailures(*application.WebviewWindow) {}
