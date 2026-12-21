package control

// Text : les quelques phrases hors de la fenêtre (menu de l'icône, mail). Celles de la fenêtre sont dans frontend/.
type Text struct {
	Name, Open, Pair, Pause, Resume, Settings, Quit string
	Setup, Ready, Paused, NoNetwork, Blocked        string
	Playing, BugIntro, BugLog                       string
}

// Texts : français et anglais d'abord, les 7 langues du studio ensuite.
var Texts = map[string]Text{
	"fr": {
		Name: "Tivicast pour PC", Open: "Ouvrir Tivicast", Pair: "Relier un téléphone", Pause: "Mettre en pause", Resume: "Reprendre le partage", Settings: "Réglages", Quit: "Quitter",
		Setup: "Choisis un dossier pour commencer", Ready: "Prêt", Paused: "Partage en pause", NoNetwork: "Pas de réseau", Blocked: "Bloqué par le pare-feu",
		Playing: "En lecture", BugIntro: "Décris ce qui s'est passé :", BugLog: "Pour nous aider, tu peux joindre ce fichier (il ne contient ni mot de passe, ni nom de film) :",
	},
	"en": {
		Name: "Tivicast for PC", Open: "Open Tivicast", Pair: "Connect a phone", Pause: "Pause sharing", Resume: "Resume sharing", Settings: "Settings", Quit: "Quit",
		Setup: "Choose a folder to get started", Ready: "Ready", Paused: "Sharing paused", NoNetwork: "No network", Blocked: "Blocked by the firewall",
		Playing: "Now playing", BugIntro: "Tell us what happened:", BugLog: "To help us, you can attach this file (it contains no passwords or movie names):",
	},
}
