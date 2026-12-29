package daemon

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Eilo-Dit/Tunno/internal/connector"
	"github.com/Eilo-Dit/Tunno/internal/guard"
	"github.com/Eilo-Dit/Tunno/internal/model"
	"github.com/Eilo-Dit/Tunno/internal/vault"
)

func setupRealDaemon(t *testing.T) (*Server, *vault.SQLiteStore, string) {
	t.Helper()
	dataDir := t.TempDir()
	store, err := vault.NewStore(dataDir, vault.WithMemoryKeyring())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	st := model.DefaultGuardSettings()
	st.DefaultApprovalPolicy = string(model.ApprovalAuto)
	if err := store.SaveSettings(st); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	connMgr := connector.NewManager()
	t.Cleanup(func() { _ = connMgr.Close() })

	srv, err := NewServer(ServerConfig{Store: store, Guard: guard.NewChecker(), Connector: connMgr, DataDir: dataDir, Token: "test-token"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return srv, store, dataDir
}

func doReq(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, "http://127.0.0.1"+path, &buf)
	req.Host = "127.0.0.1"
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestDaemon_SQLiteAndCallerACL_EndToEnd(t *testing.T) {
	srv, store, dataDir := setupRealDaemon(t)
	h := srv.Handler()

	dbPath := filepath.Join(t.TempDir(), "app.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sample sqlite: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL); INSERT INTO items (name) VALUES ('one');`); err != nil {
		t.Fatalf("init sample sqlite: %v", err)
	}
	_ = db.Close()

	// 1. Create SQLite connection with empty host and port 0
	rec := doReq(t, h, http.MethodPost, "/api/connections", map[string]any{
		"alias": "local-db", "type": "sqlite", "env": "dev", "access_mode": "read-only",
		"host": "", "port": 0, "database_name": dbPath,
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create sqlite conn failed: %d %s", rec.Code, rec.Body.String())
	}
	var created model.Connection
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Host != "local" || created.Port != 0 || created.Type != model.ConnSQLite {
		t.Fatalf("unexpected created sqlite conn: err=%v conn=%+v", err, created)
	}

	// 2. Test SQLite connection & 3. Schema inspection
	if rec = doReq(t, h, http.MethodPost, "/api/connections/"+created.ID+"/test", nil, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("test sqlite conn failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, h, http.MethodGet, "/api/connections/"+created.ID+"/schema?database=main&table=items", nil, nil)
	var schema model.SchemaResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &schema) != nil || len(schema.Columns) != 2 || !schema.Columns[0].PrimaryKey {
		t.Fatalf("unexpected schema: status=%d cols=%+v", rec.Code, schema.Columns)
	}

	// 4. CLI caller queries SQLite -> recorded in /api/callers
	cliHeaders := map[string]string{
		"X-Source": "cli", "X-Caller-App": "Cursor", "X-Caller-Cwd": "/workspace/demo",
		"X-Caller-Path": "/Applications/Cursor.app", "X-Caller-Pid": "4242",
	}
	if rec = doReq(t, h, http.MethodPost, "/api/connections/"+created.ID+"/sql", map[string]any{"query": "SELECT id, name FROM items"}, cliHeaders); rec.Code != http.StatusOK {
		t.Fatalf("cli SELECT failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, h, http.MethodGet, "/api/callers", nil, nil)
	var callersResp struct {
		Callers []model.ActiveCaller  `json:"callers"`
		Rules   []model.CallerACLRule `json:"rules"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &callersResp) != nil || len(callersResp.Callers) != 1 || callersResp.Callers[0].Key != "Cursor|/workspace/demo" {
		t.Fatalf("unexpected /api/callers: %d %+v", rec.Code, callersResp.Callers)
	}

	// 5. Override read-only connection to read-write -> INSERT succeeds
	if rec = doReq(t, h, http.MethodPut, "/api/callers/acl", map[string]any{
		"caller_key": "Cursor|/workspace/demo", "connection_id": created.ID, "mode": "read-write", "persist": true,
	}, nil); rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/callers/acl failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = doReq(t, h, http.MethodPost, "/api/connections/"+created.ID+"/sql", map[string]any{"query": "INSERT INTO items (name) VALUES ('two')"}, cliHeaders); rec.Code != http.StatusOK {
		t.Fatalf("expected INSERT to succeed under read-write override: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Set caller ACL to deny -> filtered from list & blocked on /sql
	if rec = doReq(t, h, http.MethodPut, "/api/callers/acl", map[string]any{
		"caller_key": "Cursor|/workspace/demo", "connection_id": created.ID, "mode": "deny", "persist": true,
	}, nil); rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/callers/acl deny failed: %d", rec.Code)
	}
	rec = doReq(t, h, http.MethodGet, "/api/connections", nil, cliHeaders)
	var visibleConns []model.Connection
	_ = json.Unmarshal(rec.Body.Bytes(), &visibleConns)
	if len(visibleConns) != 0 {
		t.Fatalf("expected denied connection to be filtered, got %d", len(visibleConns))
	}
	if rec = doReq(t, h, http.MethodPost, "/api/connections/"+created.ID+"/sql", map[string]any{"query": "SELECT * FROM items"}, cliHeaders); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "CALLER_ACCESS_DENIED") {
		t.Fatalf("expected 403 CALLER_ACCESS_DENIED, got %d %s", rec.Code, rec.Body.String())
	}

	// 7. Persisted rule survives in settings & re-hydrates in a new server
	if savedSettings, err := store.GetSettings(); err != nil || len(savedSettings.CallerACLRules) != 1 || savedSettings.CallerACLRules[0].Mode != model.CallerACLDeny {
		t.Fatalf("expected persisted deny rule, got err=%v rules=%+v", err, savedSettings.CallerACLRules)
	}
	srv2, err := NewServer(ServerConfig{Store: store, Guard: guard.NewChecker(), Connector: connector.NewManager(), DataDir: dataDir, Token: "test-token"})
	if err != nil {
		t.Fatalf("NewServer #2: %v", err)
	}
	if rec = doReq(t, srv2.Handler(), http.MethodPost, "/api/connections/"+created.ID+"/sql", map[string]any{"query": "SELECT * FROM items"}, cliHeaders); rec.Code != http.StatusForbidden {
		t.Fatalf("expected persisted deny rule to block on restarted server, got %d", rec.Code)
	}

	// 8. Delete rule and test Pause kill-switch
	if rec = doReq(t, h, http.MethodDelete, "/api/callers/acl?caller_key=Cursor|/workspace/demo&connection_id="+created.ID, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/callers/acl failed: %d", rec.Code)
	}
	if rec = doReq(t, h, http.MethodPost, "/api/callers/pause", map[string]any{"caller_key": "Cursor|*", "paused": true}, nil); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/callers/pause failed: %d", rec.Code)
	}
	if rec = doReq(t, h, http.MethodPost, "/api/connections/"+created.ID+"/sql", map[string]any{"query": "SELECT * FROM items"}, cliHeaders); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "CALLER_ACCESS_DENIED") {
		t.Fatalf("expected 403 CALLER_ACCESS_DENIED when paused, got %d %s", rec.Code, rec.Body.String())
	}

	// 9. Verify SSE /api/events emits caller_updated
	ts := httptest.NewServer(h)
	defer ts.Close()
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/events", nil)
	sseReq.Header.Set("Authorization", "Bearer test-token")
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE connect: %v", err)
	}
	defer sseResp.Body.Close()

	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = doReq(t, h, http.MethodPost, "/api/callers/pause", map[string]any{"caller_key": "Cursor|*", "paused": false}, nil)
	}()

	scanner := bufio.NewScanner(sseResp.Body)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "event: caller_updated" {
			return
		}
	}
	t.Fatalf("expected SSE event: caller_updated")
}
