<h1 align="center">
  <img src="./internal/desktop/assets/appicon.png" alt="Tunno" width="32" align="absmiddle" />
  Tunno (<code>tun</code>)
</h1>

<p align="center">
  <strong>One desktop ops workbench for you. One zero-credential gateway for every AI agent.</strong><br/>
  <em>No built-in AI — configure servers &amp; databases once, then safely share them with Antigravity, Claude Code, Cursor, Codex, Windsurf &amp; any MCP/CLI agent.</em>
</p>

<p align="center">
  <a href="https://github.com/Eilo-Dit/Tunno/releases"><img src="https://img.shields.io/github/v/release/Eilo-Dit/Tunno?display_name=tag&style=flat-square&color=3b82f6" alt="Latest Release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/github/license/Eilo-Dit/Tunno?style=flat-square&color=22c55e" alt="License" /></a>
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-6366f1?style=flat-square" alt="Platforms" />
</p>

<p align="center">
  <a href="./README_zh.md">简体中文</a> ·
  <a href="https://github.com/Eilo-Dit/Tunno/releases">Releases</a> ·
  <a href="#how-it-works">Security</a> ·
  <a href="#quick-install">Quick Install</a> ·
  <a href="#connect-any-ai-agent-in-5-seconds">Connect AI</a>
</p>

<p align="center">
  <img src="./docs/assets/tunno-showcase.png" alt="Tunno Overview: Vault, SSH & SFTP, Visual SQL DataGrid, Antigravity CLI & Live AI Access Control" width="100%" />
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
| **Native &amp; Self-Healing** | **macOS** Universal `Tunno.app` (menu tray + `WKWebView`), **Windows** static `Tunno.exe` (Win32 tray), **Linux** static binary; `flock`/`LockFileEx` single-instance daemon, EN/中文, dark/light themes &amp; encrypted import/export. |

---

## How It Works

```text
AI Agent (Antigravity / Claude Code / Cursor / Codex / MCP)
   │  alias + command/query only (zero credentials)
   ▼
Tunno Local Daemon (127.0.0.1:19820 · Bearer Auth · Host Check)
   ├─ Caller PID Tracer & Per-Agent ACL (Read-Only / Deny / Pause)
   ├─ SQL / Redis Guards & Live Desktop Approval Popup
   └─ Local AES-256-GCM Vault (~/.tunno/tunno.db, decrypted in memory)
   │  authenticated session (up to 5-hop SSH bastion / HTTP / SOCKS5 proxy)
   ▼
SSH / SFTP / FTP(S) · MySQL · PostgreSQL · ClickHouse · SQLite · Redis
```

- **100% Local &amp; Zero Telemetry**: All credentials, configs, and audit logs stay on your machine (`~/.tunno/`, override with `TUNNO_DATA_DIR` or `--data-dir`). No cloud sync, no phone-home.
- **Hardened Loopback Daemon**: Listens only on `127.0.0.1`, enforces strict `Host` header validation (DNS-rebinding protection), and requires a per-run Bearer token or `HttpOnly` cookie on `/api/*` and `/mcp`.
- **Threat Model &amp; Master Password Mode**: Default mode stores a random 256-bit key in `~/.tunno/master.key` (`0600`) for frictionless startup — keeping secrets out of prompts, LLM context, and shell history. To also prevent untrusted local processes running under your OS user from reading the vault on disk, enable **Argon2id Master Password** mode in Settings (key stays in memory only; unlock via UI or `tun unlock`).

---

## Quick Install

**macOS &amp; Linux** (One-Line Installer)

```bash
curl -fsSL https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.sh | sh
```

- **macOS**: Installs Universal `/Applications/Tunno.app`, clears quarantine (`xattr -cr`), and links `tunno` &amp; `tun`.
- **Linux**: Installs static `amd64`/`arm64` binary to `/usr/local/bin/tunno` with symlink `tun`.

**Windows** (PowerShell)

```powershell
irm https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.ps1 | iex
```

Installs `tunno.exe`, `tun.exe`, and console-free `Tunno.exe` into `%LOCALAPPDATA%\Tunno\bin` and adds it to User `PATH`.

> **Upgrade**: Re-run the installer above — it automatically restarts any running daemon in place.

### Manual Download ([GitHub Releases](https://github.com/Eilo-Dit/Tunno/releases))

| Platform | Artifact |
| :--- | :--- |
| **macOS (Apple Silicon + Intel)** | `Tunno-vX.Y.Z-macOS-universal.zip` (`Tunno.app`) or `tunno_X.Y.Z_darwin_*.tar.gz` (CLI) |
| **Windows (amd64 / arm64)** | `Tunno-vX.Y.Z-windows-*.exe` (double-click) or `tunno_X.Y.Z_windows_*.zip` |
| **Linux (amd64 / arm64)** | `tunno_X.Y.Z_linux_*.tar.gz` |

