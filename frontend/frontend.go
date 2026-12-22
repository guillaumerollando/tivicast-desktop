// Package frontend : la page affichée par la fenêtre. Du HTML simple, sans outil à installer ni dépendance.
package frontend

import "embed"

//go:embed index.html tv.js app.js channels.js library.js style.css playing.css photos.js photos.css home.js home.css sources.js sources.css browser.js browser.css ambiance.js ambiance.css rules.js rules.css profiles.js profiles.css menu.js help.js help.css guard.js icon.png rollando.svg fonts
var Files embed.FS
