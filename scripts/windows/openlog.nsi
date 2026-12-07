; OpenLog installer for Windows (NSIS 3). scripts/build-windows.sh runs
; makensis with:
;   VERSION     the version, e.g. 1.0.0
;   VERSIONNUMS the version as four numbers, e.g. 1.0.0.0
;   SRC         the folder with openlog-desktop.exe, openlog.exe,
;               openlog-server.exe, openlog-server-desktop.exe, openlog.ico,
;               LICENSE.txt and THIRD_PARTY_LICENSES.txt
;   OUTFILE     the installer to write
;
; It installs for all users in Program Files\OpenLog, adds Start menu
; shortcuts (OpenLog, OpenLog Server) (a desktop shortcut on request) and an entry in Installed apps.
; Installing a newer version over an older one replaces the programs.
; Settings and logs, which live in the user's folders, are never touched.

Unicode true
SetCompressor /SOLID lzma
RequestExecutionLevel admin

!include "MUI2.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"

!define APPNAME "OpenLog"
!define PUBLISHER "muumif"
!define UNINSTKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APPNAME}"

Name "${APPNAME} ${VERSION}"
OutFile "${OUTFILE}"
InstallDir "$PROGRAMFILES64\${APPNAME}"
InstallDirRegKey HKLM "Software\${APPNAME}" "InstallDir"

VIProductVersion "${VERSIONNUMS}"
VIFileVersion "${VERSIONNUMS}"
VIAddVersionKey "ProductName" "${APPNAME}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "${APPNAME} ${VERSION} installer"
VIAddVersionKey "CompanyName" "${PUBLISHER}"
VIAddVersionKey "LegalCopyright" "Copyright (C) 2026 muumif, GPL-3.0-or-later"

!define MUI_ICON "${SRC}\openlog.ico"
!define MUI_UNICON "${SRC}\openlog.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\openlog-desktop.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Start ${APPNAME}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "${SRC}\LICENSE.txt"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
	${IfNot} ${RunningX64}
		MessageBox MB_ICONSTOP "${APPNAME} needs 64-bit Windows."
		Abort
	${EndIf}
	SetRegView 64
FunctionEnd

Function un.onInit
	SetRegView 64
FunctionEnd

Section "${APPNAME}" SecMain
	SectionIn RO
	SetShellVarContext all
	SetOutPath "$INSTDIR"
	File "${SRC}\openlog-desktop.exe"
	File "${SRC}\openlog.exe"
	File "${SRC}\openlog-server.exe"
	File "${SRC}\openlog-server-desktop.exe"
	File "${SRC}\openlog.ico"
	File "${SRC}\LICENSE.txt"
	File "${SRC}\THIRD_PARTY_LICENSES.txt"
	WriteUninstaller "$INSTDIR\uninstall.exe"

	CreateShortcut "$SMPROGRAMS\${APPNAME}.lnk" "$INSTDIR\openlog-desktop.exe" "" "$INSTDIR\openlog-desktop.exe" 0
	CreateShortcut "$SMPROGRAMS\${APPNAME} Server.lnk" "$INSTDIR\openlog-server-desktop.exe" "" "$INSTDIR\openlog-server-desktop.exe" 0

	WriteRegStr HKLM "Software\${APPNAME}" "InstallDir" "$INSTDIR"
	WriteRegStr HKLM "${UNINSTKEY}" "DisplayName" "${APPNAME}"
	WriteRegStr HKLM "${UNINSTKEY}" "DisplayVersion" "${VERSION}"
	WriteRegStr HKLM "${UNINSTKEY}" "Publisher" "${PUBLISHER}"
	WriteRegStr HKLM "${UNINSTKEY}" "DisplayIcon" "$INSTDIR\openlog-desktop.exe"
	WriteRegStr HKLM "${UNINSTKEY}" "InstallLocation" "$INSTDIR"
	WriteRegStr HKLM "${UNINSTKEY}" "URLInfoAbout" "https://github.com/muumif/openlog"
	WriteRegStr HKLM "${UNINSTKEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
	WriteRegStr HKLM "${UNINSTKEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
	WriteRegDWORD HKLM "${UNINSTKEY}" "NoModify" 1
	WriteRegDWORD HKLM "${UNINSTKEY}" "NoRepair" 1
	${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
	IntFmt $0 "0x%08X" $0
	WriteRegDWORD HKLM "${UNINSTKEY}" "EstimatedSize" "$0"
SectionEnd

Section /o "Desktop shortcut" SecDesktop
	SetShellVarContext all
	CreateShortcut "$DESKTOP\${APPNAME}.lnk" "$INSTDIR\openlog-desktop.exe" "" "$INSTDIR\openlog-desktop.exe" 0
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
	!insertmacro MUI_DESCRIPTION_TEXT ${SecMain} "The ${APPNAME} desktop application, command line and multi-op network server."
	!insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} "A shortcut on the desktop."
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
	SetShellVarContext all
	Delete "$SMPROGRAMS\${APPNAME}.lnk"
	Delete "$SMPROGRAMS\${APPNAME} Server.lnk"
	Delete "$DESKTOP\${APPNAME}.lnk"
	Delete "$INSTDIR\openlog-desktop.exe"
	Delete "$INSTDIR\openlog.exe"
	Delete "$INSTDIR\openlog-server.exe"
	Delete "$INSTDIR\openlog-server-desktop.exe"
	Delete "$INSTDIR\openlog.ico"
	Delete "$INSTDIR\LICENSE.txt"
	Delete "$INSTDIR\THIRD_PARTY_LICENSES.txt"
	Delete "$INSTDIR\uninstall.exe"
	RMDir "$INSTDIR"
	DeleteRegKey HKLM "${UNINSTKEY}"
	DeleteRegKey HKLM "Software\${APPNAME}"
SectionEnd
