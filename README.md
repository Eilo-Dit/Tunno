# Tunno (`tun`)

<p align="center">
  <strong>One desktop ops workbench for you. One zero-credential gateway for every AI agent.</strong><br/>
  <em>No built-in AI — configure your servers &amp; databases once, then safely share them with Claude Code, Cursor, Codex, Kiro, Windsurf &amp; any MCP/CLI agent via a single prompt.</em>
</p>

<p align="center">
  <a href="./README_zh.md">简体中文</a> ·
  <a href="https://github.com/Eilo-Dit/Tunno/releases">Releases</a> ·
  <a href="#quick-install">Quick Install</a> ·
  <a href="#connect-any-ai-agent-in-5-seconds">Connect AI</a>
</p>

---

## Why Tunno? (No Built-in AI — By Design)

Most AI terminal tools try to lock you inside a single built-in AI chat. **Tunno takes the opposite approach**:

| | Traditional SSH/DB Clients (Termius / DBeaver) | Built-in AI Terminals | **Tunno (`tun`)** |
| :--- | :---: | :---: | :---: |
| Daily desktop workbench (SSH, SFTP, SQL Grid, Redis) | Yes | Partial | **Yes** |
| Works with **any** AI agent (Claude Code / Cursor / Codex / etc.) | No | Locked to built-in AI | **Yes — paste one prompt or MCP** |
| Credentials isolated from prompts &amp; LLMs | N/A | Often leaked in context | **Zero plaintext exposure** |
| Live per-agent approval &amp; read-only / kill-switch | No | Rare | **Yes — real-time desktop popup &amp; ACL** |

Configure your SSH hosts, multi-hop bastions, proxies, and databases **once** in Tunno. Use it yourself as a fast native desktop workbench, and let **every** AI coding session safely operate through `tun` CLI or MCP — **without ever handing over a password, private key, or connection string**.

---

## Key Features

- **Unified Ops Workbench (Human + AI Shared)**:
  - **SSH &amp; SFTP / FTP(S)**: Multi-tab binary-WebSocket PTY terminals (with clone-tab preserving working directory &amp; macOS IME/clipboard support), compact SFTP file manager (drag-and-drop upload, inline editor, bookmarks, octal chmod).
  - **Databases &amp; Cache**: **MySQL** ecosystem (MariaDB, TiDB, OceanBase, StarRocks, Apache Doris, Aurora MySQL), **PostgreSQL** ecosystem (CockroachDB, TimescaleDB, Supabase, Neon, Greenplum, YugabyteDB, Redshift), **ClickHouse** (Native TCP + HTTP JSON protocol compatible with Volcengine ByteHouse &amp; legacy ClickHouse, with auto-TLS detection), **SQLite**, and **Redis**.
  - **Visual SQL Data Grid**: Schema tree, `SHOW CREATE TABLE` copy, quick `WHERE` / `ORDER BY`, multi-row selection, staged cell edits with explicit apply.
- **Zero-Credential Local Vault**:
  - Credentials stay encrypted locally (`~/.tunno/tunno.db` + AES-256-GCM via `0600` `~/.tunno/master.key`, plus optional Argon2id **Master Password** mode where no key touches disk).
  - AI agents only see aliases, groups, types, and access modes — never raw secrets.
- **Caller Attribution, Live Approval &amp; Guardrails**:
  - Automatically identifies which agent invoked `tun` (Cursor, Claude Code, Codex, Kiro, Windsurf, VS Code, terminals) along with executable path and working directory.
  - Three approval policies (`auto`, `read-only` default, `always`) with real-time desktop approval popups (Approve Once / Approve Session / Deny) and per-caller live ACL (Read-Only / Read-Write / Deny / Pause).
  - SQL lexical read-only guard, Redis read-only allowlist, regex command blacklists, output truncation protection, and configurable audit log retention (default **7 days**, `0` = keep forever).
- **Multi-Hop SSH Bastions &amp; Flexible Proxy**:
  - Up to 5-hop SSH bastion chaining with cycle detection and keepalive pooling, plus global/per-connection HTTP CONNECT &amp; SOCKS5 proxy support across all protocols.
