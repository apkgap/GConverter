Unicode true
RequestExecutionLevel user
ManifestDPIAware true

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "Sections.nsh"
!include "FileFunc.nsh"
!include "x64.nsh"

!define PRODUCT "GConverter"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\GConverter"
!define WEBVIEW_CLIENT "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "${PRODUCT} ${PRODUCT_VERSION}"
OutFile "${SETUP_EXE}"
InstallDir "$LOCALAPPDATA\Programs\GConverter"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
SetCompressor /SOLID lzma
VIProductVersion "${PRODUCT_VERSION}.0"
VIAddVersionKey "ProductName" "${PRODUCT}"
VIAddVersionKey "FileDescription" "GConverter Windows Setup"
VIAddVersionKey "FileVersion" "${PRODUCT_VERSION}"
VIAddVersionKey "LegalCopyright" "Copyright 2026 GConverter contributors"

!define MUI_ICON "${PRODUCT_ICON}"
!define MUI_UNICON "${PRODUCT_ICON}"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\gconverter.exe"
!define MUI_FINISHPAGE_RUN_NOTCHECKED
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

!macro RemoveOwnedExplorerMenu
  ReadRegStr $0 HKCU "Software\GConverter" "Path"
  ${If} $0 == ""
    ReadRegStr $1 HKCU "Software\Classes\*\shell\GConverter" "Icon"
    ${If} $1 == "$INSTDIR\gconverter.exe,0"
      StrCpy $0 "$INSTDIR\gconverter.exe"
    ${EndIf}
  ${EndIf}
  ${If} $0 == "$INSTDIR\gconverter.exe"
    ${If} ${FileExists} "$INSTDIR\gconverter.exe"
      ClearErrors
      ExecWait '"$INSTDIR\gconverter.exe" --unregister-shell-extension "$INSTDIR\gconverter.exe"' $1
      ${If} ${Errors}
      ${OrIf} $1 != 0
        MessageBox MB_OK|MB_ICONEXCLAMATION "The Explorer menu could not be removed. Close File Explorer menus and try again." /SD IDOK
        SetErrorLevel 1
        Abort
      ${EndIf}
    ${Else}
      DeleteRegKey HKCU "Software\Classes\*\shell\GConverter"
      DeleteRegKey HKCU "Software\Classes\Directory\shell\GConverter"
      DeleteRegKey HKCU "Software\Classes\Drive\shell\GConverter"
      DeleteRegValue HKCU "Software\GConverter" "Path"
      DeleteRegKey /ifempty HKCU "Software\GConverter"
      System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0x2000, p 0, p 0)'
    ${EndIf}
  ${EndIf}
!macroend

Section "GConverter (required)" ProgramFiles
  SectionIn RO
  Call EnsureWebView
  SetOutPath "$INSTDIR"
  File "${PAYLOAD}\gconverter.exe"
  File "${PAYLOAD}\gconverter-launcher.exe"
  File "${PAYLOAD}\ffmpeg.exe"
  File "${PAYLOAD}\LICENSE.md"
  File "${PAYLOAD}\THIRD_PARTY.md"
  File "${PAYLOAD}\ffmpeg-LICENSE.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\GConverter.lnk" "$INSTDIR\gconverter.exe" "" "$INSTDIR\gconverter.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${PRODUCT}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${PRODUCT_VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\gconverter.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "apkgap"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section "Add GConverter to the File Explorer context menu" ExplorerMenu
  ClearErrors
  ExecWait '"$INSTDIR\gconverter.exe" --register-shell-extension "$INSTDIR\gconverter.exe"' $0
  ${If} ${Errors}
  ${OrIf} $0 != 0
    SetErrorLevel 1
    MessageBox MB_OK|MB_ICONEXCLAMATION "GConverter was installed, but its Explorer menu could not be added. You can retry in GConverter settings." /SD IDOK
  ${EndIf}
SectionEnd

Section "-Apply Explorer choice"
  ${IfNot} ${SectionIsSelected} ${ExplorerMenu}
    !insertmacro RemoveOwnedExplorerMenu
  ${EndIf}
SectionEnd

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "This installer requires 64-bit Windows." /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
  SetShellVarContext current
  SetRegView 64
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "InstallLocation"
  ${If} $0 == "$INSTDIR"
    ReadRegStr $1 HKCU "Software\GConverter" "Path"
    ${If} $1 != "$INSTDIR\gconverter.exe"
      !insertmacro UnselectSection ${ExplorerMenu}
    ${EndIf}
  ${EndIf}
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/NOEXPLORER" $1
  ${IfNot} ${Errors}
    !insertmacro UnselectSection ${ExplorerMenu}
  ${EndIf}
FunctionEnd

Function ReadWebViewVersion
  SetRegView 32
  ReadRegStr $1 HKLM "${WEBVIEW_CLIENT}" "pv"
  SetRegView 64
  ${If} $1 == ""
  ${OrIf} $1 == "0.0.0.0"
    ReadRegStr $1 HKCU "${WEBVIEW_CLIENT}" "pv"
  ${EndIf}
  ${If} $1 == "0.0.0.0"
    StrCpy $1 ""
  ${EndIf}
FunctionEnd

Function EnsureWebView
  Call ReadWebViewVersion
  ${If} $1 != ""
    Return
  ${EndIf}
  DetailPrint "Installing Microsoft Edge WebView2 Runtime"
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File /oname=WebView2Setup.exe "${WEBVIEW_SETUP}"
  ClearErrors
  ExecWait '"$PLUGINSDIR\WebView2Setup.exe" /silent /install' $0
  ${If} ${Errors}
    StrCpy $0 "could not start"
  ${EndIf}
  Call ReadWebViewVersion
  ${If} $1 == ""
    MessageBox MB_OK|MB_ICONSTOP "WebView2 Runtime was not detected after setup ($0). Connect to the internet and run GConverter Setup again." /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
FunctionEnd

Section "Uninstall"
  SetShellVarContext current
  SetRegView 64
  !insertmacro RemoveOwnedExplorerMenu
  Delete "$SMPROGRAMS\GConverter.lnk"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  Delete "$INSTDIR\gconverter.exe"
  Delete "$INSTDIR\gconverter-launcher.exe"
  Delete "$INSTDIR\ffmpeg.exe"
  Delete "$INSTDIR\LICENSE.md"
  Delete "$INSTDIR\THIRD_PARTY.md"
  Delete "$INSTDIR\ffmpeg-LICENSE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
