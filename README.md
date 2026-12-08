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
- `scripts/reset-data.bat`：清空本机数据库重新开始（先备份到 `backups\reset-<时间>\`，默认账号恢复为 `admin` / `admin123`）。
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

### 3.1 版本更新配置（私有仓库）

仓库为私有，客户机需要一份只读 token 才能“检查更新”。所有门店共用同一份 token，门店身份用独立的门店 ID 区分。

1. 在 GitHub 为该账号生成 fine-grained personal access token：只授权本仓库，权限只勾选 `Contents: read`，有效期按需设置。
2. 在每台客户机以管理员运行 `config-update.bat`，按提示粘贴 token、输入门店 ID（如 `SHOP-A`）。脚本会把它们写入数据目录并收紧 token 文件权限（仅 SYSTEM 与 Administrators 可读）。
3. 重启服务后，在“设置 → 版本更新”点击“检查更新”。未配置 token 时该接口返回“未配置更新 token”，本地业务不受影响。

也可手工配置，把内容写入数据目录下的两个文件（UTF-8，无 BOM）：

- `C:\ProgramData\SaaS_Sys_Win7\update-token.txt`：token 本体
- `C:\ProgramData\SaaS_Sys_Win7\shop-id.txt`：门店 ID

或用环境变量 `SAAS_UPDATE_TOKEN`、`SAAS_SHOP_ID`（命令行 `-shop-id` 优先级最高）。

**安全边界**：该 token 是账号级凭据，可读取整个私有仓库（含源码），不仅限于 Release 附件。请只发放只读 token、妥善保管，定期轮换；不要把 token 分发给不受信任的人员。门店 ID 目前只写入 `settings` 表并在检查更新接口回显，不参与版本决策；按门店灰度需要后续接入中央服务，见 `docs/多门店集中管控预留方案.md`。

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
