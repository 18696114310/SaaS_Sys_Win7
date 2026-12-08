# SaaS_Sys_Win7

面向单家美发门店的 Windows 7 SP1 x64 本地业务系统。技术栈固定为 **Go 1.20 + 本地 SQLite + 静态 Web 前端 + Windows 原生服务**，不依赖 Docker、Node.js、数据库服务器或 .NET。

## 1. 交付内容

- `cmd/saas-sys-win7/`：主程序，支持控制台与服务两种运行模式。
- `internal/store/`：SQLite 迁移、WAL/超时/完整性检查、一致性备份与恢复保护。
- `internal/api/`：HTTP API 与内嵌静态前端。
- `internal/winservice/`：Windows 服务安装、卸载、启停与 SCM 生命周期。
- `internal/api/web/`：原生 HTML/CSS/ES5 静态页面，兼容 IE11 与旧版 Chrome。
- `scripts/build.bat`：Win7 兼容构建（固定 Go 1.20、CGO 关闭）。
- `scripts/install.bat` / `uninstall.bat` / `start.bat` / `stop.bat` / `firewall-add.bat`：现场运维脚本。
- `installer/nsis/SaaS_Sys_Win7.nsi`：NSIS 单安装包脚本。
- `docs/win7-compatibility.md`：Win7 兼容、现场验收与故障处理说明。
- `docs/开发假设_风险与阻塞记录.md`：本轮假设、风险、阻塞项和现场处理方案。

## 2. 构建

在 Windows 上安装 **Go 1.20.x**（推荐 1.20.14；Go 1.21 起不支持 Win7），进入仓库根目录执行：

```bat
scripts\build.bat
```

脚本会检查 Go 版本，执行 `go mod tidy`，并生成：

```text
dist/saas-sys-win7.exe
dist/install.bat
dist/uninstall.bat
dist/start.bat
dist/stop.bat
dist/firewall-add.bat
dist/README.md
dist/win7-compatibility.md
```

也可以手工构建：

```bat
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -trimpath -ldflags "-s -w" -o dist\saas-sys-win7.exe .\cmd\saas-sys-win7
```

## 3. 安装到客户机器

1. 把整个 `dist` 目录复制到客户机。
2. 右键 `install.bat` → **以管理员身份运行**。
3. 脚本会注册开机自启服务 `SaaS_Sys_Win7`、启动服务并尝试放行 TCP 8080 入站。
4. 在本机打开 <http://127.0.0.1:8080/>；局域网终端访问 `http://<门店电脑IP>:8080/`。
5. 默认账号 `admin` / `admin123`，登录后立即在“设置”中修改密码。

卸载：以管理员运行 `uninstall.bat`。数据目录不会被自动删除。

生成单安装包：安装 NSIS 3.x 后编译 `installer/nsis/SaaS_Sys_Win7.nsi`，输出 `dist/SaaS_Sys_Win7-0.1.0-setup.exe`。

## 4. 常用命令

```bat
saas-sys-win7.exe                  :: 控制台模式启动（调试用）
saas-sys-win7.exe -service         :: 服务模式内部入口（由 SCM 调用）
saas-sys-win7.exe install          :: 安装开机自启服务
saas-sys-win7.exe uninstall        :: 卸载服务
saas-sys-win7.exe start            :: 启动服务
saas-sys-win7.exe stop             :: 停止服务
saas-sys-win7.exe status           :: 查询服务状态
saas-sys-win7.exe -addr 0.0.0.0:8081 -data-dir D:\saas-data :: 自定义端口与数据目录
```

健康检查：<http://127.0.0.1:8080/health>。

## 5. 数据与备份

- 默认数据目录：`C:\ProgramData\SaaS_Sys_Win7`
- 数据库：`saas.db`（SQLite，WAL 模式）
- 日志：`saas.log`
- 备份：`backups\saas-YYYYMMDD-HHMMSS.db`，每个备份附带 `.ok` 校验标记，自动保留最近 7 份。
- 结束营业：前端“备份 → 结束营业”会检查未结订单、生成一致性备份并给出是否可安全关机的提示。
- 异常断电：启动时不自动覆盖数据库；会执行完整性检查，失败时进入只读保护状态，需人工从备份恢复。

## 6. 已实现业务范围

登录与会话、密码修改、会员档案、会员等级折扣、员工、服务项目、预约冲突校验、到店签到、服务单开单/开始/完成、订单服务端计价与快照、线下收款登记、退款登记、经营报表、操作审计、健康检查、一致性备份、结束营业检查。

暂缓范围见 `docs/开发假设_风险与阻塞记录.md` 第 5 节。

## 7. 验证状态说明

本仓库当前只包含源码、脚本和开发环境可执行的构建/测试证据。**Win7 目标机实机安装、启动、LAN 访问、资源占用、备份恢复演练尚未在本环境执行**，不得视为已验收。现场验收清单见 `docs/win7-compatibility.md`。
