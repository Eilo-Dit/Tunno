# <img src="./internal/desktop/assets/appicon.png" alt="Tunno" width="28" align="absmiddle" /> Tunno (`tun`)

<p align="center">
  <strong>One desktop ops workbench for you. One zero-credential gateway for every AI agent.</strong><br/>
  <em>No built-in AI — configure servers &amp; databases once, then safely share them with Antigravity, Claude Code, Cursor, Codex, Windsurf &amp; any MCP/CLI agent.</em>
</p>

<p align="center">
  <a href="./README_zh.md">简体中文</a> ·
  <a href="https://github.com/Eilo-Dit/Tunno/releases">Releases</a> ·
  <a href="#quick-install">Quick Install</a> ·
  <a href="#connect-any-ai-agent-in-5-seconds">Connect AI</a>
</p>

<p align="center">
  <img src="./docs/assets/tunno-showcase.png" alt="Tunno Overview: Vault, SSH & SFTP, Visual SQL DataGrid, Antigravity CLI & Live AI Access Control" width="680" />
</p>

---

## Why Tunno? (No Built-in AI — By Design)

Most AI terminals lock you into a single built-in chat. **Tunno is the universal ops layer for every AI agent you use**:

| Capability | Traditional Clients (Termius / DBeaver) | Built-in AI Terminals | **Tunno (`tun`)** |
| :--- | :---: | :---: | :---: |
| Daily desktop workbench (SSH, SFTP, SQL Grid, Redis) | ✓ | Partial | **✓ Full Native** |
| Works with **any** AI (Antigravity / Claude Code / Cursor / Codex) | — | Locked-in | **✓ 1 Prompt or MCP** |
| Credentials isolated from prompts &amp; LLM context | — | Often leaked | **✓ Zero Plaintext** |
| Per-agent live approval, read-only ACL &amp; kill-switch | — | Rare | **✓ Live Popup &amp; ACL** |

Configure SSH hosts, bastions, proxies, and databases **once** — use Tunno yourself daily, and let every AI agent operate safely via `tun` or MCP **without ever touching a password, private key, or DSN**.

---

## Key Features

| Module | What You Get |
| :--- | :--- |
| **SSH &amp; SFTP Workbench** | Multi-tab binary-WebSocket PTY (cwd-preserving tab clone, macOS IME) + split **SFTP / FTP(S)** manager (drag-and-drop upload, inline edit, bookmarks, octal `chmod`). |
| **Multi-DB &amp; SQL DataGrid** | **MySQL** (TiDB, MariaDB, OceanBase, StarRocks, Doris), **PostgreSQL** (Supabase, Neon, CockroachDB, TimescaleDB), **ClickHouse** (ByteHouse, auto-TLS), **SQLite** &amp; **Redis** — schema tree, `WHERE`/`ORDER BY` bar &amp; staged cell edits. |
| **Zero-Credential Vault** | Encrypted local SQLite (`~/.tunno/tunno.db`) with **AES-256-GCM** (`0600` `master.key`) or diskless **Argon2id Master Password**. AI only sees connection aliases. |
| **AI ACL &amp; Live Approval** | Auto-traces caller process (**Antigravity, Claude Code, Cursor, Codex, Kiro, Windsurf**); `auto` / `read-only` / `always` policies; live desktop approve/deny popup, per-agent Read-Only / Deny / Pause, SQL/Redis guards &amp; 7-day audit retention. |
| **5-Hop Bastions &amp; Proxy** | Up to 5-hop SSH bastion chaining (cycle detection + keepalive pooling) plus global or per-connection **HTTP CONNECT / SOCKS5** proxy across all protocols. |
| **Native &amp; Self-Healing** | **macOS** Universal `Tunno.app` (menu tray + `WKWebView`), **Windows** static `Tunno.exe` (Win32 tray), **Linux** static binary; `flock`/`LockFileEx` single-instance daemon, EN/中文 &amp; dark/light themes. |

---

## Quick Install

### macOS &amp; Linux (One-Line Installer)

```bash
curl -fsSL https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.sh | sh
```

- **macOS**: Installs Universal `/Applications/Tunno.app`, clears quarantine (`xattr -cr`), and links `tunno` &amp; `tun`.
- **Linux**: Installs static `amd64`/`arm64` binary to `/usr/local/bin/tunno` with symlink `tun`.

### Windows (PowerShell)

```powershell
irm https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.ps1 | iex
```

Installs `tunno.exe`, `tun.exe`, and console-free `Tunno.exe` into `%LOCALAPPDATA%\Tunno\bin` and adds it to User `PATH`.

### Manual Download ([GitHub Releases](https://github.com/Eilo-Dit/Tunno/releases))

| Platform | Artifact |
| :--- | :--- |
| **macOS (Apple Silicon + Intel)** | `Tunno-vX.Y.Z-macOS-universal.zip` (`Tunno.app`) |
| **Windows (amd64 / arm64)** | `Tunno-vX.Y.Z-windows-amd64.exe` (double-click) or `tunno_X.Y.Z_windows_*.zip` |
| **Linux (amd64 / arm64)** | `tunno_X.Y.Z_linux_*.tar.gz` |

> **macOS manual zip tip**: Run `xattr -cr /Applications/Tunno.app` once if dragging manually from a zip (done automatically by `install.sh`).

---

## Connect Any AI Agent in 5 Seconds

Open Tunno (`Tunno.app` or `tun ui`) and click **⚡ Connect AI** in the top-right bar:

| Mode | Setup | Compatible With |
| :--- | :--- | :--- |
| **Zero-Config Prompt** *(Recommended)* | Copy built-in prompt &amp; paste into chat — auto-discovers aliases via `tun list --json` | Antigravity, Claude Code, Cursor, Codex, Kiro, Windsurf, any CLI agent |
| **Standard MCP Server** | `stdio`: `tun mcp` · `HTTP`: `http://127.0.0.1:<port>/mcp` (Bearer token) | Any MCP-compatible IDE or agent |
| **Workspace Rule Files** | `tun init-rule --target claude\|cursor\|agents\|skill` | Generates `CLAUDE.md`, `.cursor/rules/tunno.mdc`, `AGENTS.md`, `SKILL.md` |

---

## Common CLI Commands

```bash
# Open desktop UI (auto-starts local daemon on 127.0.0.1:19820)
tun ui
tun ui --browser          # Open in browser instead of native window
tun ui --no-open          # Print authenticated URL (for remote Linux via SSH port-forward)

# Operate connections (zero credentials exposed)
tun list --json
tun exec prod-web-01 "uptime && df -h" --json
tun sftp upload prod-web-01 ./app.tar.gz /tmp/app.tar.gz
tun sftp download prod-web-01 /var/log/app.log ./app.log
tun sql analytics-ch "SELECT count() FROM events" --format json
tun schema analytics-ch default events
tun redis cache-redis GET app:version

# Daemon status & one-command recovery
tun daemon status
tun daemon restart
tun daemon stop
```

---

## Build from Source

Requires Go 1.24+ and Node.js 20+.

```bash
git clone https://github.com/Eilo-Dit/Tunno.git
cd Tunno

make all            # Build frontend + binary (macOS also builds bin/Tunno.app)
make install-local  # Install CLI to /usr/local/bin (tunno + tun)
make test           # Run tests
```

## License

[MIT](./LICENSE)
