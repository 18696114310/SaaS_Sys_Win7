@echo off
setlocal
net session >nul 2>&1
if errorlevel 1 (
  echo [WARN] 非管理员权限，无法自动添加防火墙规则。请让管理员手工放行 TCP 8080 入站。
  exit /b 0
)
netsh advfirewall firewall delete rule name="SaaS_Sys_Win7 HTTP 8080" >nul 2>&1
netsh advfirewall firewall add rule name="SaaS_Sys_Win7 HTTP 8080" dir=in action=allow protocol=TCP localport=8080 profile=private,domain
if errorlevel 1 (
  echo [WARN] 自动添加防火墙规则失败。请手工添加入站 TCP 8080 规则。
) else (
  echo [OK] 已放行 TCP 8080 入站。
)
endlocal
