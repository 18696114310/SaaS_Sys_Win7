@echo off
setlocal
cd /d "%~dp0.."

set "GO=go"
where go >nul 2>nul
if errorlevel 1 set "GO=C:\Go\bin\go.exe"
if not exist "%GO%" (
  echo [ERROR] 未找到 Go 工具链。请安装 Go 1.20.x 并确保 go.exe 在 PATH 中。
  exit /b 1
)

for /f "tokens=3" %%v in ('"%GO%" version') do set "GOVER=%%v"
if not "%GOVER:~0,6%"=="go1.20" (
  echo [ERROR] 当前 Go 版本为 %GOVER%，Windows 7 仅支持 Go 1.20.x。请使用 Go 1.20.14 构建。
  exit /b 1
)

echo [INFO] 使用 %GO% (%GOVER%) 构建 Windows 7 兼容版本
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
set GOPROXY=https://goproxy.cn,direct

if not exist dist mkdir dist
call "%GO%" mod tidy
if errorlevel 1 exit /b 1
call "%GO%" build -trimpath -ldflags "-s -w" -o dist\saas-sys-win7.exe .\cmd\saas-sys-win7
if errorlevel 1 exit /b 1

copy /Y scripts\install.bat dist\install.bat >nul
copy /Y scripts\uninstall.bat dist\uninstall.bat >nul
copy /Y scripts\start.bat dist\start.bat >nul
copy /Y scripts\stop.bat dist\stop.bat >nul
copy /Y scripts\firewall-add.bat dist\firewall-add.bat >nul
copy /Y README.md dist\README.md >nul
copy /Y docs\win7-compatibility.md dist\win7-compatibility.md >nul

echo [OK] 构建完成：dist\saas-sys-win7.exe
echo [NEXT] 现场以管理员身份运行 dist\install.bat；如需单安装包，先安装 NSIS 后运行 installer\nsis\SaaS_Sys_Win7.nsi。
endlocal
