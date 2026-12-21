// Package frontend : la page affichée par la fenêtre. Du HTML simple, sans outil à installer ni dépendance.
package frontend

import "embed"

//go:embed index.html app.js style.css icon.png rollando.svg
var Files embed.FS