> **macOS manual zip tip**: Run `xattr -cr /Applications/Tunno.app` once if dragging manually from a zip (done automatically by `install.sh`). SHA-256 `checksums.txt` is included with every release.

<details>
<summary><strong>Uninstall &amp; Data Directory</strong></summary>

- **Data directory**: `~/.tunno/` (`%USERPROFILE%\.tunno\` on Windows) stores `tunno.db`, optional `master.key`, and logs.
- **macOS**:
  ```bash
  tun daemon stop 2>/dev/null || true
  rm -rf /Applications/Tunno.app /usr/local/bin/tunno /usr/local/bin/tun
  # Optional: remove vault & settings -> rm -rf ~/.tunno
  ```
- **Linux**:
  ```bash
  tun daemon stop 2>/dev/null || true
  sudo rm -f /usr/local/bin/tunno /usr/local/bin/tun
  # Optional: remove vault & settings -> rm -rf ~/.tunno
  ```
- **Windows (PowerShell)**:
  ```powershell
  tun daemon stop 2>$null
  Remove-Item -Recurse -Force "$env:LOCALAPPDATA\Tunno"
  # Optional: remove vault & settings -> Remove-Item -Recurse -Force "$env:USERPROFILE\.tunno"
  ```

</details>

---

## Entry Points &amp; Linux Usage

All entry points share the same local encrypted vault (`~/.tunno/`) and auto-start the single-instance daemon on demand:

| Entry Point | How to Launch | Best For |
| :--- | :--- | :--- |
| **Desktop App** | Double-click `Tunno.app` (macOS) or `Tunno.exe` (Windows) | Daily workbench, native system tray &amp; live approval popups |
| **Web UI (`tun ui`)** | `tun ui` · `tun ui --browser` · `tun ui --no-open` | Open native/app window, force default browser, or print tokenized URL |
| **CLI (`tun` / `tunno`)** | `tun list` · `tun exec` · `tun sftp` · `tun sql` · `tun redis` | Direct terminal ops &amp; zero-credential CLI AI agents |
| **MCP Server** | `tun mcp` (`stdio`) or `http://127.0.0.1:<port>/mcp` | Standard MCP clients &amp; AI IDEs |
| **Daemon** | Auto-started, or `tun daemon run [--no-tray] [--port]` | Background vault, tunnel pool &amp; headless service |

**Using Tunno on Linux**:
- **Desktop Linux**: Run `tun ui` to launch a frameless Chromium/Chrome `--app` window (or `tun ui --browser` for your default browser). `tun` CLI and `tun mcp` work out of the box.
- **Headless / Remote Linux Server**: Use `tun` CLI / `tun mcp` directly over SSH, or manage connections from your local browser via SSH port forwarding (the daemon only binds `127.0.0.1`):
  ```bash
  # On remote Linux: start daemon in background & print the authenticated URL
  tun ui --no-open

  # On your laptop: forward port 19820, then open the printed URL locally
  ssh -L 19820:127.0.0.1:19820 user@your-linux-host
  ```

---

## Connect Any AI Agent in 5 Seconds

Open Tunno (`Tunno.app` or `tun ui`) and click **⚡ Connect AI** in the top-right bar:

| Mode | Setup | Compatible With |
| :--- | :--- | :--- |
| **Zero-Config Prompt** *(Recommended)* | Copy built-in prompt &amp; paste into chat — auto-discovers aliases via `tun list --json` | Antigravity, Claude Code, Cursor, Codex, Kiro, Windsurf, any CLI agent |
| **Standard MCP Server** | `stdio`: `tun mcp` · `HTTP`: `http://127.0.0.1:<port>/mcp` (Bearer token) | Any MCP-compatible IDE or agent |
| **Workspace Rule Files** | `tun init-rule --target claude\|cursor\|agents\|skill\|all` | Generates `CLAUDE.md`, `.cursor/rules/tunno.mdc`, `AGENTS.md`, `SKILL.md` |

<details>
<summary><strong>Manual MCP Configuration &amp; Exposed Tools</strong></summary>

Add Tunno to any MCP client (`stdio` transport):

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

Exposed MCP tools: `list_connections`, `ssh_exec`, `ssh_upload`, `ssh_download`, `sql_query`, `sql_schema`, `redis_exec`.

</details>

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

# Vault unlock & daemon management
tun unlock                # Unlock vault when Argon2id Master Password mode is enabled
tun daemon status
tun daemon restart
tun daemon stop
```

---

## Build from Source

Requires **Go 1.26+** and **Node.js 20+**.

```bash
git clone https://github.com/Eilo-Dit/Tunno.git
cd Tunno

make all            # Build frontend + binary (macOS also builds bin/Tunno.app)
# Or build & install CLI (tunno + tun) into /usr/local/bin in one step:
make install-local
make test           # Run tests
```

---

## License

[MIT](./LICENSE) — Issues and pull requests are welcome.
