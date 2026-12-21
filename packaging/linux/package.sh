#!/bin/sh
# .deb et AppImage à partir de build/bin. Usage : packaging/linux/package.sh <version> [chemin d'appimagetool]
set -eu
cd "$(dirname "$0")/../.."
export VERSION="$1"
mkdir -p build/dist
go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2 package -f packaging/linux/nfpm.yaml -p deb -t "build/dist/tivicast-desktop_${VERSION}_amd64.deb"
[ $# -ge 2 ] || exit 0
app=build/AppDir
id=com.rollandostudio.tivicast-desktop
mkdir -p "$app/usr/bin"
cp build/bin/tivicast-desktop build/bin/tivicast-window "$app/usr/bin/"
cp "packaging/linux/$id.desktop" "$app/"
cp assets/icon.png "$app/$id.png"
ln -sf usr/bin/tivicast-desktop "$app/AppRun"
# WebKitGTK n'est pas embarqué (plus de 100 Mo) : il faut celui du système, présent sur Ubuntu 24.04 et suivants.
ARCH=x86_64 "$2" --appimage-extract-and-run "$app" "build/dist/Tivicast-${VERSION}-x86_64.AppImage"
