#!/bin/sh
# FFmpeg réduit, livré avec Tivicast sous Windows et macOS (plus de téléchargement de 82 Mo) : compilé depuis les sources
# officielles avec --disable-everything, puis seulement ce que Tivicast demande à FFmpeg (voir components.sh).
# Licence : LGPL 2.1 ou plus (ni --enable-gpl ni --enable-nonfree) ; FFMPEG-LICENCE.txt est rangé à côté du programme.
#
# Usage : scripts/ffmpeg-min/build.sh <cible> [dossier de sortie]
#   windows-x64  construction croisée depuis Linux (paquets : mingw-w64 nasm make pkg-config) ; encodeur h264_mf
#   macos        sur un Mac (outils Xcode), pour l'architecture du Mac ; encodeur h264_videotoolbox
#   linux-essai  sous Linux, pour essayer la liste des composants (pas livré) : encodeur mpeg2video à la place du H.264
# Sortie par défaut : build/ffmpeg/<cible>/ (ffmpeg ou ffmpeg.exe, FFMPEG-LICENCE.txt).
# Lourd : sur la machine de Guillaume, le passer sous « flock ~/Dev/.verrou-lourd » (JOBS=4 par défaut).
set -eu
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
. "$here/components.sh"
target="${1:?cible : windows-x64, macos ou linux-essai}"
out="${2:-$root/build/ffmpeg/$target}"
jobs="${JOBS:-4}"
work="${WORK:-$root/build/ffmpeg-src}"

mkdir -p "$work" "$out"
out="$(cd "$out" && pwd)"
tarball="$work/ffmpeg-$FFMPEG_VERSION.tar.xz"
if [ ! -f "$tarball" ]; then
  curl -fsSL -o "$tarball.part" "https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz"
  mv "$tarball.part" "$tarball"
fi
if command -v sha256sum >/dev/null; then sum="$(sha256sum "$tarball")"; else sum="$(shasum -a 256 "$tarball")"; fi
if [ "${sum%% *}" != "$FFMPEG_SHA256" ]; then
  echo "empreinte inattendue pour $tarball : ${sum%% *}" >&2
  rm -f "$tarball"
  exit 1
fi
src="$work/$target/ffmpeg-$FFMPEG_VERSION"
rm -rf "$work/$target"
mkdir -p "$work/$target"
tar -xJf "$tarball" -C "$work/$target"

# Les composants, au format de configure.
list() { printf %s "$*" | tr -s ' \n' ',' | sed 's/^,//;s/,$//'; }
encoders="$ENCODERS"
flags=""
exe=ffmpeg
strip=strip
case "$target" in
windows-x64)
  # --enable-d3d11va : l'encodeur h264_mf de FFmpeg 8 en a besoin pour compiler (ID3D11DeviceContext dans mfenc.c).
  encoders="$encoders h264_mf"
  flags="--target-os=mingw32 --arch=x86_64 --cross-prefix=x86_64-w64-mingw32- --enable-cross-compile
    --enable-w32threads --enable-mediafoundation --enable-d3d11va --extra-ldflags=-static"
  exe=ffmpeg.exe
  strip=x86_64-w64-mingw32-strip
  ;;
macos)
  encoders="$encoders h264_videotoolbox"
  flags="--enable-pthreads --enable-videotoolbox --extra-cflags=-mmacosx-version-min=11.0 --extra-ldflags=-mmacosx-version-min=11.0"
  ;;
linux-essai)
  encoders="$encoders mpeg2video"
  flags="--enable-pthreads"
  ;;
*)
  echo "cible inconnue : $target" >&2
  exit 1
  ;;
esac
command -v nasm >/dev/null || flags="$flags --disable-x86asm"
# --enable-small : 3,4 Mo au lieu de 6,1 (Linux) ; environ 25 % plus lent, encore 6 fois plus vite que le temps réel.
flags="$flags --enable-small ${EXTRA_FLAGS:-}"

cd "$src"
# shellcheck disable=SC2086 # flags : plusieurs options
./configure --prefix="$work/$target/installe" \
  --disable-everything --disable-autodetect --disable-doc --disable-debug \
  --disable-programs --enable-ffmpeg --disable-avdevice \
  --enable-avcodec --enable-avformat --enable-avfilter --enable-swscale --enable-swresample \
  --enable-static --disable-shared \
  --enable-protocol="$(list "$PROTOCOLS")" \
  --enable-demuxer="$(list "$DEMUXERS")" \
  --enable-decoder="$(list "$DECODERS")" \
  --enable-parser="$(list "$PARSERS")" \
  --enable-encoder="$(list "$encoders")" \
  --enable-muxer="$(list "$MUXERS")" \
  --enable-bsf="$(list "$BSFS")" \
  --enable-filter="$(list "$FILTERS")" \
  $flags
make -j"$jobs"
cp "$exe" "$out/$exe"
"$strip" "$out/$exe" 2>/dev/null || true

# Licence et d'où vient ce programme (la LGPL demande le texte de la licence et l'accès aux sources).
{
  echo "FFmpeg $FFMPEG_VERSION, version réduite pour Tivicast pour PC (Rollando Studio)"
  echo "FFmpeg $FFMPEG_VERSION, reduced build for Tivicast for PC (Rollando Studio)"
  echo
  echo "FFmpeg is free software licensed under the GNU Lesser General Public License, version 2.1 or later (full text"
  echo "below). This build uses no GPL or non-free part. FFmpeg is a trademark of Fabrice Bellard. https://ffmpeg.org"
  echo "Tivicast runs this program as a separate process; it is not linked to Tivicast."
  echo
  echo "Unmodified source code: https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz"
  echo "SHA-256: $FFMPEG_SHA256"
  echo "Build script (exact configuration): scripts/ffmpeg-min/ in https://github.com/rollandostudio/tivicast-desktop"
  echo
  echo "Configuration:"
  sed -n 's/^#define FFMPEG_CONFIGURATION "\(.*\)"$/\1/p' config.h | fold -w 118
  echo
  echo "------------------------------------------------------------------------------------------------------------"
  echo
  cat COPYING.LGPLv2.1
} > "$out/FFMPEG-LICENCE.txt"
ls -l "$out"
