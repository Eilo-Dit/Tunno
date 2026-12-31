<h1 align="center">
  <img src="./internal/desktop/assets/appicon.png" alt="Tunno" width="32" align="absmiddle" />
  Tunno (<code>tun</code>)
</h1>

<p align="center">
  <strong>一处配置的人机共用运维工作台，面向所有 AI Agent 的无密安全代理网关。</strong><br/>
  <em>不内置 AI、不绑定编辑器 —— 服务器与数据库只配一次，Antigravity、Claude Code、Cursor、Codex、Windsurf 等任意 AI 发段提示词或连 MCP 即用。</em>
</p>

<p align="center">
  <a href="https://github.com/EiloPike/Tunno/releases"><img src="https://img.shields.io/github/v/release/EiloPike/Tunno?display_name=tag&style=flat-square&color=3b82f6" alt="Latest Release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/github/license/EiloPike/Tunno?style=flat-square&color=22c55e" alt="License" /></a>
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-6366f1?style=flat-square" alt="Platforms" />
</p>

<p align="center">
  <a href="./README.md">English</a> ·
  <a href="https://github.com/EiloPike/Tunno/releases">下载 Releases</a> ·
  <a href="#架构与安全模型">安全模型</a> ·
  <a href="#快速安装">快速安装</a> ·
  <a href="#5-秒接入任意-ai-agent">接入 AI</a>
</p>

<p align="center">
  <img src="./docs/assets/tunno-showcase.png" alt="Tunno 全景实机预览：多协议保险库、SSH & SFTP 分屏、SQL DataGrid、Antigravity CLI 实战与 AI 实时权限管控" width="100%" />
</p>

---

## 为什么选择 Tunno？（刻意不内置 AI）

多数 AI 终端把你锁进自家内置对话框，而 **Tunno 做所有 AI 工具共用的安全运维底座**：

| 对比维度 | 传统客户端（Termius / DBeaver） | 内置 AI 终端 | **Tunno (`tun`)** |
| :--- | :---: | :---: | :---: |
| 日常桌面工作台（SSH / SFTP / SQL DataGrid / Redis） | ✓ | 部分支持 | **✓ 原生全栈** |
| 适配**所有** AI（Antigravity / Claude Code / Cursor / Codex） | — | 锁定内置 AI | **✓ 提示词或 MCP 即用** |
| 凭证与大模型上下文彻底隔离 | — | 常明文暴露 | **✓ 全程零明文** |
| 按 AI 来源实时审批、切只读、一键断权 | — | 极少支持 | **✓ 桌面弹窗 + 细粒度 ACL** |

把 SSH、跳板机、代理与数据库在 Tunno 配好一次：平时自己当顺手的轻量运维工作台用；让 AI 查日志、查库、发版时，**所有 AI 共用同一套配置，永远接触不到密码、私钥或连接串**。

---

## 核心特性

| 模块 | 能力一览 |
| :--- | :--- |
| **SSH &amp; SFTP 分屏工作台** | 多标签二进制 WebSocket 终端（保留目录克隆、macOS 输入法零吞字）+ 紧凑型 **SFTP / FTP(S)**（拖拽上传、在线编辑、收藏目录、八进制权限）。 |
| **多库连接 &amp; SQL DataGrid** | **MySQL**（TiDB / MariaDB / OceanBase / StarRocks / Doris）、**PostgreSQL**（Supabase / Neon / CockroachDB / TimescaleDB）、**ClickHouse**（兼容 ByteHouse、自动 TLS）、**SQLite** 与 **Redis**；支持库表树、快捷 `WHERE`/`ORDER BY` 与暂存编辑。 |
| **本地加密零明文保险库** | 本地 SQLite（`~/.tunno/tunno.db`）+ `0600` `master.key` **AES-256-GCM** 字段加密，可选 **Argon2id 主密码模式**（密钥不落盘）；AI 仅见连接别名。 |
| **AI 权限管控 &amp; 实时审批** | 自动回溯进程识别调用方（**Antigravity、Claude Code、Cursor、Codex、Kiro、Windsurf**）；`auto` / `read-only` / `always` 三级策略；桌面实时弹窗审批、按 Agent 实时切只读/禁访/暂停、SQL/Redis 只读校验与默认 7 天审计清理。 |
| **5 级跳板机 &amp; 灵活代理** | 最多 5 级链式 SSH 跳板机（防环 + 心跳保活），支持全局或单连接 **HTTP CONNECT / SOCKS5** 代理复用于全部协议。 |
| **跨平台原生 &amp; 单实例自愈** | **macOS** Universal `Tunno.app`（菜单栏托盘 + `WKWebView`）、**Windows** 静态单文件 `Tunno.exe`（原生托盘）、**Linux** 零依赖静态二进制；`flock`/`LockFileEx` 防双开自愈、中英双语、深浅主题与加密导入导出。 |

---

## 架构与安全模型

