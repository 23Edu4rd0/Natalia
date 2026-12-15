; Per-user install, so no administrator prompt.
Unicode true
SetCompressor /SOLID lzma
SetCompressorDictSize 128
!include "MUI2.nsh"
!define NAME "Natália Modas"
!define DIR "NataliaModas"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\NataliaModas"

Name "${NAME}"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\${DIR}"
; Value name kept from earlier installers so updates find the old folder.
InstallDirRegKey HKCU "Software\${DIR}" "Pasta"
RequestExecutionLevel user
BrandingText "${NAME} ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${NAME}"
VIAddVersionKey "FileDescription" "Instalador ${NAME}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "CompanyName" "${NAME}"
VIAddVersionKey "LegalCopyright" "${NAME}"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_FINISHPAGE_RUN "$INSTDIR\NataliaModas.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Abrir a ${NAME} agora"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "PortugueseBR"

Section "Program"
  ; A running instance locks the .exe and the update would fail.
  nsExec::Exec 'taskkill /IM NataliaModas.exe /F'
  Sleep 500
  ; Clears leftovers of the Electron-based 8.0; store data lives elsewhere.
  RMDir /r "$INSTDIR"
  SetOutPath "$INSTDIR"
  File "${EXE}"
  WriteUninstaller "$INSTDIR\Desinstalar.exe"
  CreateShortcut "$SMPROGRAMS\${NAME}.lnk" "$INSTDIR\NataliaModas.exe" "" "$INSTDIR\NataliaModas.exe" 0
  CreateShortcut "$DESKTOP\${NAME}.lnk" "$INSTDIR\NataliaModas.exe" "" "$INSTDIR\NataliaModas.exe" 0
  WriteRegStr HKCU "Software\${DIR}" "Pasta" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "${NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\NataliaModas.exe"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\Desinstalar.exe"'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  nsExec::Exec 'taskkill /IM NataliaModas.exe /F'
  Sleep 500
  Delete "$SMPROGRAMS\${NAME}.lnk"
  Delete "$DESKTOP\${NAME}.lnk"
  RMDir /r "$INSTDIR"
  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "Software\${DIR}"
  ; Store data (AppData, Documents backups) is deliberately kept.
SectionEnd
