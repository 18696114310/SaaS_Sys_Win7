# Windows 7 兼容性、安装与现场验收说明

> 适用版本：SaaS_Sys_Win7 v0.1.0
> 目标机器：Windows 7 SP1 x64 / i3-2130 / 4GB / 单台电脑 / 局域网浏览器访问

## 1. 运行时依赖

| 项目 | 要求 | 说明 |
|---|---|---|
| 操作系统 | Windows 7 SP1 x64 | 必须安装 SP1；未打 SP1 的 Win7 不支持 Go 1.20 运行时 |
| Go 工具链 | 仅构建时需要 1.20.x（推荐 1.20.14） | Go 1.21+ 要求 Win10/Server2016；运行时机器不需要安装 Go |
| SQLite | 纯 Go 驱动 `modernc.org/sqlite v1.30.0` | 不需要安装 SQLite、不需要 sqlite3.dll、不需要 cgo/MinGW |
| .NET / Node.js / Docker | 不需要 | 前端由 Go 进程内嵌提供 |
| 浏览器 | IE11 或常见旧版 Chrome | 前端为 ES5 + XHR，不使用 ES6+ 语法 |
| 权限 | 安装/卸载服务需管理员；日常启动由 SCM 完成 | 服务默认 LocalSystem，可登录前启动 |

## 2. 构建兼容措施

1. `scripts/build.bat` 强制检查 Go 版本前缀必须为 `go1.20`，否则拒绝构建。
2. 固定 `GOOS=windows`、`GOARCH=amd64`、`CGO_ENABLED=0`，产物为单个 exe，避免 DLL 依赖。
3. 使用 `-trimpath -ldflags "-s -w"` 减小体积，不引入调试路径。
4. 前端使用 `go:embed` 编入 exe，现场无需复制 `web` 目录。
5. 不引入 React/Vue 构建链，不生成需要现代 JS 引擎的 bundle。

## 3. 路径、编码与权限

- 默认数据目录：`C:\ProgramData\SaaS_Sys_Win7`。Win7 自带该目录，LocalSystem 服务可写。
- 可通过 `-data-dir` 改到任意可写目录（例如 `D:\saas-data`）。测试与迁移时使用独立目录，不碰真实数据。
- 所有路径用 `filepath.Join` 拼接；服务 `binPath` 由 SCM API 自动加引号，路径含空格可正常启动。
- 日志、HTML、JSON API 均为 UTF-8；页面声明 `<meta charset="utf-8">`；不依赖系统区域设置解析业务数据。
- 监听默认 `0.0.0.0:8080`；启动日志会打印所有检测到的大于 0 的本机 IPv4 地址，供员工终端访问。
- 防火墙脚本 `firewall-add.bat` 添加入站 TCP 8080 规则（private/domain）。域策略禁止时输出手工放行步骤。
- 更新 token 文件 `update-token.txt` 位于数据目录，`config-update.bat` 会用 `icacls` 把权限收紧为仅 SYSTEM 与 Administrators 可读；`shop-id.txt` 只存门店标识，无敏感性。Win7 SP1 自带 `icacls` 与 TLS 1.2，但需确认系统根证书未过期，否则访问 GitHub API 会报 TLS 错误。

## 4. 服务安装与生命周期

```bat
:: 安装（管理员）
install.bat
:: 或
saas-sys-win7.exe install

:: 启动 / 停止 / 状态
saas-sys-win7.exe start
saas-sys-win7.exe stop
saas-sys-win7.exe status

:: 卸载（管理员，不删除数据）
uninstall.bat
```

- 服务名 `SaaS_Sys_Win7`，启动类型“自动”，无需员工手动打开命令行。
- 服务通过 `sc.exe failure` 配置崩溃后重启：5 秒、10 秒、30 秒，1 天重置。
- 收到停止/关机指令时，HTTP 服务有 15 秒优雅退出窗口，随后写入 `last_shutdown=clean` 标记。
- 控制台模式按 Ctrl+C 也执行同样的正常退出标记。
- 服务不支持暂停/继续；收到这类控制码时保持运行，避免 Win7 服务管理器误判。

## 5. SQLite 使用与数据保护

- 连接串启用：`busy_timeout=5000`、`foreign_keys=1`、`journal_mode=WAL`、`synchronous=NORMAL`、`temp_store=MEMORY`、`cache_size=-8000`（约 8MB）。
- 单进程内数据库连接数限制为 1，写入串行化，避免多终端同时结账时的锁竞争。
- 所有金额用整数分存储；订单项目保存成交时名称、单价、数量、折扣和金额快照。
- 关键写操作（开单、收款、退款）使用事务；开单、预约、收款支持幂等键，重复提交不重复入账。
- 启动检查读取 `last_shutdown`；非正常关机时标记 `recovery_required=1`，执行 `PRAGMA integrity_check`。
- 完整性检查失败时进入只读保护：除登录、登出、改密、备份外，所有写接口返回 503；不自动删除或重建数据库。
- 备份使用 `VACUUM INTO` 生成一致性快照，随后打开备份文件再次执行完整性检查，成功才写 `.ok` 标记。
- 备份自动保留最近 7 份；结束营业会检查未结订单并提示是否可安全关机。

