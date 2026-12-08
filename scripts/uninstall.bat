@echo off
setlocal
cd /d "%~dp0"

net session >nul 2>&1
if errorlevel 1 (
  echo [ERROR] 请以管理员身份运行本脚本。
  exit /b 1
)

echo [INFO] 停止并删除 Windows 服务...
saas-sys-win7.exe uninstall
if errorlevel 1 exit /b 1

echo.
echo [OK] 服务已卸载。业务数据保留在 C:\ProgramData\SaaS_Sys_Win7，不会自动删除。
echo 如需彻底清理，请人工确认备份后再删除该目录。
endlocal
