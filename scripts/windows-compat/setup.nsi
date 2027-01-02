Unicode true
RequestExecutionLevel user
!include "MUI2.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
!define APP "SnowRemote Windows 7 (${ARCH})"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\SnowRemoteWin7"
Name "${APP} ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "SnowRemote"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "${APP} Setup"
VIAddVersionKey "LegalCopyright" "SnowRemote"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\SnowRemoteWin7"
SetCompressor zlib
AutoCloseWindow true
ShowInstDetails nevershow
!define MUI_COMPONENTSPAGE_NODESC
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
LangString Main ${LANG_ENGLISH} "Install and open SnowRemote (starts at sign-in by default)"
LangString Main ${LANG_SIMPCHINESE} "安装并打开 SnowRemote（默认登录后自启）"
LangString Link ${LANG_ENGLISH} "Desktop shortcut"
LangString Link ${LANG_SIMPCHINESE} "创建桌面快捷方式"
LangString Wrong ${LANG_ENGLISH} "Requires Windows 7 SP1 or newer and a supported processor (${ARCH})."
LangString Wrong ${LANG_SIMPCHINESE} "需要 Windows 7 SP1 或更高版本及兼容的处理器（${ARCH}）。"
LangString Busy ${LANG_ENGLISH} "Quit SnowRemote from the system tray and try again."
LangString Busy ${LANG_SIMPCHINESE} "请先从系统托盘退出 SnowRemote，再重试。"
Function .onInit
  ${IfNot} ${AtLeastWin7}
    Goto unsupported
  ${EndIf}
  ${If} ${IsWin7}
  ${AndIfNot} ${AtLeastServicePack} 1
    Goto unsupported
  ${EndIf}
!if "${ARCH}" == "amd64"
  ${IfNot} ${RunningX64}
    Goto unsupported
  ${EndIf}
!else
  System::Call 'kernel32::IsProcessorFeaturePresent(i 10)i.r0'
  StrCmp $0 0 unsupported
!endif
  Return
  unsupported:
  MessageBox MB_ICONSTOP|MB_OK "$(Wrong)"
  Abort
FunctionEnd
!macro CheckRunning
  IfFileExists "$INSTDIR\SnowRemote.exe" 0 done
  System::Call 'kernel32::CreateFileW(w "$INSTDIR\SnowRemote.exe", i 0x40000000, i 0, p 0, i 3, i 128, p 0)p.r0'
  StrCmp $0 -1 busy
  System::Call 'kernel32::CloseHandle(p r0)'
  Goto done
  busy:
  MessageBox MB_ICONSTOP|MB_OK "$(Busy)"
  Abort
  done:
!macroend
Section "$(Main)"
  SectionIn RO
  !insertmacro CheckRunning
  SetOutPath "$INSTDIR"
  File /r "${PAYLOAD}/*"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortCut "$SMPROGRAMS\SnowRemote Win7.lnk" "$INSTDIR\SnowRemote.exe"
  WriteRegStr HKCU "${KEY}" "DisplayName" "${APP}"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\SnowRemote.exe"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd
Section "$(Link)"
  CreateShortCut "$DESKTOP\SnowRemote Win7.lnk" "$INSTDIR\SnowRemote.exe"
SectionEnd
Function .onInstSuccess
  IfSilent +2
  Exec '"$INSTDIR\SnowRemote.exe"'
FunctionEnd
Section "Uninstall"
  !insertmacro CheckRunning
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "com.snowremote.app"
  StrCmp $0 '"$INSTDIR\SnowRemote.exe" --mygo-opened-at-login' 0 +2
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "com.snowremote.app"
  DeleteRegKey HKCU "${KEY}"
  Delete "$DESKTOP\SnowRemote Win7.lnk"
  Delete "$SMPROGRAMS\SnowRemote Win7.lnk"
  Delete "$INSTDIR\SnowRemote.exe"
  Delete "$INSTDIR\snowremoted.exe"
  Delete "$INSTDIR\ghostty-vt.dll"
  Delete "$INSTDIR\icon.png"
  Delete "$INSTDIR\.mygo-files"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\Go-LICENSE.txt"
  Delete "$INSTDIR\MyGo-LICENSE.txt"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