## 6. 浏览器兼容

- 目标：IE11、Chrome 前若干版本（Win7 能安装的最后版本）。
- 使用 `XMLHttpRequest`、`var`、字符串拼接、`setTimeout`，不使用 `fetch`、`Promise`、箭头函数、`let/const`、模板字符串。
- 表格布局以 `display:table` 和原生 `table` 为主，避免复杂 CSS Grid。
- 若页面空白：按 F12 查看控制台；优先确认浏览器是否过旧，或改用 Chrome/Edge 的 Win7 可用版本。

## 7. 现场验收清单（需在目标机逐项执行并记录证据）

| 编号 | 项目 | 操作 | 通过标准 |
|---|---|---|---|
| F-01 | 系统版本 | `winver` | Windows 7 SP1 x64 |
| F-02 | 文件系统 | `fsutil fsinfo volumeinfo C:` | NTFS（FAT32 需单独评估） |
| F-03 | 服务安装 | 管理员运行 `install.bat` | 服务出现且启动类型自动 |
| F-04 | 服务状态 | `sc query SaaS_Sys_Win7` | RUNNING |
| F-05 | 本机访问 | 浏览器打开 `http://127.0.0.1:8080/` | 登录页正常显示 |
| F-06 | LAN 访问 | 员工终端打开 `http://<IP>:8080/` | 登录页正常显示 |
| F-07 | 防火墙 | 关闭/开启防火墙各测一次 | 放行规则生效 |
| F-08 | 业务闭环 | 登录 → 建会员 → 建预约 → 签到 → 完成 → 开单 → 收款 | 金额正确、状态正确 |
| F-09 | 幂等 | 同一幂等键重复提交收款 | 不重复入账 |
| F-10 | 备份 | 前端执行“立即备份” | 生成 `.db` 与 `.ok`，完整性 ok |
| F-11 | 结束营业 | 前端执行“结束营业” | 提示备份成功与是否可关机 |
| F-12 | 异常重启 | 服务运行中强制结束进程后重启 | 进入恢复检查，数据不丢，不自动覆盖 |
| F-13 | 恢复演练 | 在隔离目录复制备份并启动 | 能登录并查到备份时点数据 |
| F-14 | 开机自启 | 重启电脑，不手动启动 | 服务自动 RUNNING |
| F-15 | 资源占用 | 任务管理器记录空闲/典型/峰值 | 4GB 内存下无持续 swapped/out of memory |
| F-16 | 日志 | 查看 `saas.log` | 启动、就绪、错误、恢复状态可读 |

每项需记录：日期、操作人、命令、原始日志、结果、截图或文件 SHA256。未完成项不得写“通过”。

## 8. 常见故障处理

| 现象 | 原因 | 处理 |
|---|---|---|
| 安装脚本提示非管理员 | UAC 未提权 | 右键“以管理员身份运行” |
| `CreateService failed: Access is denied` | 权限不足或域策略 | 联系管理员；确认本地安全策略允许服务安装 |
| 服务启动后立即停止 | 数据目录不可写 / 端口占用 / 数据库损坏 | 看 `saas.log`；用 `-data-dir` 指向可写目录；用 `-addr` 换端口；按恢复流程处理数据库 |
| 本机可访问、局域网不可访问 | 防火墙或 IP 选错 | 运行 `firewall-add.bat`；核对启动日志中的 IP |
| 页面中文乱码 | 浏览器强制了其他编码 | 确认页面 UTF-8；IE 中关闭“自动选择编码” |
| 收款提示超过应收 | 重复支付或金额输入错误 | 检查订单详情中的已收金额与幂等键 |
| 启动后系统只读 | 完整性检查失败 | 不要删除数据库；从 `backups` 复制最近有效 `.db` 到数据目录后重启，并在隔离环境验证 |

## 9. 恢复流程（摘要）

1. 停止服务：`saas-sys-win7.exe stop`。
2. 备份当前故障现场：复制整个 `C:\ProgramData\SaaS_Sys_Win7` 到隔离目录。
3. 选择最近一个带 `.ok` 标记的备份文件。
4. 在隔离目录用临时 `-data-dir` 启动并做完整性检查，确认可登录、可查询。
5. 验证通过后，将备份复制回正式数据目录为 `saas.db`，保留原故障文件为 `saas.db.bad`。
6. 启动服务并检查 `/api/status` 的 `integrity=ok`、`degraded=false`。
7. 记录恢复时间、备份文件、操作人和验证结果。
