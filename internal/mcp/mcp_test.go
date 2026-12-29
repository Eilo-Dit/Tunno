package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

type mockBackend struct {
	conns       []model.Connection
	execResult  *model.ExecResult
	sqlResult   *model.SQLResult
	schemaRes   *model.SchemaResult
	redisResult *model.RedisResult
	uploadBytes int64
	dlBytes     int64
	err         error
	lastAlias   string
	lastCommand string
	lastArgs    []string
}

func (m *mockBackend) ListConnections(_ context.Context, connType string) ([]model.Connection, error) {
	if m.err != nil {
		return nil, m.err
	}
	if connType == "" {
		return m.conns, nil
	}
	var out []model.Connection
	for _, c := range m.conns {
		if string(c.Type) == connType {
			out = append(out, c)
		}
	}
	return out, nil
}
func (m *mockBackend) SSHExec(_ context.Context, alias, command string, _ int) (*model.ExecResult, error) {
	m.lastAlias, m.lastCommand = alias, command
	return m.execResult, m.err
}
func (m *mockBackend) SSHUpload(_ context.Context, alias, _, _ string) (int64, error) {
	m.lastAlias = alias
	return m.uploadBytes, m.err
}
func (m *mockBackend) SSHDownload(_ context.Context, alias, _, _ string) (int64, error) {
	m.lastAlias = alias
	return m.dlBytes, m.err
}
func (m *mockBackend) SQLQuery(_ context.Context, alias, query string, _ int) (*model.SQLResult, error) {
	m.lastAlias, m.lastCommand = alias, query
	return m.sqlResult, m.err
}
func (m *mockBackend) SQLSchema(_ context.Context, alias, _, _ string) (*model.SchemaResult, error) {
	m.lastAlias = alias
	return m.schemaRes, m.err
}
func (m *mockBackend) RedisExec(_ context.Context, alias string, args []string) (*model.RedisResult, error) {
	m.lastAlias, m.lastArgs = alias, args
	return m.redisResult, m.err
}

func rpcCall(t *testing.T, handler http.Handler, id int, method string, params any) map[string]any {
	t.Helper()
	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	raw := strings.TrimSpace(rec.Body.String())
	if strings.HasPrefix(raw, "event:") || strings.Contains(raw, "\ndata:") {
		for _, line := range strings.Split(raw, "\n") {
			if strings.HasPrefix(line, "data:") {
				raw = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				break
			}
		}
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("unmarshal rpc response (%q): %v", raw, err)
	}
	return resp
}

func TestMCPToolsRegisteredAndExecuted(t *testing.T) {
	mb := &mockBackend{
		conns: []model.Connection{
			{ID: "1", Alias: "prod-web", Type: model.ConnSSH, Env: model.EnvProd, AccessMode: model.AccessReadOnly},
			{ID: "2", Alias: "prod-ch", Type: model.ConnClickHouse, Env: model.EnvProd, AccessMode: model.AccessReadOnly},
		},
		execResult:  &model.ExecResult{Stdout: "hello\n"},
		sqlResult:   &model.SQLResult{Columns: []string{"cnt"}, Rows: [][]any{{42}}, RowCount: 1},
		schemaRes:   &model.SchemaResult{Databases: []string{"default", "analytics"}},
		redisResult: &model.RedisResult{Value: "PONG", Formatted: "PONG"},
		uploadBytes: 128, dlBytes: 256,
	}
	h := NewHTTPHandler(mb, "0.1.0-test")

	// 1. tools/list
	tools := rpcCall(t, h, 1, "tools/list", nil)["result"].(map[string]any)["tools"].([]any)
	seen := map[string]bool{}
	for _, rawTool := range tools {
		seen[rawTool.(map[string]any)["name"].(string)] = true
	}
	for _, name := range []string{"list_connections", "ssh_exec", "ssh_upload", "ssh_download", "sql_query", "sql_schema", "redis_exec"} {
		if !seen[name] {
			t.Fatalf("expected tool %q to be registered", name)
		}
	}

	// 2-5. tool calls
	cases := []struct {
		id           int
		tool         string
		args         map[string]any
		wantContains string
		wantNot      string
	}{
		{2, "list_connections", map[string]any{"type": "ssh"}, "prod-web", "prod-ch"},
		{3, "ssh_exec", map[string]any{"alias": "prod-web", "command": "echo hello", "timeout": 10}, "hello", ""},
		{4, "sql_query", map[string]any{"alias": "prod-ch", "query": "SELECT count() FROM events", "limit": 10}, "42", ""},
		{5, "redis_exec", map[string]any{"alias": "prod-rd", "args": []string{"PING"}}, "PONG", ""},
	}
	for _, tc := range cases {
		resp := rpcCall(t, h, tc.id, "tools/call", map[string]any{"name": tc.tool, "arguments": tc.args})
		text := extractFirstText(t, resp)
		if !strings.Contains(text, tc.wantContains) || (tc.wantNot != "" && strings.Contains(text, tc.wantNot)) {
			t.Fatalf("unexpected %s output: %s", tc.tool, text)
		}
	}

	// 6. error propagation returns isError=true
	mb.err = errors.New("blocked by guard")
	errRes := rpcCall(t, h, 6, "tools/call", map[string]any{
		"name": "ssh_exec", "arguments": map[string]any{"alias": "prod-web", "command": "rm -rf /"},
	})["result"].(map[string]any)
	if isErr, _ := errRes["isError"].(bool); !isErr {
		t.Fatalf("expected isError=true, got %v", errRes)
	}
}

func extractFirstText(t *testing.T, resp map[string]any) string {
	t.Helper()
	res, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing result in %v", resp)
	}
	content, ok := res["content"].([]any)
	if !ok || len(content) == 0 {
		t.Fatalf("missing content in %v", res)
	}
	return content[0].(map[string]any)["text"].(string)
}
