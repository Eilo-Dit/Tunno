# Tunno (`tun`)

<p align="center">
  <strong>一处配置的人机共用运维工作台，面向所有 AI Agent 的无密安全代理网关。</strong><br/>
  <em>不内置 AI、不绑定模型或编辑器 —— 配置一次服务器与数据库，任何 AI 会话（Claude Code / Cursor / Codex / Kiro / Windsurf）发一段提示词或连 MCP 即可安全使用。</em>
</p>

<p align="center">
  <a href="./README.md">English</a> ·
  <a href="https://github.com/Eilo-Dit/Tunno/releases">下载 Releases</a> ·
  <a href="#快速安装">快速安装</a> ·
  <a href="#5-秒接入任意-ai-agent">接入 AI</a>
</p>

---

## 为什么选择 Tunno？（刻意不内置 AI）

市面上多数带 AI 的终端都在把你锁进自家内置对话框，而 **Tunno 选择做所有 AI 的统一基础设施底座**：

| | 传统客户端（Termius / DBeaver） | 内置 AI 终端 | **Tunno (`tun`)** |
| :--- | :---: | :---: | :---: |
| 日常桌面运维工作台（SSH / SFTP / SQL 网格 / Redis） | 支持 | 部分支持 | **完整支持** |
| 适配**所有** AI Agent（Claude Code / Cursor / Codex 等） | 不支持 | 绑定内置 AI | **复制一段提示词或连 MCP 即用** |
| 凭证与大模型/上下文彻底隔离 | — | 常暴露在命令中 | **全程零明文凭证** |
| 按 AI 来源实时审批、切只读、一键断权 | 不支持 | 极少支持 | **桌面实时弹窗 + 细粒度 ACL** |

你只需要在 Tunno 里把 SSH 服务器、跳板机、代理和各类数据库配好一次：平时自己把它当轻量顺手的桌面运维工作台用；需要让 AI 帮忙查线上日志、查库、发版时，**所有 AI 工具共用同一套配置，永远接触不到密码、私钥或连接串**。

---

## 核心特性

- **人机共用全栈工作台**：
  - **SSH 与 SFTP / FTP(S)**：多标签二进制 WebSocket 终端（支持带当前路径克隆标签页、快捷键复制粘贴、macOS 输入法零吞字直通），紧凑型 SFTP 文件管理器（拖拽上传、在线编辑、收藏目录、八进制权限编辑）。
  - **全系数据库与缓存**：**MySQL 生态**（MariaDB / TiDB / OceanBase / StarRocks / Apache Doris / Aurora MySQL）、**PostgreSQL 生态**（CockroachDB / TimescaleDB / Supabase / Neon / Greenplum / YugabyteDB / Redshift）、**ClickHouse**（Native TCP + 标准 HTTP JSON，兼容火山引擎 ByteHouse 与老版本 ClickHouse，支持域名/端口自动开启 TLS）、**SQLite** 与 **Redis**。
  - **可视化 SQL 数据网格**：Schema 库表树、`SHOW CREATE TABLE` 一键复制、快捷 `WHERE` / `ORDER BY`、多选行与暂存编辑统一应用变更。
- **凭证本地加密隔离**：
  - 所有连接配置和密钥本地保存在 `~/.tunno/tunno.db`，由 `0600` 权限的 `~/.tunno/master.key` 做 AES-256-GCM 字段级加密；还支持开启 **Argon2id 主密码模式**（删除本地 keyfile，密钥仅解锁后驻留内存）。
  - AI 仅能获取连接别名（`alias`）、分组、类型、只读权限和备注，绝不暴露明文凭证。
- **AI 调用来源追踪、实时审批与风控**：
  - 自动回溯调用进程链与环境变量，精准识别 Cursor / Claude Code / Codex / Kiro / Windsurf / VS Code 等调用方、路径与工作目录。
  - 三级授权策略（`auto` / 默认 `read-only` / `always`），桌面实时弹窗审批（放行本次 / 本会话 15 分钟放行 / 拒绝），并支持按调用方实时切只读、禁访或暂停。
  - 内置 SQL 词法只读校验、Redis 只读白名单、正则命令黑名单、输出截断保护，以及**可配置的执行历史保留天数**（默认 **7 天**，启动/保存设置时自动清理并回收空间，设为 `0` 永久保留）。
- **多级跳板机与全局/单连接代理**：
  - 支持最多 5 级链式 SSH 跳板机（含防环与心跳保活），以及全局默认 + 单连接覆写的 HTTP CONNECT / SOCKS5 代理，透明复用于所有协议。
