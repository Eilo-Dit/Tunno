package prompts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromptTemplatesAndMCPConfigs(t *testing.T) {
	if !strings.Contains(CLIZeroConfigPrompt(), "tun list --json") {
		t.Fatal("CLI prompt missing tun list --json")
	}
	if !strings.Contains(MCPAutoConfigPrompt(), "list_connections") {
		t.Fatal("MCP prompt missing list_connections")
	}

	stdio := MCPConfigStdio()
	servers := stdio["mcpServers"].(map[string]any)
	ag := servers["tunno"].(map[string]any)
	if ag["command"] != "tun" {
		t.Fatalf("unexpected stdio command: %v", ag["command"])
	}

	httpCfg := MCPConfigHTTP(45678, "tok-1")
	hServers := httpCfg["mcpServers"].(map[string]any)
	hag := hServers["tunno"].(map[string]any)
	if hag["url"] != "http://127.0.0.1:45678/mcp" {
		t.Fatalf("unexpected http url: %v", hag["url"])
	}
}

func TestWriteRulesAllTargets(t *testing.T) {
	dir := t.TempDir()
	for _, target := range RuleTargets() {
		fullPath, content, err := WriteRule(target, dir)
		if err != nil {
			t.Fatalf("WriteRule(%s): %v", target, err)
		}
		if content == "" {
			t.Fatalf("empty content for %s", target)
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatalf("read written rule %s: %v", fullPath, err)
		}
		if !strings.Contains(string(data), "Tunno") {
			t.Fatalf("rule %s missing Tunno instructions", target)
		}
	}

	// Check expected paths exist
	expectedFiles := []string{
		filepath.Join(dir, "CLAUDE.md"),
		filepath.Join(dir, "AGENTS.md"),
		filepath.Join(dir, ".cursor", "rules", "tunno.mdc"),
		filepath.Join(dir, ".agents", "skills", "tunno", "SKILL.md"),
	}
	for _, p := range expectedFiles {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected file %s to exist: %v", p, err)
		}
	}
}
