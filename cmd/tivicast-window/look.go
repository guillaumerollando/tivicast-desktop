package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/pack"
)

// background : le fond de la fenêtre avant que la page ne s'affiche. Noir intégral choisi (et pack soutien ouvert) :
// noir, pour ne pas montrer l'ancien fond un instant au démarrage ; sinon celui de style.css (--bg).
func background(dir string) application.RGBA {
	c := config.Read(dir)
	if c.Oled && pack.UnlockedIn(dir, c.Devices) {
		return application.NewRGB(0, 0, 0)
	}
	return application.NewRGB(0x0f, 0x11, 0x15)
}
