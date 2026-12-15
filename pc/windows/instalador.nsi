; Instalador da Natália Modas para Windows (só para o usuário atual: não pede senha de administrador).
Unicode true
SetCompressor /SOLID lzma
SetCompressorDictSize 128
!include "MUI2.nsh"
!define NOME "Natália Modas"
!define PASTA "NataliaModas"
!define DESINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\NataliaModas"

Name "${NOME}"
OutFile "${SAIDA}"
InstallDir "$LOCALAPPDATA\Programs\${PASTA}"
InstallDirRegKey HKCU "Software\${PASTA}" "Pasta"
RequestExecutionLevel user
BrandingText "${NOME} ${VERSAO}"
VIProductVersion "${VERSAO}.0"
VIAddVersionKey "ProductName" "${NOME}"
VIAddVersionKey "FileDescription" "Instalador ${NOME}"
VIAddVersionKey "FileVersion" "${VERSAO}"
VIAddVersionKey "ProductVersion" "${VERSAO}"
VIAddVersionKey "CompanyName" "${NOME}"
VIAddVersionKey "LegalCopyright" "${NOME}"

!define MUI_ICON "${ICONE}"
!define MUI_UNICON "${ICONE}"
!define MUI_FINISHPAGE_RUN "$INSTDIR\NataliaModas.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Abrir a ${NOME} agora"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "PortugueseBR"

Section "Programa"
  ; fecha o programa se estiver aberto (para poder atualizar)
  nsExec::Exec 'taskkill /IM NataliaModas.exe /F'
  Sleep 500
  ; a versão 8.0 era feita com Electron: tira tudo o que ela deixou (os dados ficam em outra pasta)
  RMDir /r "$INSTDIR"
  SetOutPath "$INSTDIR"
  File "${EXE}"
  WriteUninstaller "$INSTDIR\Desinstalar.exe"
  CreateShortcut "$SMPROGRAMS\${NOME}.lnk" "$INSTDIR\NataliaModas.exe" "" "$INSTDIR\NataliaModas.exe" 0
  CreateShortcut "$DESKTOP\${NOME}.lnk" "$INSTDIR\NataliaModas.exe" "" "$INSTDIR\NataliaModas.exe" 0
  WriteRegStr HKCU "Software\${PASTA}" "Pasta" "$INSTDIR"
  WriteRegStr HKCU "${DESINST}" "DisplayName" "${NOME}"
  WriteRegStr HKCU "${DESINST}" "DisplayVersion" "${VERSAO}"
  WriteRegStr HKCU "${DESINST}" "Publisher" "${NOME}"
  WriteRegStr HKCU "${DESINST}" "DisplayIcon" "$INSTDIR\NataliaModas.exe"
  WriteRegStr HKCU "${DESINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${DESINST}" "UninstallString" '"$INSTDIR\Desinstalar.exe"'
  WriteRegDWORD HKCU "${DESINST}" "NoModify" 1
  WriteRegDWORD HKCU "${DESINST}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  nsExec::Exec 'taskkill /IM NataliaModas.exe /F'
  Sleep 500
  Delete "$SMPROGRAMS\${NOME}.lnk"
  Delete "$DESKTOP\${NOME}.lnk"
  RMDir /r "$INSTDIR"
  DeleteRegKey HKCU "${DESINST}"
  DeleteRegKey HKCU "Software\${PASTA}"
  ; os dados da loja (vendas, peças, certificado, backups em Documentos) NÃO são apagados
SectionEnd
