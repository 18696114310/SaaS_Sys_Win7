@echo off
setlocal enabledelayedexpansion
rem ---------------------------------------------------------------
rem  reset-data.bat  --  wipe local database and start from scratch
rem  usage:  scripts\reset-data.bat          (default data dir)
rem          scripts\reset-data.bat D:\data  (custom -data-dir)
rem  what it does:
rem    1) stops the service / running exe
rem    2) copies saas.db, saas.db-wal, saas.db-shm into backups\reset-<time>\
rem    3) deletes them so the next start rebuilds a clean database
rem    4) starts the service again
rem  note: users are also recreated -- login is admin / admin123
rem        shop-id.txt / update-token.txt are kept as they are
rem ---------------------------------------------------------------

set "ROOT=%~dp0.."
set "DATA=%~1"
if "%DATA%"=="" set "DATA=%ProgramData%\SaaS_Sys_Win7"

set "EXE=%ROOT%\dist\saas-sys-win7.exe"

echo [INFO] data dir: %DATA%
if not exist "%DATA%\saas.db" (
  echo [WARN] no saas.db in that folder, nothing to reset.
  goto :start_app
)

rem ---- 1) stop ----
if exist "%EXE%" (
  "%EXE%" stop >nul 2>nul
)
taskkill /IM saas-sys-win7.exe /F >nul 2>nul
ping -n 3 127.0.0.1 >nul

rem ---- 2) backup ----
for /f "tokens=2 delims==" %%a in ('wmic os get localdatetime /value ^| find "="') do set "TS=%%a"
set "TS=!TS:~0,8!-!TS:~8,6!"
set "BAK=%DATA%\backups\reset-!TS!"
if not exist "!BAK!" mkdir "!BAK!"
copy /Y "%DATA%\saas.db" "!BAK!\saas.db" >nul
if exist "%DATA%\saas.db-wal" copy /Y "%DATA%\saas.db-wal" "!BAK!\saas.db-wal" >nul
if exist "%DATA%\saas.db-shm" copy /Y "%DATA%\saas.db-shm" "!BAK!\saas.db-shm" >nul
echo [OK] backup copied to !BAK!

rem ---- 3) delete ----
del /F /Q "%DATA%\saas.db" >nul 2>nul
del /F /Q "%DATA%\saas.db-wal" >nul 2>nul
del /F /Q "%DATA%\saas.db-shm" >nul 2>nul
echo [OK] database removed

:start_app
rem ---- 4) start ----
if exist "%EXE%" (
  "%EXE%" start >nul 2>nul
  if errorlevel 1 (
    echo [INFO] service not installed, launching exe in console mode...
    start "" "%EXE%"
  )
)
echo [DONE] clean database will be created on next start.
echo        default login: admin / admin123
echo        remember to change the password after login.
endlocal
