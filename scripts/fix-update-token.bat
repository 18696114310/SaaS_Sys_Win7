@echo off
setlocal
cd /d "%~dp0"

net session >nul 2>&1
if errorlevel 1 (
  echo [ERROR] 请以管理员身份运行本脚本（右键 - 以管理员身份运行）。
  echo.
  echo         无法提权时的替代方案（普通用户即可执行）：
  echo           1) 找到 token 后执行：setx SAAS_UPDATE_TOKEN 你的token
  echo           2) 重新登录或重启程序，程序优先读取环境变量，不再依赖文件权限
  exit /b 1
)

set "DATA=%ProgramData%\SaaS_Sys_Win7"
set "TOKEN_FILE=%DATA%\update-token.txt"

echo ============================================
echo 修复版本更新 token 配置
echo ============================================
echo.

if not exist "%TOKEN_FILE%" (
  echo [ERROR] 未找到 %TOKEN_FILE%
  echo         请先运行 config-update.bat 写入 token。
  exit /b 1
)

echo [INFO] 当前权限：
icacls "%TOKEN_FILE%"
echo.

echo [INFO] 重设权限（SYSTEM / Administrators / Users 可读）...
icacls "%TOKEN_FILE%" /inheritance:r /grant:r "*S-1-5-18:(R)" /grant:r "*S-1-5-32-544:(R)" /grant:r "*S-1-5-32-545:(R)"
if errorlevel 1 (
  echo [ERROR] 权限设置失败。
  exit /b 1
)

echo.
echo [INFO] 校验 Users 读权限是否真的落上（S-1-5-32-545）...
set "HASUSERS="
for /f "delims=" %%L in ('icacls "%TOKEN_FILE%" 2^>nul') do (
  echo %%L | findstr /c:"S-1-5-32-545" >nul && set "HASUSERS=1"
)
if defined HASUSERS (
  echo [OK] 已包含 Users 读权限，普通用户运行程序也能读到 token。
) else (
  echo [WARN] 权限里仍看不到 Users，普通用户启动程序时会报"无读取权限"。
  echo        替代方案：用运行程序的账户执行 setx SAAS_UPDATE_TOKEN 你的token
)

echo.
echo [INFO] token 文件前 8 位（确认非空）：
powershell -NoProfile -Command "$t=(Get-Content '%TOKEN_FILE%' -Raw).Trim(); if($t.Length -lt 20){Write-Host '[ERROR] token 长度异常'; exit 1}else{Write-Host $t.Substring(0,8)'... len='$t.Length}"
if errorlevel 1 exit /b 1

echo.
echo [INFO] 重启服务使配置生效...
saas-sys-win7.exe stop
timeout /t 2 >nul
saas-sys-win7.exe start
if errorlevel 1 (
  echo [WARN] 服务启动失败，请手动执行 saas-sys-win7.exe start
)

echo.
echo [INFO] 等待服务就绪并验证...
timeout /t 3 >nul
powershell -NoProfile -Command "try { $b=@{username='admin';password='admin123'}|ConvertTo-Json -Compress; $r=Invoke-RestMethod -Uri 'http://127.0.0.1:8080/api/login' -Method Post -ContentType 'application/json' -Body $b; $h=@{Authorization='Bearer '+$r.token}; $c=Invoke-RestMethod -Uri 'http://127.0.0.1:8080/api/update/check' -Headers $h; Write-Host ('CHECK: '+($c|ConvertTo-Json -Compress)) } catch { Write-Host ('VERIFY_FAIL: '+$_.Exception.Message) }"

echo.
echo ============================================
echo 修复完成。若 CHECK 显示 ok=true，配置已生效。
echo 网页端：设置 - 版本更新 - 检查更新
echo ============================================
endlocal