```text
任意 AI Agent（Antigravity / Claude Code / Cursor / Codex / MCP）
   │  仅传递连接别名与指令（全程零凭证）
   ▼
Tunno 本地 Daemon（127.0.0.1:19820 · Bearer 鉴权 · Host 防重绑定）
   ├─ 调用方进程溯源 & 按 Agent 动态 ACL（只读 / 禁访 / 暂停）
   ├─ SQL / Redis 风险校验 & 桌面实时弹窗审批
   └─ 本地 AES-256-GCM 保险库（~/.tunno/tunno.db，仅在内存中解密）
   │  经认证连接（支持最多 5 级 SSH 跳板机 / HTTP / SOCKS5 代理）
   ▼
SSH / SFTP / FTP(S) · MySQL · PostgreSQL · ClickHouse · SQLite · Redis
```

- **100% 本地运行、零遥测**：所有凭证、配置与审计日志仅存于本机（`~/.tunno/`，可通过 `TUNNO_DATA_DIR` 或 `--data-dir` 覆盖），无任何云端同步或数据上报。
- **本机回环强隔离**：Daemon 仅监听 `127.0.0.1`，严格校验 HTTP `Host` 头（防御 DNS 重绑定攻击），`/api/*` 与 `/mcp` 接口均需每次启动生成的 Bearer Token 或 `HttpOnly` Cookie 鉴权。
- **密钥存储边界说明**：默认模式使用 `0600` 权限的 `~/.tunno/master.key` 实现无感启动，确保密钥永不进入提示词、大模型上下文与 Shell 历史；若还希望防范同系统用户下不受信任的本地进程直接读取磁盘文件，可在设置中开启 **Argon2id 主密码模式**（密钥仅驻留内存，通过界面或 `tun unlock` 解锁）。

---

## 快速安装

**macOS / Linux**（一行命令）

```bash
curl -fsSL https://raw.githubusercontent.com/EiloPike/Tunno/main/install.sh | sh
```

- **macOS**：自动安装 Universal `/Applications/Tunno.app`，自动执行 `xattr -cr` 解除拦截，并软链 `tunno` 与 `tun`。
- **Linux**：自动下载 `amd64`/`arm64` 静态二进制到 `/usr/local/bin/tunno` 并建立 `tun` 软链。

**Windows**（PowerShell 一行命令）

```powershell
irm https://raw.githubusercontent.com/EiloPike/Tunno/main/install.ps1 | iex
```

自动安装 `tunno.exe`、`tun.exe` 与无黑框双击版 `Tunno.exe` 到 `%LOCALAPPDATA%\Tunno\bin` 并写入用户 `PATH`。

> **平滑升级**：再次执行上方安装脚本即可覆盖更新，并自动重启正在运行的 Daemon。

### 手动下载（[GitHub Releases](https://github.com/EiloPike/Tunno/releases)）

| 平台 | 文件 |
| :--- | :--- |
| **macOS（M 芯片 + Intel 通用）** | `Tunno-vX.Y.Z-macOS-universal.zip`（内含 `Tunno.app`）或 `tunno_X.Y.Z_darwin_*.tar.gz`（纯 CLI） |
| **Windows（amd64 / arm64）** | `Tunno-vX.Y.Z-windows-*.exe`（直接双击）或 `tunno_X.Y.Z_windows_*.zip` |
| **Linux（amd64 / arm64）** | `tunno_X.Y.Z_linux_*.tar.gz` |

> **macOS 手动解压提示**：手动拖入 `/Applications` 后首次打开前执行一次 `xattr -cr /Applications/Tunno.app` 即可（一行脚本已自动处理）。每个版本均附带 SHA-256 `checksums.txt`。

<details>
<summary><strong>数据目录与卸载方式</strong></summary>

- **数据目录**：`~/.tunno/`（Windows 为 `%USERPROFILE%\.tunno\`），存放 `tunno.db`、可选 `master.key` 与运行日志。
- **macOS**：
  ```bash
  tun daemon stop 2>/dev/null || true
  rm -rf /Applications/Tunno.app /usr/local/bin/tunno /usr/local/bin/tun
  # 如需同时清除本地保险库与配置：rm -rf ~/.tunno
  ```
- **Linux**：
  ```bash
  tun daemon stop 2>/dev/null || true
  sudo rm -f /usr/local/bin/tunno /usr/local/bin/tun
  # 如需同时清除本地保险库与配置：rm -rf ~/.tunno
  ```
- **Windows（PowerShell）**：
  ```powershell
  tun daemon stop 2>$null
  Remove-Item -Recurse -Force "$env:LOCALAPPDATA\Tunno"
  # 如需同时清除本地保险库与配置：Remove-Item -Recurse -Force "$env:USERPROFILE\.tunno"
  ```

</details>

---

## 使用入口与 Linux 用法

Tunno 的所有入口共用同一份本地加密保险库（`~/.tunno/`），并在需要时自动拉起单实例后台 Daemon：

| 入口方式 | 启动方式 | 适用场景 |
| :--- | :--- | :--- |
| **桌面应用** | 双击 `Tunno.app`（macOS）或 `Tunno.exe`（Windows） | 日常运维工作台、原生系统托盘与实时审批弹窗 |
| **Web UI（`tun ui`）** | `tun ui` · `tun ui --browser` · `tun ui --no-open` | 从终端唤起窗口、强制用浏览器打开或仅输出带 Token 的访问地址 |
| **命令行（`tun` / `tunno`）** | `tun list` · `tun exec` · `tun sftp` · `tun sql` · `tun redis` | 终端快捷运维与无密 CLI AI Agent 调用 |
| **MCP Server** | `tun mcp`（`stdio`）或 `http://127.0.0.1:<port>/mcp` | 标准 MCP 客户端与各类 AI 编辑器 |
| **后台 Daemon** | 按需自动拉起，或 `tun daemon run [--no-tray] [--port]` | 常驻本地保险库、连接池与无桌面服务器守护进程 |

