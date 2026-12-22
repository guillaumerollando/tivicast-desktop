; Installeur Windows : dans le compte de l'utilisateur, sans droits administrateur.
; makensis /DVERSION=1.2.3 packaging\windows\installer.nsi
Unicode true
!include "MUI2.nsh"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Tivicast"
Name "Tivicast pour PC"
OutFile "..\..\build\dist\Tivicast-${VERSION}-windows-x64.exe"
InstallDir "$LOCALAPPDATA\Programs\Tivicast"
RequestExecutionLevel user
SetCompressor /SOLID lzma
!define MUI_ICON "..\..\assets\icon.ico"
!define MUI_UNICON "..\..\assets\icon.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\tivicast-desktop.exe"
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "French"

Section
  ; Mise à jour : l'ancienne version se ferme proprement avant d'être remplacée.
  IfFileExists "$INSTDIR\tivicast-desktop.exe" 0 +3
    ExecWait '"$INSTDIR\tivicast-desktop.exe" --quit'
    Sleep 2000
  SetOutPath "$INSTDIR"
  File "..\..\build\bin\tivicast-desktop.exe"
  File "..\..\build\bin\tivicast-window.exe"
  ; FFmpeg réduit (LGPL) pour l'Ambiance, avec sa licence : scripts/ffmpeg-min.
  File "..\..\build\bin\ffmpeg.exe"
  File "..\..\build\bin\FFMPEG-LICENCE.txt"
  File "..\..\LICENSE"
  CreateShortcut "$SMPROGRAMS\Tivicast pour PC.lnk" "$INSTDIR\tivicast-desktop.exe"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKCU "${KEY}" "DisplayName" "Tivicast pour PC"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "Publisher" "Rollando Studio"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\tivicast-desktop.exe"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  ExecWait '"$INSTDIR\tivicast-desktop.exe" --quit'
  Sleep 2000
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Tivicast"
  DeleteRegKey HKCU "${KEY}"
  Delete "$SMPROGRAMS\Tivicast pour PC.lnk"
  Delete "$INSTDIR\tivicast-desktop.exe"
  Delete "$INSTDIR\tivicast-window.exe"
  Delete "$INSTDIR\ffmpeg.exe"
  Delete "$INSTDIR\FFMPEG-LICENCE.txt"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  ; Les réglages et téléphones reliés (dossier Tivicast de AppData\Local) restent : une réinstallation les retrouve.
SectionEnd