- **Cross-Platform Native Experience (No Developer Certificate Required)**:
  - **macOS**: Universal (`arm64` + `amd64`) `Tunno.app` with native `NSStatusBar` menu bar tray, native `WKWebView` window, Dock icon, and zero-drop `NSTextInputClient` terminal input.
  - **Windows**: Single static Go binary (`CGO_ENABLED=0`) with native Win32 system tray (`Shell_NotifyIconW`), frameless Edge/Chrome `--app` window, and console-free `Tunno.exe`.
  - **Linux**: Static single binary (`CGO_ENABLED=0`) for headless servers (`tun` CLI / MCP / SSH port-forwarded Web UI) or Chromium `--app` window on desktop Linux.
- **Self-Healing Single-Instance Daemon**:
  - Cross-platform kernel file lock (`flock` / `LockFileEx`) prevents duplicate daemons, auto-recovers hung instances, rotates `~/.tunno/daemon.log`, and provides one-command recovery via `tun daemon restart`.
- **Bilingual UI &amp; Easy Migration**:
  - Built-in `English` / `简体中文` i18n, dark/light themes, drag-and-drop grouping, and clipboard/file import-export.

---

## Quick Install

### macOS &amp; Linux (One-Line Installer)

```bash
curl -fsSL https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.sh | sh
```

- **macOS**: Downloads the Universal `Tunno.app` into `/Applications/Tunno.app`, clears quarantine (`xattr -cr`), and links `/usr/local/bin/tunno` &amp; `/usr/local/bin/tun`.
- **Linux**: Downloads the static binary for `amd64`/`arm64` to `/usr/local/bin/tunno` with symlink `tun`.

### Windows (PowerShell)

```powershell
irm https://raw.githubusercontent.com/Eilo-Dit/Tunno/main/install.ps1 | iex
```

Installs `tunno.exe`, `tun.exe`, and the console-free desktop `Tunno.exe` into `%LOCALAPPDATA%\Tunno\bin` and adds it to your User `PATH`.

### Manual Download (GitHub Releases)

Download pre-built binaries directly from [GitHub Releases](https://github.com/Eilo-Dit/Tunno/releases):

| Platform | Artifact |
| :--- | :--- |
| **macOS (Apple Silicon + Intel)** | `Tunno-vX.Y.Z-macOS-universal.zip` (`Tunno.app`) |
| **Windows (amd64 / arm64)** | `Tunno-vX.Y.Z-windows-amd64.exe` (double-click) or `tunno_X.Y.Z_windows_*.zip` |
| **Linux (amd64 / arm64)** | `tunno_X.Y.Z_linux_*.tar.gz` |

> **macOS manual zip tip**: Because Tunno is unsigned, if you drag `Tunno.app` manually from a downloaded zip, run `xattr -cr /Applications/Tunno.app` once before opening (the one-line installer above does this automatically).

---

## Connect Any AI Agent in 5 Seconds

Open Tunno (`Tunno.app` or `tun ui`) and click **⚡ Connect AI** in the top-right bar:

1. **Zero-Config Prompt (Recommended — works with every terminal-capable AI)**:
   Copy the built-in prompt and paste it into Claude Code, Cursor, Codex, Kiro, Windsurf, or any CLI agent. It immediately discovers aliases via `tun list --json` and operates safely without ever seeing a secret.
2. **Standard MCP Server**:
   - **stdio**: command `tun`, args `["mcp"]`
   - **HTTP**: `http://127.0.0.1:<port>/mcp` (with Bearer token)
3. **Generate Workspace Rule Files**:
   Run `tun init-rule --target claude|cursor|agents|skill` to generate `CLAUDE.md`, `.cursor/rules/tunno.mdc`, `AGENTS.md`, or `SKILL.md`.

---

## Common CLI Commands

```bash
# Open desktop UI (auto-starts persistent local daemon on 127.0.0.1:19820)
tun ui
tun ui --browser          # Force open in browser instead of native window
tun ui --no-open          # Print authenticated URL (great for remote Linux via SSH port-forward)

# Inspect & operate connections (zero credentials exposed)
tun list --json
tun exec prod-web "uptime && df -h" --json
tun sftp upload prod-web ./app.tar.gz /tmp/app.tar.gz
tun sftp download prod-web /var/log/app.log ./app.log
tun sql prod-ch "SELECT count() FROM events" --format json
tun schema prod-ch default events
tun redis prod-cache GET app:version

# Daemon management & one-command recovery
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

# Build frontend + binary (macOS also builds bin/Tunno.app)
make all

# Install CLI locally to /usr/local/bin (tunno + tun)
make install-local

# Run tests
make test
```

## License

[MIT](./LICENSE)
