Unicode true

!include "MUI2.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
!include "FileFunc.nsh"

!ifndef APP_VERSION
  !define APP_VERSION "1.0.1"
!endif
!ifndef STAGE_DIR
  !define STAGE_DIR "..\..\..\dist\win-installer\stage"
!endif
!ifndef OUTFILE
  !define OUTFILE "..\..\..\dist\win-installer\CloudflaredClient-Setup-1.0.1.exe"
!endif

!define PRODUCT_NAME "Cloudflared 客户端"
!define PRODUCT_EXE "cloudflared-client.exe"
!define COMPANY_NAME "Cloudflared Client"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\CloudflaredClient"
!define APP_REG_KEY "Software\CloudflaredClient"
!define AUTH_PROTO_KEY "Software\Classes\cloudflared-client-auth"

Name "${PRODUCT_NAME}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\CloudflaredClient"
InstallDirRegKey HKCU "${APP_REG_KEY}" "InstallDir"
RequestExecutionLevel user
ShowInstDetails show
ShowUninstDetails show
BrandingText "${PRODUCT_NAME}"

VIProductVersion "${APP_VERSION}.0"
VIFileVersion "${APP_VERSION}.0"
VIAddVersionKey "CompanyName" "${COMPANY_NAME}"
VIAddVersionKey "FileDescription" "${PRODUCT_NAME} 安装程序"
VIAddVersionKey "ProductVersion" "${APP_VERSION}"
VIAddVersionKey "FileVersion" "${APP_VERSION}"
VIAddVersionKey "LegalCopyright" "(c) 2026, ${COMPANY_NAME}"
VIAddVersionKey "ProductName" "${PRODUCT_NAME}"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "立即启动 ${PRODUCT_NAME}"
!define MUI_FINISHPAGE_NOAUTOCLOSE

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${AtLeastWin10}
    MessageBox MB_ICONSTOP "此程序需要 Windows 10 或更高版本。"
    Abort
  ${EndIf}
  ${IfNot} ${IsNativeAMD64}
    MessageBox MB_ICONSTOP "此安装包仅支持 64 位 Windows（AMD64）。"
    Abort
  ${EndIf}
FunctionEnd

Section "主程序" SEC_MAIN
  SetShellVarContext current
  SetOutPath "$INSTDIR"
  SetDetailsPrint both
  DetailPrint "正在复制主程序..."
  File "/oname=${PRODUCT_EXE}" "${STAGE_DIR}\cloudflared-client.exe"
  DetailPrint "正在复制内置 cloudflared..."
  File "/oname=cloudflared.exe" "${STAGE_DIR}\cloudflared.exe"
  File "/oname=README.txt" "${STAGE_DIR}\README.txt"
!if /FileExists "${STAGE_DIR}\MicrosoftEdgeWebview2Setup.exe"
  File "/oname=MicrosoftEdgeWebview2Setup.exe" "${STAGE_DIR}\MicrosoftEdgeWebview2Setup.exe"
!endif

  SetRegView 64
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ReadRegStr $1 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 == ""
  ${AndIf} $1 == ""
!if /FileExists "${STAGE_DIR}\MicrosoftEdgeWebview2Setup.exe"
    DetailPrint "正在安装 Microsoft Edge WebView2 Runtime..."
    ExecWait '"$INSTDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install' $2
    Delete "$INSTDIR\MicrosoftEdgeWebview2Setup.exe"
!else
    MessageBox MB_ICONEXCLAMATION "未检测到 Microsoft Edge WebView2 Runtime，程序可能无法启动。请安装 WebView2 Runtime 后重试。"
!endif
  ${EndIf}

  DetailPrint "正在创建快捷方式..."
  CreateDirectory "$SMPROGRAMS\${PRODUCT_NAME}"
  CreateShortcut "$SMPROGRAMS\${PRODUCT_NAME}\${PRODUCT_NAME}.lnk" "$INSTDIR\${PRODUCT_EXE}"
  CreateShortcut "$DESKTOP\${PRODUCT_NAME}.lnk" "$INSTDIR\${PRODUCT_EXE}"

  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\${PRODUCT_NAME}\卸载 ${PRODUCT_NAME}.lnk" "$INSTDIR\uninstall.exe"

  WriteRegStr HKCU "${APP_REG_KEY}" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${PRODUCT_NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "${COMPANY_NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${PRODUCT_EXE}"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize" "$0"
SectionEnd

Section "Uninstall"
  SetShellVarContext current
  Delete "$DESKTOP\${PRODUCT_NAME}.lnk"
  RMDir /r "$SMPROGRAMS\${PRODUCT_NAME}"
  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "${APP_REG_KEY}"
  DeleteRegKey HKCU "${AUTH_PROTO_KEY}"

  RMDir /r "$INSTDIR"

  IfSilent skipDataPrompt
  MessageBox MB_YESNO|MB_ICONQUESTION "是否同时删除本机保存的账号、证书和配置数据？$\n选择“否”将保留这些数据，方便下次安装继续使用。" IDNO skipDataPrompt
  RMDir /r "$LOCALAPPDATA\cloudflared-client"
skipDataPrompt:
SectionEnd
