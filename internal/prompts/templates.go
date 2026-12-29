package prompts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func RuleTargets() []string { return []string{"claude", "cursor", "agents", "skill"} }

func CLIZeroConfigPrompt() string {
	return strings.TrimSpace(`我本机已安装并配置好 Tunno（命令行 ` + "`tun`" + `），统一托管了我的 SSH 服务器、ClickHouse、MySQL、PostgreSQL 和 Redis 凭证（含跳板机隧道）。
当你需要排查服务器问题、查数据库或查缓存时，请遵守以下规则：
1. 禁止向我索要服务器密码、私钥或数据库连接串。
2. 先运行 ` + "`tun list --json`" + ` 查看当前有哪些可用连接及其别名（alias）、类型和只读权限。
3. 使用对应命令操作：
   - SSH 命令：` + "`tun exec <alias> \"<command>\" --json`" + `
   - SFTP 上传/下载：` + "`tun sftp upload <alias> <local_path> <remote_path>`" + ` / ` + "`tun sftp download <alias> <remote_path> <local_path>`" + `
   - 查数据库结构：` + "`tun schema <alias> [db] [table]`" + `
   - 执行 SQL（ClickHouse/MySQL/PG）：` + "`tun sql <alias> \"<sql>\" --format json`" + `
   - 执行 Redis：` + "`tun redis <alias> <cmd> [args...]`" + `
4. 注意每个连接的 ` + "`access_mode`" + `（` + "`read-only`" + ` 连接仅支持只读查询）和 ` + "`env`" + ` 标签，操作 ` + "`prod`" + ` 环境前保持谨慎。`)
}

func MCPAutoConfigPrompt() string {
	return strings.TrimSpace(`请帮我把本地的 Tunno 配置为你当前的 MCP Server：
- 服务名称：tunno
- 传输方式：stdio
- 启动命令：tun
- 启动参数：["mcp"]
配置完成后，请调用 ` + "`list_connections`" + ` 工具确认是否连接成功。`)
}

func MCPConfigStdio() map[string]any {
	return map[string]any{"mcpServers": map[string]any{"tunno": map[string]any{"command": "tun", "args": []string{"mcp"}}}}
}

func MCPConfigHTTP(port int, token string) map[string]any {
	srv := map[string]any{"url": fmt.Sprintf("http://127.0.0.1:%d/mcp", port)}
	if token != "" {
		srv["headers"] = map[string]string{"Authorization": "Bearer " + token}
	}
	return map[string]any{"mcpServers": map[string]any{"tunno": srv}}
}

const commonRuleBody = `# Tunno Remote Infrastructure Access

This workspace uses **Tunno** (` + "`tun`" + ` CLI / ` + "`tunno`" + ` MCP server) to securely manage credentials and bastion tunnels for SSH, FTP/SFTP, ClickHouse, MySQL, PostgreSQL, and Redis.

## Rules

1. **Never ask for credentials** (passwords, private keys, passphrases, or connection strings). All credentials are stored encrypted in Tunno.
2. **Discover connections first**:
   - Via CLI: ` + "`tun list --json`" + `
   - Via MCP: call ` + "`list_connections`" + `
3. **Execute operations using aliases**:
   - SSH command: ` + "`tun exec <alias> \"<command>\" --json`" + ` (or MCP ` + "`ssh_exec`" + `)
   - SFTP upload/download: ` + "`tun sftp upload <alias> <local> <remote>`" + ` / ` + "`tun sftp download <alias> <remote> <local>`" + ` (or MCP ` + "`ssh_upload`" + ` / ` + "`ssh_download`" + `)
   - SQL schema inspection: ` + "`tun schema <alias> [database] [table] --json`" + ` (or MCP ` + "`sql_schema`" + `)
   - SQL query (ClickHouse / MySQL / PostgreSQL): ` + "`tun sql <alias> \"<query>\" --format json`" + ` (or MCP ` + "`sql_query`" + `)
   - Redis command: ` + "`tun redis <alias> <cmd> [args...] --json`" + ` (or MCP ` + "`redis_exec`" + `)
4. **Respect safety policies**:
   - Check each connection's ` + "`access_mode`" + ` (` + "`read-only`" + ` vs ` + "`read-write`" + `) and ` + "`env`" + ` (` + "`dev`" + ` / ` + "`staging`" + ` / ` + "`prod`" + `).
   - Be extra cautious with ` + "`prod`" + ` connections. Destructive commands may be blocked by Tunno Guard and all executions are recorded in the audit log.
`

func RuleSpec(target string) (string, string, error) {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "claude":
		return "CLAUDE.md", commonRuleBody, nil
	case "agents":
		return "AGENTS.md", commonRuleBody, nil
	case "cursor":
		return filepath.Join(".cursor", "rules", "tunno.mdc"), "---\ndescription: Use Tunno (tun CLI or MCP) for passwordless SSH, SFTP, ClickHouse, MySQL, PostgreSQL, and Redis access\nglobs:\nalwaysApply: true\n---\n\n" + commonRuleBody, nil
	case "skill":
		return filepath.Join(".agents", "skills", "tunno", "SKILL.md"), "---\nname: tunno\ndescription: Passwordless SSH, SFTP, ClickHouse, MySQL, PostgreSQL, and Redis access via Tunno (tun CLI / MCP) without exposing credentials.\n---\n\n" + commonRuleBody, nil
	default:
		return "", "", fmt.Errorf("unsupported rule target %q (supported: claude, cursor, agents, skill)", target)
	}
}

func WriteRule(target, dir string) (string, string, error) {
	relPath, content, err := RuleSpec(target)
	if err != nil {
		return "", "", err
	}
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			return "", "", fmt.Errorf("resolve working directory: %w", err)
		}
	}
	fullPath := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return "", "", fmt.Errorf("create rule directory: %w", err)
	}
	toWrite := content
	if target == "claude" || target == "agents" {
		if existing, readErr := os.ReadFile(fullPath); readErr == nil && len(existing) > 0 {
			existingStr := string(existing)
			if strings.Contains(existingStr, "# Tunno Remote Infrastructure Access") {
				return fullPath, content, nil
			}
			sep := "\n\n"
			if strings.HasSuffix(existingStr, "\n\n") {
				sep = ""
			} else if strings.HasSuffix(existingStr, "\n") {
				sep = "\n"
			}
			toWrite = existingStr + sep + content
		}
	}
	if err := os.WriteFile(fullPath, []byte(toWrite), 0o644); err != nil {
		return "", "", fmt.Errorf("write rule file: %w", err)
	}
	return fullPath, content, nil
}
