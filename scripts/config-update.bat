@echo off
setlocal
cd /d "%~dp0"

net session >nul 2>&1
if errorlevel 1 (
  echo [ERROR] 请以管理员身份运行本脚本（右键 - 以管理员身份运行）。
  exit /b 1
)

set "DATA=%ProgramData%\SaaS_Sys_Win7"
if not exist "%DATA%" mkdir "%DATA%"

echo ============================================
echo 配置版本更新（私有仓库只读 token）
echo 数据目录：%DATA%
echo.
echo 说明：
echo   - token 需具备该仓库 Contents: read 权限
echo   - 所有门店共用同一份 token；门店区别用门店 ID
echo   - token 文件权限将收紧为 SYSTEM 和 Administrators
echo ============================================
echo.

set /p TOKEN=请粘贴只读 token（直接回车表示不修改）: 
if not "%TOKEN%"=="" (
  >"%DATA%\update-token.txt" echo(%TOKEN%
  echo [OK] 已写入 update-token.txt
  icacls "%DATA%\update-token.txt" /inheritance:r /grant:r "*S-1-5-18:(R)" /grant:r "*S-1-5-32-544:(R)" /grant:r "*S-1-5-32-545:(R)" >nul 2>&1
  if errorlevel 1 (
    echo [WARN] 权限收紧失败，请手动执行：
    echo   icacls "%DATA%\update-token.txt" /inheritance:r /grant:r "*S-1-5-18:(R)" /grant:r "*S-1-5-32-544:(R)" /grant:r "*S-1-5-32-545:(R)"
  ) else (
    echo [OK] 已执行权限收紧（SYSTEM、Administrators、Users 可读）
    echo      若之后以普通用户运行程序仍提示"无权读取"，请运行 fix-update-token.bat 做一次校验
  )
)

echo.
set /p SHOP=请输入门店 ID（例如 SHOP-A；直接回车表示不修改）: 
if not "%SHOP%"=="" (
  >"%DATA%\shop-id.txt" echo(%SHOP%
  echo [OK] 已写入 shop-id.txt：%SHOP%
)

echo.
echo [INFO] 配置完成。请重启服务使配置生效：
echo   saas-sys-win7.exe stop
echo   saas-sys-win7.exe start
echo.
endlocal
