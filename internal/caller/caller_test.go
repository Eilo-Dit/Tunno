package caller

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectReturnsNonEmpty(t *testing.T) {
	info := Detect()
	if strings.TrimSpace(info.App) == "" {
		t.Fatalf("expected non-empty App from Detect(), got %+v", info)
	}
	if strings.TrimSpace(info.Cwd) == "" {
		t.Fatalf("expected non-empty Cwd from Detect(), got %+v", info)
	}
}

func TestDetectExplicitEnvOverride(t *testing.T) {
	t.Setenv("TUNNO_CALLER", "MyCustomAgent")
	info := Detect()
	if info.App != "MyCustomAgent" {
		t.Fatalf("expected App=MyCustomAgent, got %q", info.App)
	}
}

func TestDetectFromEnv(t *testing.T) {
	clearEnv := func(t *testing.T) {
		t.Helper()
		for _, k := range []string{
			"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT",
			"CURSOR_TRACE_ID", "CURSOR_AGENT",
			"CODEX_SANDBOX", "CODEX_THREAD_ID", "CODEX_CI",
			"KIRO_VERSION", "TERM_PROGRAM",
		} {
			t.Setenv(k, "")
		}
	}

	cases := []struct {
		name string
		key  string
		val  string
		want string
	}{
		{"claude code", "CLAUDECODE", "1", "Claude Code"},
		{"claude entrypoint", "CLAUDE_CODE_ENTRYPOINT", "cli", "Claude Code"},
		{"cursor agent", "CURSOR_AGENT", "1", "Cursor"},
		{"codex sandbox", "CODEX_SANDBOX", "seatbelt", "Codex"},
		{"kiro", "KIRO_VERSION", "0.5.0", "Kiro"},
		{"vscode term", "TERM_PROGRAM", "vscode", "VS Code"},
		{"iterm term", "TERM_PROGRAM", "iTerm.app", "iTerm2"},
		{"apple terminal", "TERM_PROGRAM", "Apple_Terminal", "Terminal"},
		{"warp terminal", "TERM_PROGRAM", "WarpTerminal", "Warp"},
		{"custom term", "TERM_PROGRAM", "WezTerm", "WezTerm"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(tc.key, tc.val)
			if got := detectFromEnv(); got != tc.want {
				t.Fatalf("detectFromEnv() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMatchesRulePatterns(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"/Applications/Cursor.app/Contents/MacOS/Cursor", "Cursor"},
		{"/usr/local/bin/claude", "Claude Code"},
		{"/opt/homebrew/bin/codex", "Codex"},
		{"/Applications/Antigravity.app/Contents/MacOS/Antigravity", "Antigravity"},
		{"/Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper", "VS Code"},
		{"/Applications/iTerm.app/Contents/MacOS/iTerm2", "iTerm2"},
		{"/Applications/Ghostty.app/Contents/MacOS/ghostty", "Ghostty"},
	}

	for _, tc := range cases {
		lower := strings.ToLower(tc.path)
		base := strings.TrimPrefix(strings.ToLower(filepath.Base(tc.path)), "-")
		matched := ""
		for _, rule := range knownAgents {
			if matchesRule(lower, base, rule.keywords) {
				matched = rule.name
				break
			}
		}
		if matched != tc.want {
			t.Errorf("path %q matched %q, want %q", tc.path, matched, tc.want)
		}
	}
}

func TestCleanAppName(t *testing.T) {
	if got := cleanAppName("/Applications/Warp.app/Contents/MacOS/stable"); got != "Warp" {
		t.Fatalf("cleanAppName(.app) = %q, want Warp", got)
	}
	if got := cleanAppName("/usr/local/bin/-zsh"); got != "zsh" {
		t.Fatalf("cleanAppName(-zsh) = %q, want zsh", got)
	}
	if got := cleanAppName(""); got != "" {
		t.Fatalf("cleanAppName(\"\") = %q, want empty", got)
	}
}
