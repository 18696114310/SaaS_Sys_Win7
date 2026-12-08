; SaaS_Sys_Win7 单安装包脚本（NSIS 3.x，生成物可在 Windows 7 SP1 x64 运行）
; 使用方法：先运行 scripts\build.bat 生成 dist，再用 NSIS 编译本脚本。

!define APP_NAME "SaaS_Sys_Win7"
!define APP_VERSION "0.1.0"
!define APP_PUBLISHER "SaaS_Sys_Win7"
!define APP_EXE "saas-sys-win7.exe"
!define SERVICE_NAME "SaaS_Sys_Win7"

Name "${APP_NAME} ${APP_VERSION}"
OutFile "..\..\dist\${APP_NAME}-${APP_VERSION}-setup.exe"
InstallDir "$PROGRAMFILES64\${APP_NAME}"
RequestExecutionLevel admin
SetCompressor /SOLID lzma

Page Directory
Page InstFiles
UninstPage UninstConfirm
UninstPage InstFiles

Section "Install"
  SetOutPath "$INSTDIR"
  File /r "..\..\dist\*.*"

  WriteUninstaller "$INSTDIR\uninstall.exe"

  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}" "DisplayName" "${APP_NAME} ${APP_VERSION}"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}" "Publisher" "${APP_PUBLISHER}"

  ExecWait '"$INSTDIR\${APP_EXE}" install'
  ExecWait '"$INSTDIR\${APP_EXE}" start'
  ExecWait '"$INSTDIR\firewall-add.bat"'

  DetailPrint "安装完成。访问 http://127.0.0.1:8080/ ，默认账号 admin / admin123。"
SectionEnd

Section "Uninstall"
  ExecWait '"$INSTDIR\${APP_EXE}" uninstall'
  Delete "$INSTDIR\uninstall.exe"
  RMDir /r "$INSTDIR"
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}"
  DetailPrint "服务已卸载。业务数据保留在 C:\ProgramData\SaaS_Sys_Win7，请确认备份后再决定是否删除。"
SectionEnd
