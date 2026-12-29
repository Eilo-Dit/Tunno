package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLISubcommandsRegisteredAndInitRule(t *testing.T) {
	root := NewRootCmd(Deps{Version: "0.1.0-test"})

	// Check version subcommand
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"version"})
	if err := root.Execute(); err != nil {
		t.Fatalf("version failed: %v", err)
	}
	if !strings.Contains(out.String(), "0.1.0-test") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	// Check init-rule subcommand
	dir := t.TempDir()
	out.Reset()
	root.SetArgs([]string{"init-rule", "--target", "cursor", "--dir", dir})
	if err := root.Execute(); err != nil {
		t.Fatalf("init-rule failed: %v", err)
	}
	mdcPath := filepath.Join(dir, ".cursor", "rules", "tunno.mdc")
	if _, err := os.Stat(mdcPath); err != nil {
		t.Fatalf("expected %s to be created: %v", mdcPath, err)
	}

	// Verify all required subcommands are present
	required := []string{"ui", "daemon", "list", "exec", "sftp", "sql", "schema", "redis", "mcp", "init-rule", "unlock", "version"}
	registered := map[string]bool{}
	for _, c := range root.Commands() {
		registered[c.Name()] = true
	}
	for _, name := range required {
		if !registered[name] {
			t.Fatalf("expected subcommand %q to be registered", name)
		}
	}
}
