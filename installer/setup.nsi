Unicode true
!include "MUI2.nsh"
Name "RepoRadar"
OutFile "..\dist\RepoRadar-Instalar.exe"
InstallDir "$LOCALAPPDATA\Programs\RepoRadar"
RequestExecutionLevel user
SetCompressor /SOLID lzma
!define UNKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\RepoRadar"
!define MUI_ICON "reporadar.ico"
!define MUI_UNICON "reporadar.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\RepoRadar.exe"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Spanish"

Section
  nsExec::Exec 'taskkill /F /IM RepoRadar.exe'
  SetOutPath "$INSTDIR"
  File "..\dist\RepoRadar.exe"
  WriteUninstaller "$INSTDIR\Desinstalar.exe"
  CreateShortcut "$SMPROGRAMS\RepoRadar.lnk" "$INSTDIR\RepoRadar.exe"
  CreateShortcut "$DESKTOP\RepoRadar.lnk" "$INSTDIR\RepoRadar.exe"
  WriteRegStr HKCU "${UNKEY}" "DisplayName" "RepoRadar"
  WriteRegStr HKCU "${UNKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNKEY}" "DisplayIcon" "$INSTDIR\RepoRadar.exe"
  WriteRegStr HKCU "${UNKEY}" "UninstallString" '"$INSTDIR\Desinstalar.exe"'
SectionEnd

Section "Uninstall"
  nsExec::Exec 'taskkill /F /IM RepoRadar.exe'
  Delete "$INSTDIR\RepoRadar.exe"
  Delete "$INSTDIR\Desinstalar.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\RepoRadar.lnk"
  Delete "$DESKTOP\RepoRadar.lnk"
  Delete "$APPDATA\RepoRadar\sesion.bin"
  Delete "$APPDATA\RepoRadar\informe.json"
  Delete "$APPDATA\RepoRadar\activo.url"
  RMDir "$APPDATA\RepoRadar"
  DeleteRegKey HKCU "${UNKEY}"
SectionEnd
