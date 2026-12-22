#!/bin/bash
# Ajoute les fichiers d'une plateforme à la version GitHub de l'étiquette en cours, dès que sa construction est finie,
# sans attendre les autres : les machines Mac de GitHub sont parfois saturées des heures, Windows et Linux sortent
# quand même. La version reste en brouillon tant que Windows et Linux n'y sont pas tous les deux, puis devient la
# dernière version publiée ; le Mac s'y ajoute quand il arrive. Usage : scripts/publier-version.sh <dossier>
set -euo pipefail
tag="$GITHUB_REF_NAME"; repo="$GITHUB_REPOSITORY"
cd "$1"
# Noms sans numéro de version : la page rollandostudio.com/tivicast/pc pointe vers releases/latest/download/<nom>.
for f in *; do
  case "$f" in
    *-windows-x64.exe) mv "$f" Tivicast-windows-x64.exe ;;
    *-macos-arm64.dmg) mv "$f" Tivicast-macos-arm64.dmg ;;
    *-x86_64.AppImage) mv "$f" Tivicast-x86_64.AppImage ;;
    *_amd64.deb) mv "$f" tivicast-desktop_amd64.deb ;;
    *) echo "fichier inattendu : $f" >&2; exit 1 ;;
  esac
done
ls -l
if ! gh release view "$tag" --repo "$repo" >/dev/null 2>&1; then
  gh release create "$tag" --repo "$repo" --draft --title "Tivicast pour PC ${tag#v}" --generate-notes || true
fi
gh release upload "$tag" --repo "$repo" --clobber ./*
# Empreintes de tous les fichiers de la version. Deux plateformes peuvent finir en même temps : on recommence tant
# que la liste des fichiers a changé pendant le calcul.
for essai in 1 2 3 4 5; do
  noms() { gh release view "$tag" --repo "$repo" --json assets --jq '[.assets[].name|select(.!="SHA256SUMS.txt")]|sort|join(" ")'; }
  avant="$(noms)"
  rm -rf ../tous && mkdir ../tous
  gh release download "$tag" --repo "$repo" --dir ../tous --pattern '*'
  # Calculé hors du dossier, en ne prenant que les programmes : sous Windows, le fichier d'empreintes se retrouvait
  # dans sa propre liste (vu sur la 1.0.2).
  rm -f ../tous/SHA256SUMS.txt ../SHA256SUMS.txt
  (cd ../tous && if command -v sha256sum >/dev/null; then sha256sum -- *; else shasum -a 256 -- *; fi) | tr -d '*' | sed 's/  */  /' > ../SHA256SUMS.txt
  cat ../SHA256SUMS.txt
  gh release upload "$tag" --repo "$repo" --clobber ../SHA256SUMS.txt
  [ "$(noms)" = "$avant" ] && break
  sleep $((RANDOM % 20 + 5))
done
# Windows et Linux présents : la version est publiée (et devient « latest »).
present="$(gh release view "$tag" --repo "$repo" --json assets --jq '[.assets[].name]|join(" ")')"
brouillon="$(gh release view "$tag" --repo "$repo" --json isDraft --jq .isDraft)"
if [ "$brouillon" = true ]; then
  for f in Tivicast-windows-x64.exe tivicast-desktop_amd64.deb Tivicast-x86_64.AppImage; do
    case " $present " in *" $f "*) ;; *) echo "en attente de $f : la version reste en brouillon"; exit 0 ;; esac
  done
  gh release edit "$tag" --repo "$repo" --draft=false --latest
  echo "version $tag publiée"
fi