**Linux 使用说明**：
- **桌面版 Linux**：直接运行 `tun ui` 会以无地址栏的 Chromium/Chrome `--app` 模式打开工作台（也可加 `--browser` 强制用默认浏览器打开）；`tun` CLI 与 `tun mcp` 同样开箱即用。
- **无桌面 / 远程 Linux 服务器**：可直接通过 SSH 使用 `tun` CLI 或 `tun mcp`；如需用浏览器可视化配置连接，利用 SSH 端口转发访问本地回环地址即可（Daemon 仅监听 `127.0.0.1`，不暴露公网端口）：
  ```bash
  # 在远程 Linux 服务器上：拉起 Daemon 并打印带鉴权 Token 的本地地址
  tun ui --no-open

  # 在自己电脑上：转发 19820 端口，然后直接打开上面打印的地址
  ssh -L 19820:127.0.0.1:19820 user@your-linux-host
  ```

---

## 5 秒接入任意 AI Agent

打开 Tunno（双击 `Tunno.app` 或执行 `tun ui`），点击右上角 **「⚡ 接入 AI」**：

| 接入方式 | 操作方法 | 适用工具 |
| :--- | :--- | :--- |
| **一键复制提示词** *(最推荐)* | 复制内置提示词粘贴进对话，AI 自动通过 `tun list --json` 发现别名并无密执行 | Antigravity、Claude Code、Cursor、Codex、Kiro、Windsurf 等所有终端型 AI |
| **标准 MCP Server** | `stdio`：`tun mcp` · `HTTP`：`http://127.0.0.1:<port>/mcp`（Bearer Token） | 任意支持 MCP 的编辑器或客户端 |
| **生成项目规则文件** | `tun init-rule --target claude\|cursor\|agents\|skill\|all` | 自动生成 `CLAUDE.md`、`.cursor/rules/tunno.mdc`、`AGENTS.md`、`SKILL.md` |

<details>
<summary><strong>手动配置 MCP JSON 与暴露工具列表</strong></summary>

在任意支持 MCP 的客户端中添加 `stdio` 配置：

```json
{
  "mcpServers": {
    "tunno": {
      "command": "tun",
      "args": ["mcp"]
    }
  }
}
```

暴露的 MCP 工具：`list_connections`、`ssh_exec`、`ssh_upload`、`ssh_download`、`sql_query`、`sql_schema`、`redis_exec`。

</details>

---

## 常用 CLI 命令

```bash
# 打开管理界面（自动拉起常驻本地 Daemon，默认 127.0.0.1:19820）
tun ui
tun ui --browser          # 强制用浏览器打开
tun ui --no-open          # 仅打印带 Token 的本地地址（适合 Linux 服务器 SSH 转发访问）

# 查看与操作连接（全程不暴露密码）
tun list --json
tun exec prod-web-01 "uptime && df -h" --json
tun sftp upload prod-web-01 ./app.tar.gz /tmp/app.tar.gz
tun sftp download prod-web-01 /var/log/app.log ./app.log
tun sql analytics-ch "SELECT count() FROM events" --format json
tun schema analytics-ch default events
tun redis cache-redis GET app:version

# 保险库解锁与 Daemon 管理
tun unlock                # 开启 Argon2id 主密码模式后在终端解锁保险库
tun daemon status
tun daemon restart
tun daemon stop
```

---

## 从源码构建

需要 **Go 1.26+** 与 **Node.js 20+**。

```bash
git clone https://github.com/EiloPike/Tunno.git
cd Tunno

make all            # 构建前端 + 二进制（macOS 同时生成 bin/Tunno.app）
# 或一步完成构建并安装 CLI（tunno + tun）到 /usr/local/bin：
make install-local
make test           # 运行全部测试
```

---

## License

[MIT](./LICENSE) — 欢迎提交 Issue 与 Pull Request。
