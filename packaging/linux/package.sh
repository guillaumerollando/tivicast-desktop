#!/bin/sh
# .deb et AppImage à partir de build/bin. Usage : packaging/linux/package.sh <version> [chemin d'appimagetool]
set -eu
cd "$(dirname "$0")/../.."
export VERSION="$1"
mkdir -p build/dist build/linux
# Fiche metainfo avec le numéro et la date de cette version.
sed -e "s/\${VERSION}/$VERSION/" -e "s/\${DATE}/$(date -u +%Y-%m-%d)/" packaging/linux/com.rollandostudio.tivicast-desktop.metainfo.xml > build/linux/com.rollandostudio.tivicast-desktop.metainfo.xml
deb="build/dist/tivicast-desktop_${VERSION}_amd64.deb"
go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2 package -f packaging/linux/nfpm.yaml -p deb -t "$deb"
# Recompressé par dpkg-deb en xz -9 : les deux programmes ont beaucoup en commun (Go, polices, langues), qu'une seule
# archive compressée d'un bloc ne garde qu'une fois. Mesuré le 2026-12-22 : 13,8 Mo (gzip de nfpm) → 7,3 Mo ; le xz de
# nfpm ne donnait que 12,3 Mo. Contenu identique, vérifié octet par octet.
if command -v dpkg-deb >/dev/null; then
  rm -rf build/deb
  dpkg-deb -R "$deb" build/deb
  dpkg-deb --root-owner-group -Zxz -z9 -b build/deb "$deb" >/dev/null
  rm -rf build/deb
fi
[ $# -ge 2 ] || exit 0
app=build/AppDir
id=com.rollandostudio.tivicast-desktop
mkdir -p "$app/usr/bin"
cp build/bin/tivicast-desktop build/bin/tivicast-window "$app/usr/bin/"
cp "packaging/linux/$id.desktop" "$app/"
# Fiche metainfo et son lanceur à leur place standard : appimagetool vérifie que l'une trouve l'autre.
mkdir -p "$app/usr/share/metainfo" "$app/usr/share/applications"
cp "build/linux/$id.metainfo.xml" "$app/usr/share/metainfo/$id.appdata.xml"
cp "packaging/linux/$id.desktop" "$app/usr/share/applications/"
cp assets/icon.png "$app/$id.png"
ln -sf usr/bin/tivicast-desktop "$app/AppRun"
# WebKitGTK n'est pas embarqué (plus de 100 Mo) : il faut celui du système, présent sur Ubuntu 24.04 et suivants.
ARCH=x86_64 "$2" --appimage-extract-and-run "$app" "build/dist/Tivicast-${VERSION}-x86_64.AppImage"
