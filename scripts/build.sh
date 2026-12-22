#!/bin/sh
# Construit les programmes dans build/bin. Usage : scripts/build.sh [version]
# Linux : rien à installer en plus de Go (Wails en mode « purego », sans paquets de développement GTK/WebKit).
set -eu
cd "$(dirname "$0")/.."
version="${1:-0.1.0-dev}"
os="$(go env GOOS)"
mod=github.com/rollandostudio/tivicast-desktop
ld="-s -w -X $mod/internal/engine.Version=$version"
tags=production
gui=""
ext=""
case "$os" in
linux) tags=production,purego; export CGO_ENABLED=0 ;;
windows) gui="-H windowsgui"; ext=.exe; export CGO_ENABLED=0 ;;
esac
mkdir -p build/bin
if [ "$os" = windows ]; then
  # Icône et description dans les .exe (fichiers .syso, refaits à chaque fois).
  num="$(printf %s "$version" | sed 's/[^0-9.].*//')"
  for p in desktop window; do
    env -u GOOS -u GOARCH -u CGO_ENABLED go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --out "cmd/tivicast-$p/rsrc" \
      --icon assets/icon.ico --manifest gui --product-name "Tivicast pour PC" --file-description "Tivicast pour PC" \
      --copyright "Rollando Studio, GPL-3.0" --product-version "$num" --file-version "$num"
  done
fi
go build -p 4 -trimpath -ldflags "$ld $gui" -o "build/bin/tivicast-desktop$ext" ./cmd/tivicast-desktop
go build -p 4 -trimpath -tags "$tags" -ldflags "$ld $gui" -o "build/bin/tivicast-window$ext" ./cmd/tivicast-window
# FFmpeg réduit livré à côté des programmes (Windows, macOS) : construit par scripts/ffmpeg-min/build.sh, ou récupéré
# de la CI dans build/ffmpeg/<cible>. Sous Linux, c'est celui du système (dépendance du paquet).
case "$os" in windows) ff=windows-x64 ;; darwin) ff=macos ;; *) ff="" ;; esac
if [ -n "$ff" ]; then
  src="${FFMPEG_DIR:-build/ffmpeg/$ff}"
  if [ -f "$src/ffmpeg$ext" ] && [ -f "$src/FFMPEG-LICENCE.txt" ]; then
    cp "$src/ffmpeg$ext" "$src/FFMPEG-LICENCE.txt" build/bin/
    chmod +x "build/bin/ffmpeg$ext" # les artefacts de la CI perdent ce droit
  else
    echo "attention : pas de FFmpeg dans $src (scripts/ffmpeg-min/build.sh $ff) : l'installeur ne pourra pas être fait" >&2
  fi
fi
