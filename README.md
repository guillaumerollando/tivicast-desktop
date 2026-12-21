# Tivicast pour PC

Regarde sur ta télé les films de ton ordinateur, avec l'appli [Tivicast](https://rollandostudio.com) sur ton téléphone.
Choisis un dossier, scanne le QR code, lance le film. Sans compte et sans réglage du partage Windows.

*(English: share your computer's movies with the Tivicast app and play them on your TV. Pick a folder, scan the QR code,
press play. No account needed.)*

**En cours de construction** : la prise en charge dans l'appli Android et iPhone n'est pas encore sortie.

## Ce que fait le programme, et ce qu'il ne fait pas
- Il partage **seulement** les dossiers choisis, en **lecture seule**, avec les téléphones reliés, sur le réseau de la maison.
- Ni compte, ni statistique. Pour montrer les affiches et les résumés, le titre et l'année des films sont envoyés à
  [TMDB](https://www.themoviedb.org), quand la collection est ouverte. Jamais la vidéo, ni le chemin du fichier.
  Réglages › « Affiches et résumés » pour couper.
- Les chaînes, abonnements et disques réseau viennent du téléphone relié. L'ordinateur s'y connecte directement pour en
  montrer les films et les lire. Ils sont effacés quand on retire le téléphone.
- Un film se lit sur l'ordinateur, ou sur une télé (DLNA, Google Cast) du même réseau.
- Il ne demande pas de droits administrateur (seul le pare-feu de Windows peut poser une question).
- Au repos, il ne fait rien : le système le prévient quand un fichier change. La fenêtre est un programme à part, qui ne
  tourne que lorsqu'on l'ouvre.
- « Mettre en pause » ou « Retirer » un téléphone coupe tout de suite les lectures en cours.

La vidéo passe en HTTP simple sur le réseau de la maison, car beaucoup de télés refusent un certificat fait maison. Chaque
lien est aléatoire, ne donne qu'un fichier et expire au bout de 12 h.

## Construire
Il faut [Go](https://go.dev) 1.27.

```bash
scripts/build.sh
```

- **Linux** : aucun paquet de développement. Pour lancer la fenêtre : GTK 4 et WebKitGTK 6.0 (Ubuntu 24.04 et suivants).
  Sous GNOME, l'icône près de l'horloge demande l'extension AppIndicator (déjà là sur Ubuntu).
- **Windows** : WebView2, déjà présent sur Windows 11.
- **macOS** : les outils de développement d'Apple.

```bash
go test ./internal/...
```

Essayer sans l'appli : `go run ./cmd/tivicast-engine --folder <dossier> --pair`, puis
`go run ./cmd/tivicast-client --link '<lien affiché>'`.

## Se repérer
Voir [docs/architecture.md](docs/architecture.md). Le protocole est dans [openapi.yaml](openapi.yaml).

## Merci
Affiches et résumés fournis par TMDB. Ce produit utilise l'API de TMDB, mais n'est ni approuvé ni certifié par TMDB.
Police [Inter](https://rsms.me/inter/), sous licence SIL OFL 1.1 (`frontend/fonts/OFL.txt`).

## Licence
[GPL-3.0](LICENSE). Fait par [Rollando Studio](https://rollandostudio.com). Un problème ? support@rollandostudio.com
