@echo off
cd /d "%~dp0"
saas-sys-win7.exe start
if errorlevel 1 exit /b 1
echo [OK] 服务已启动，访问 http://127.0.0.1:8080/
