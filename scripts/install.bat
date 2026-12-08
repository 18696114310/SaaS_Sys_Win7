@echo off
setlocal
cd /d "%~dp0"

net session >nul 2>&1
if errorlevel 1 (
  echo [ERROR] 请以管理员身份运行本脚本（右键 - 以管理员身份运行）。
  exit /b 1
)

if not exist saas-sys-win7.exe (
  echo [ERROR] 当前目录缺少 saas-sys-win7.exe，请先运行 build.bat 或在安装包中释放该文件。
  exit /b 1
)

echo [INFO] 安装 Windows 服务...
saas-sys-win7.exe install
if errorlevel 1 exit /b 1

echo [INFO] 启动服务...
saas-sys-win7.exe start
if errorlevel 1 (
  echo [WARN] 服务启动失败，请查看 C:\ProgramData\SaaS_Sys_Win7\saas.log
  exit /b 1
)

echo [INFO] 尝试放行 Windows 防火墙（仅本机局域网入站）...
call firewall-add.bat

echo.
echo [OK] 安装完成。
echo 访问地址：http://127.0.0.1:8080/
echo 默认账号：admin / admin123（登录后请立即修改密码）
echo 数据目录：C:\ProgramData\SaaS_Sys_Win7
echo 服务名：SaaS_Sys_Win7（开机自动启动）
endlocal