- **跨平台原生体验（免开发者证书）**：
  - **macOS**：Universal（M 芯片 + Intel 通吃）`Tunno.app`，原生菜单栏托盘（`NSStatusBar`）+ `WKWebView` 独立窗口 + 程序坞专属图标。
  - **Windows**：纯 Go 静态单文件（`CGO_ENABLED=0`），原生 Win32 托盘（`Shell_NotifyIconW`）、无地址栏 Edge/Chrome `--app` 窗口与无黑框双击版 `Tunno.exe`。
  - **Linux**：纯静态单二进制，零动态库依赖，适合无桌面服务器运行 `tun` CLI / MCP 或 SSH 端口转发访问 Web UI。
- **单实例自愈 Daemon**：
  - 跨平台内核文件锁（`flock` / `LockFileEx`）杜绝并发双开，僵死进程自动清理恢复，启动日志自动轮转至 `~/.tunno/daemon.log`，支持一行 `tun daemon restart` 满血重启。

---

## 快速安装

### macOS / Linux（一行命令）

```bash
curl -fsSL https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.sh | sh
```

- **macOS**：自动下载 Universal 版 `Tunno.app` 安装到 `/Applications/Tunno.app`，自动执行 `xattr -cr` 解除未签名拦截，并自动软链 `/usr/local/bin/tunno` 与 `/usr/local/bin/tun`。
- **Linux**：自动下载对应架构（`amd64`/`arm64`）静态二进制安装到 `/usr/local/bin/tunno` 并建立 `tun` 软链。

### Windows（PowerShell 一行命令）

```powershell
irm https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.ps1 | iex
```

自动安装 `tunno.exe`、`tun.exe` 与无黑框双击版 `Tunno.exe` 到 `%LOCALAPPDATA%\Tunno\bin` 并写入用户 `PATH`。

### 手动下载（GitHub Releases）

前往 [GitHub Releases](https://github.com/Eilo-Dit/Tunno/releases) 下载对应平台包：

| 平台 | 文件 |
| :--- | :--- |
| **macOS（M 芯片 + Intel 通用）** | `Tunno-vX.Y.Z-macOS-universal.zip`（内含 `Tunno.app`） |
| **Windows（amd64 / arm64）** | `Tunno-vX.Y.Z-windows-amd64.exe`（直接双击）或 `tunno_X.Y.Z_windows_*.zip` |
| **Linux（amd64 / arm64）** | `tunno_X.Y.Z_linux_*.tar.gz` |

> **macOS 手动解压提示**：因未购买 Apple 开发者公证签名，手动解压拖入 `/Applications` 后首次打开前执行一次 `xattr -cr /Applications/Tunno.app` 即可（使用上方一行安装脚本会自动处理）。

---

## 5 秒接入任意 AI Agent

打开 Tunno（双击 `Tunno.app` 或执行 `tun ui`），点击右上角 **「⚡ 接入 AI」**：

1. **一键复制提示词（零配置，最推荐）**：复制内置提示词发给 Claude Code / Cursor / Codex / Kiro / Windsurf 等任意终端型 AI，AI 会自动通过 `tun list --json` 发现连接别名并安全执行。
2. **标准 MCP Server**：
   - **stdio**：命令 `tun`，参数 `["mcp"]`
   - **HTTP**：`http://127.0.0.1:<port>/mcp`
3. **一键生成项目规则文件**：执行 `tun init-rule --target claude|cursor|agents|skill`，自动生成 `CLAUDE.md`、`.cursor/rules/tunno.mdc`、`AGENTS.md` 或 `SKILL.md`。

---

## 常用 CLI 命令

```bash
# 打开管理界面（自动拉起常驻本地 Daemon，默认 127.0.0.1:19820）
tun ui
tun ui --browser          # 强制用浏览器打开
tun ui --no-open          # 仅打印带 Token 的本地地址（适合 Linux 服务器 SSH 转发访问）

# 查看与操作连接（全程不暴露密码）
tun list --json
tun exec prod-web "uptime && df -h" --json
tun sftp upload prod-web ./app.tar.gz /tmp/app.tar.gz
tun sftp download prod-web /var/log/app.log ./app.log
tun sql prod-ch "SELECT count() FROM events" --format json
tun schema prod-ch default events
tun redis prod-cache GET app:version

# Daemon 状态查看与一键重启恢复
tun daemon status
tun daemon restart
tun daemon stop
```

---

## 从源码构建

需要 Go 1.24+ 与 Node.js 20+。

```bash
git clone https://github.com/Eilo-Dit/Tunno.git
cd Tunno

# 构建前端 + 二进制（macOS 会同时生成可直接双击的 bin/Tunno.app）
make all

# 安装命令行到本地 /usr/local/bin（tunno + 短别名 tun）
make install-local

# 运行全部测试
make test
```

## License

[MIT](./LICENSE)
