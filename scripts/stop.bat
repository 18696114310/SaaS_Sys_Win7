@echo off
cd /d "%~dp0"
saas-sys-win7.exe stop
if errorlevel 1 exit /b 1
echo [OK] 服务已停止。
