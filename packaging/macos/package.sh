#!/bin/sh
# .app puis .dmg à partir de build/bin. Usage : packaging/macos/package.sh <version>.
# Signé et notarisé si MACOS_SIGN_IDENTITY (et APPLE_API_KEY…) sont donnés, sinon signature ad hoc.
set -eu
cd "$(dirname "$0")/../.."
app="build/dmg/Tivicast.app/Contents"
mkdir -p "$app/MacOS" "$app/Resources" build/dist build/icon.iconset
cp build/bin/tivicast-desktop build/bin/tivicast-window "$app/MacOS/"
# FFmpeg réduit (LGPL) pour l'Ambiance, à côté des programmes ; sa licence dans Resources (scripts/ffmpeg-min).
cp build/bin/ffmpeg "$app/MacOS/"
cp build/bin/FFMPEG-LICENCE.txt "$app/Resources/"
for s in 16 32 128 256 512; do sips -z $s $s assets/icon.png --out "build/icon.iconset/icon_${s}x${s}.png" >/dev/null; done
iconutil -c icns build/icon.iconset -o "$app/Resources/icon.icns"
cat > "$app/Info.plist" <<P
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Tivicast</string>
<key>CFBundleIdentifier</key><string>com.rollandostudio.tivicast-desktop</string>
<key>CFBundleExecutable</key><string>tivicast-desktop</string>
<key>CFBundleIconFile</key><string>icon</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$1</string>
<key>CFBundleVersion</key><string>$1</string>
<key>LSUIElement</key><true/>
<key>NSLocalNetworkUsageDescription</key><string>Tivicast envoie tes films à ton téléphone et à ta télé, sur ton réseau.</string>
<key>NSBonjourServices</key><array><string>_tivicast-pc._tcp</string></array>
</dict></plist>
P
dmg="build/dist/Tivicast-$1-macos-$(uname -m).dmg"
ln -sf /Applications build/dmg/Applications
if [ -z "${MACOS_SIGN_IDENTITY:-}" ]; then
  # Sans certificat : signature « ad hoc » (le Mac avertit au premier lancement).
  codesign --force --deep --sign - build/dmg/Tivicast.app
  hdiutil create -volname Tivicast -srcfolder build/dmg -ov -format UDZO "$dmg"
  exit 0
fi
# Avec le certificat « Developer ID Application » du studio (trousseau préparé par la CI) : chaque programme, puis le
# paquet, en « hardened runtime » avec horodatage, comme Apple l'exige pour la notarisation.
for f in ffmpeg tivicast-window tivicast-desktop; do
  codesign --force --options runtime --timestamp --sign "$MACOS_SIGN_IDENTITY" "$app/MacOS/$f"
done
codesign --force --options runtime --timestamp --sign "$MACOS_SIGN_IDENTITY" build/dmg/Tivicast.app
codesign --verify --strict --verbose=2 build/dmg/Tivicast.app
hdiutil create -volname Tivicast -srcfolder build/dmg -ov -format UDZO "$dmg"
codesign --force --timestamp --sign "$MACOS_SIGN_IDENTITY" "$dmg"
# Notarisation par la clé de l'API App Store Connect (APPLE_API_KEY : chemin du fichier .p8), puis le ticket agrafé à
# l'image : le Mac l'ouvre sans avertissement, même hors ligne.
if [ -n "${APPLE_API_KEY:-}" ]; then
  xcrun notarytool submit "$dmg" --key "$APPLE_API_KEY" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER" --wait
  xcrun stapler staple "$dmg"
  spctl --assess --type open --context context:primary-signature --verbose=2 "$dmg"
fi
