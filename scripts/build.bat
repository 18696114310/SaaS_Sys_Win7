@echo off
setlocal
cd /d "%~dp0.."

rem ---- version: arg > env VERSION > default ----
rem usage 1: scripts\build.bat v0.2.2
rem usage 2: set VERSION=0.2.2  then  scripts\build.bat
rem usage 3: double click, uses the default below
set "VER=%~1"
if "%VER%"=="" set "VER=%VERSION%"
if "%VER%"=="" set "VER=0.2.2"
rem strip leading v because the app prints version as "v%s"
if /i "%VER:~0,1%"=="v" set "VER=%VER:~1%"

rem ---- locate go toolchain ----
rem do NOT test if not exist "%GO%": when GO=go it is a PATH command, not a file,
rem that check would reject a correctly installed machine.
set "GO="
where go >nul 2>nul
if not errorlevel 1 set "GO=go"
if not defined GO if exist "C:\Program Files\Go\bin\go.exe" set "GO=C:\Program Files\Go\bin\go.exe"
if not defined GO if exist "C:\Go\bin\go.exe" set "GO=C:\Go\bin\go.exe"
if not defined GO (
  echo [ERROR] Go toolchain not found. Install Go 1.20.x or put go.exe in PATH.
  echo         download: https://mirrors.aliyun.com/golang/go1.20.14.windows-amd64.zip
  exit /b 1
)

for /f "tokens=3" %%v in ('"%GO%" version') do set "GOVER=%%v"
if not "%GOVER:~0,6%"=="go1.20" (
  echo [ERROR] Go %GOVER% is not supported. Windows 7 requires Go 1.20.x, use 1.20.14.
  exit /b 1
)

echo [INFO] toolchain %GOVER%    version %VER%
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
set GOPROXY=https://goproxy.cn,direct

if not exist dist mkdir dist
call "%GO%" mod tidy
if errorlevel 1 exit /b 1

rem -X main.version sets the version the exe reports. Without it main.go falls
rem back to 0.1.0 and the client update check goes wrong.
call "%GO%" build -trimpath -ldflags "-s -w -X main.version=%VER%" -o dist\saas-sys-win7.exe .\cmd\saas-sys-win7
if errorlevel 1 exit /b 1

copy /Y scripts\install.bat dist\install.bat >nul
copy /Y scripts\uninstall.bat dist\uninstall.bat >nul
copy /Y scripts\start.bat dist\start.bat >nul
copy /Y scripts\stop.bat dist\stop.bat >nul
copy /Y scripts\firewall-add.bat dist\firewall-add.bat >nul
copy /Y README.md dist\README.md >nul
copy /Y docs\win7-compatibility.md dist\win7-compatibility.md >nul

echo [OK] built dist\saas-sys-win7.exe  v%VER%
echo [NEXT] run dist\install.bat as administrator; for a single setup package install NSIS then run installer\nsis\SaaS_Sys_Win7.nsi
endlocal
