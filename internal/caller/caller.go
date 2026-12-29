package caller

import (
	"os"
	"path/filepath"
	"strings"
)

// Info describes the calling host application/agent that invoked Tunno.
type Info struct {
	App  string `json:"app"`
	Path string `json:"path"`
	PID  int    `json:"pid"`
	Cwd  string `json:"cwd"`
}

type procEntry struct {
	PID, PPID int
	Path      string
}

type agentRule struct {
	name     string
	keywords []string
}

// Ordered by specificity: AI coding agents first, then IDEs, then terminal emulators.
var knownAgents = []agentRule{
	{"Cursor", []string{"cursor.app", "cursor-server", "/cursor", "\\cursor.exe"}},
	{"Claude Code", []string{"claude-code", "/claude", "\\claude.exe", "anthropic-ai/claude"}},
	{"Codex", []string{"/codex", "\\codex.exe", "openai-codex", "codex-cli"}},
	{"Antigravity", []string{"antigravity"}},
	{"Kiro", []string{"kiro.app", "/kiro", "\\kiro.exe"}},
	{"Windsurf", []string{"windsurf.app", "/windsurf", "\\windsurf.exe"}},
	{"VS Code", []string{"visual studio code", "code helper", "vscode-server", "/code", "\\code.exe"}},
	{"mcode", []string{"/mcode", "\\mcode.exe"}},
	{"dsh", []string{"/dsh", "\\dsh.exe"}},
	{"Warp", []string{"warp.app", "/warp"}},
	{"iTerm2", []string{"iterm.app", "iterm2"}},
	{"Ghostty", []string{"ghostty"}},
	{"Alacritty", []string{"alacritty"}},
	{"Kitty", []string{"kitty"}},
	{"Terminal", []string{"terminal.app", "windowsterminal"}},
}

var shellNames = map[string]bool{
	"sh": true, "zsh": true, "bash": true, "fish": true, "dash": true, "ksh": true,
	"csh": true, "tcsh": true, "cmd.exe": true, "powershell.exe": true, "pwsh": true,
	"pwsh.exe": true, "login": true, "env": true, "sudo": true, "tmux": true, "screen": true,
}

// Detect inspects the ancestor process chain and environment variables to identify the calling app.
func Detect() Info {
	cwd, _ := os.Getwd()
	info := Info{App: strings.TrimSpace(os.Getenv("TUNNO_CALLER")), PID: os.Getppid(), Cwd: cwd}
	chain := ancestorChain(os.Getppid(), 10)

	var firstNonShell *procEntry
	for i := range chain {
		p := &chain[i]
		lowerPath := strings.ToLower(p.Path)
		base := strings.TrimPrefix(strings.ToLower(filepath.Base(p.Path)), "-")
		if firstNonShell == nil && base != "" && !shellNames[base] && base != "node" && base != "python" && base != "python3" {
			firstNonShell = p
		}
		for _, rule := range knownAgents {
			if matchesRule(lowerPath, base, rule.keywords) {
				if info.App == "" {
					info.App = rule.name
				}
				info.Path, info.PID = p.Path, p.PID
				return info
			}
		}
	}

	if envApp := detectFromEnv(); envApp != "" && info.App == "" {
		info.App = envApp
	}
	picked := firstNonShell
	if picked == nil && len(chain) > 0 {
		picked = &chain[0]
	}
	if picked != nil {
		info.Path, info.PID = picked.Path, picked.PID
		if info.App == "" {
			info.App = cleanAppName(picked.Path)
		}
	}
	if info.App == "" {
		info.App = "CLI"
	}
	return info
}

func matchesRule(lowerPath, base string, keywords []string) bool {
	for _, kw := range keywords {
		if strings.Contains(lowerPath, kw) || base == strings.TrimPrefix(kw, "/") {
			return true
		}
	}
	return false
}

func detectFromEnv() string {
	switch {
	case os.Getenv("CLAUDECODE") != "" || os.Getenv("CLAUDE_CODE_ENTRYPOINT") != "":
		return "Claude Code"
	case os.Getenv("CURSOR_TRACE_ID") != "" || os.Getenv("CURSOR_AGENT") != "":
		return "Cursor"
	case os.Getenv("CODEX_SANDBOX") != "" || os.Getenv("CODEX_THREAD_ID") != "" || os.Getenv("CODEX_CI") != "":
		return "Codex"
	case os.Getenv("KIRO_VERSION") != "":
		return "Kiro"
	}
	if tp := strings.TrimSpace(os.Getenv("TERM_PROGRAM")); tp != "" {
		switch strings.ToLower(tp) {
		case "vscode":
			return "VS Code"
		case "iterm.app":
			return "iTerm2"
		case "apple_terminal":
			return "Terminal"
		case "warpterminal":
			return "Warp"
		default:
			return tp
		}
	}
	return ""
}

func cleanAppName(exePath string) string {
	if exePath == "" {
		return ""
	}
	for _, part := range strings.Split(exePath, string(filepath.Separator)) {
		if strings.HasSuffix(part, ".app") {
			return strings.TrimSuffix(part, ".app")
		}
	}
	return strings.TrimPrefix(filepath.Base(exePath), "-")
}

func walkTable(table map[int]procEntry, startPID, maxDepth, minPID int) []procEntry {
	var chain []procEntry
	visited := map[int]bool{}
	for pid := startPID; len(chain) < maxDepth && pid > minPID && !visited[pid]; {
		visited[pid] = true
		entry, ok := table[pid]
		if !ok {
			break
		}
		chain = append(chain, entry)
		if entry.PPID <= minPID || entry.PPID == pid {
			break
		}
		pid = entry.PPID
	}
	return chain
}
