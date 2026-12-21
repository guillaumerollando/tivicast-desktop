//go:build !linux

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// settle : rien à faire hors de Linux (Wails donne le titre, WebView2 et WKWebView suivent la molette du système).
func settle(*application.WebviewWindow, string) {}
