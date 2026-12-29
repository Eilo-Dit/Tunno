# <img src="./internal/desktop/assets/appicon.png" alt="Tunno" width="28" align="absmiddle" /> Tunno (`tun`)

<p align="center">
  <strong>一处配置的人机共用运维工作台，面向所有 AI Agent 的无密安全代理网关。</strong><br/>
  <em>不内置 AI、不绑定编辑器 —— 服务器与数据库只配一次，Antigravity、Claude Code、Cursor、Codex、Windsurf 等任意 AI 发段提示词或连 MCP 即用。</em>
</p>

<p align="center">
  <a href="./README.md">English</a> ·
  <a href="https://github.com/Eilo-Dit/Tunno/releases">下载 Releases</a> ·
  <a href="#快速安装">快速安装</a> ·
  <a href="#5-秒接入任意-ai-agent">接入 AI</a>
</p>

<p align="center">
  <img src="./docs/assets/tunno-showcase.png" alt="Tunno 全景实机预览：多协议保险库、SSH & SFTP 分屏、SQL DataGrid、Antigravity CLI 实战与 AI 实时权限管控" width="680" />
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

## 快速安装

### macOS / Linux（一行命令）

```bash
curl -fsSL https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.sh | sh
```

- **macOS**：自动安装 Universal `/Applications/Tunno.app`，自动执行 `xattr -cr` 解除拦截，并软链 `tunno` 与 `tun`。
- **Linux**：自动下载 `amd64`/`arm64` 静态二进制到 `/usr/local/bin/tunno` 并建立 `tun` 软链。

### Windows（PowerShell 一行命令）

```powershell
irm https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.ps1 | iex
```

自动安装 `tunno.exe`、`tun.exe` 与无黑框双击版 `Tunno.exe` 到 `%LOCALAPPDATA%\Tunno\bin` 并写入用户 `PATH`。

### 手动下载（[GitHub Releases](https://github.com/Eilo-Dit/Tunno/releases)）

| 平台 | 文件 |
| :--- | :--- |
| **macOS（M 芯片 + Intel 通用）** | `Tunno-vX.Y.Z-macOS-universal.zip`（内含 `Tunno.app`） |
| **Windows（amd64 / arm64）** | `Tunno-vX.Y.Z-windows-amd64.exe`（直接双击）或 `tunno_X.Y.Z_windows_*.zip` |
| **Linux（amd64 / arm64）** | `tunno_X.Y.Z_linux_*.tar.gz` |

> **macOS 手动解压提示**：手动拖入 `/Applications` 后首次打开前执行一次 `xattr -cr /Applications/Tunno.app` 即可（一行脚本已自动处理）。

---

## 5 秒接入任意 AI Agent

打开 Tunno（双击 `Tunno.app` 或执行 `tun ui`），点击右上角 **「⚡ 接入 AI」**：

| 接入方式 | 操作方法 | 适用工具 |
| :--- | :--- | :--- |
| **一键复制提示词** *(最推荐)* | 复制内置提示词粘贴进对话，AI 自动通过 `tun list --json` 发现别名并无密执行 | Antigravity、Claude Code、Cursor、Codex、Kiro、Windsurf 等所有终端型 AI |
| **标准 MCP Server** | `stdio`：`tun mcp` · `HTTP`：`http://127.0.0.1:<port>/mcp`（Bearer Token） | 任意支持 MCP 的编辑器或客户端 |
| **生成项目规则文件** | `tun init-rule --target claude\|cursor\|agents\|skill` | 自动生成 `CLAUDE.md`、`.cursor/rules/tunno.mdc`、`AGENTS.md`、`SKILL.md` |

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

make all            # 构建前端 + 二进制（macOS 同时生成 bin/Tunno.app）
make install-local  # 安装命令行到 /usr/local/bin（tunno + 短别名 tun）
make test           # 运行全部测试
```

## License

[MIT](./LICENSE)
