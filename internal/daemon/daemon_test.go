package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/EiloPike/Tunno/internal/model"
	"github.com/EiloPike/Tunno/internal/vault"
)

type mockGuard struct{}

func (g *mockGuard) CheckSSH(_ model.Connection, cmd string, _ []model.GuardRule) model.CheckDecision {
	if strings.Contains(cmd, "rm -rf /") {
		return model.CheckDecision{Allowed: false, Reason: "dangerous rm -rf / blocked", RuleID: "builtin-rm"}
	}
	return model.CheckDecision{Allowed: true}
}
func (g *mockGuard) CheckSQL(c model.Connection, q string, _ []model.GuardRule) model.CheckDecision {
	if c.AccessMode == model.AccessReadOnly && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "DROP") {
		return model.CheckDecision{Allowed: false, Reason: "read-only connection blocks DROP"}
	}
	return model.CheckDecision{Allowed: true}
}
func (g *mockGuard) CheckRedis(model.Connection, []string, []model.GuardRule) model.CheckDecision {
	return model.CheckDecision{Allowed: true}
}
func (g *mockGuard) CheckFileWrite(c model.Connection, _, _ string) model.CheckDecision {
	if c.AccessMode == model.AccessReadOnly {
		return model.CheckDecision{Allowed: false, Reason: "connection is read-only"}
	}
	return model.CheckDecision{Allowed: true}
}
func (g *mockGuard) TruncateSSH(out, errOut string, _ int) (string, string, bool, string) {
	return out, errOut, false, ""
}
func (g *mockGuard) TruncateSQL(*model.SQLResult, int, int) {}

type memFileOp struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (f *memFileOp) List(context.Context, string) ([]model.FileEntry, error) {
	return []model.FileEntry{{Name: "hello.txt", Path: "/tmp/hello.txt", Size: 5, Mode: "-rw-r--r--"}}, nil
}
func (f *memFileOp) Upload(_ context.Context, p string, r io.Reader) (int64, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	f.mu.Lock()
	f.files[p] = b
	f.mu.Unlock()
	return int64(len(b)), nil
}
func (f *memFileOp) Download(_ context.Context, p string, w io.Writer) (int64, error) {
	f.mu.Lock()
	b, ok := f.files[p]
	f.mu.Unlock()
	if !ok {
		return 0, errors.New("file not found")
	}
	n, err := w.Write(b)
	return int64(n), err
}
func (f *memFileOp) ReadContent(_ context.Context, p string, _ int64) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, errors.New("file not found")
}
func (f *memFileOp) WriteContent(_ context.Context, p string, d []byte) error {
	f.mu.Lock()
	f.files[p] = d
	f.mu.Unlock()
	return nil
}
func (f *memFileOp) Mkdir(context.Context, string) error          { return nil }
func (f *memFileOp) Rename(context.Context, string, string) error { return nil }
func (f *memFileOp) Delete(context.Context, string) error         { return nil }
func (f *memFileOp) Chmod(context.Context, string, uint32) error  { return nil }
func (f *memFileOp) Close() error                                 { return nil }

type mockConnector struct{ fileOp *memFileOp }

func (c *mockConnector) Close() error                { return nil }
func (c *mockConnector) ActiveTunnels() int          { return 2 }
func (c *mockConnector) InvalidateConnection(string) {}
func (c *mockConnector) TestConnection(context.Context, model.ConnectionWithSecret, func(string) (*model.ConnectionWithSecret, error)) (int64, error) {
	return 12, nil
}
func (c *mockConnector) SSHExec(_ context.Context, _ model.ConnectionWithSecret, cmd string, _ int, _ func(string) (*model.ConnectionWithSecret, error)) (*model.ExecResult, error) {
	return &model.ExecResult{Stdout: "ok:" + cmd, ExitCode: 0, DurationMs: 5}, nil
}
func (c *mockConnector) SSHOpenPTY(context.Context, model.ConnectionWithSecret, int, int, func(string) (*model.ConnectionWithSecret, error)) (model.PTYSession, error) {
	return nil, errors.New("not implemented in mock")
}
func (c *mockConnector) OpenFileOperator(context.Context, model.ConnectionWithSecret, func(string) (*model.ConnectionWithSecret, error)) (model.FileOperator, error) {
	return c.fileOp, nil
}
func (c *mockConnector) SFTPUpload(ctx context.Context, _ model.ConnectionWithSecret, r io.Reader, p string, _ func(string) (*model.ConnectionWithSecret, error)) (int64, error) {
	return c.fileOp.Upload(ctx, p, r)
}
func (c *mockConnector) SFTPDownload(ctx context.Context, _ model.ConnectionWithSecret, p string, w io.Writer, _ func(string) (*model.ConnectionWithSecret, error)) (int64, error) {
	return c.fileOp.Download(ctx, p, w)
}
func (c *mockConnector) SQLQuery(context.Context, model.ConnectionWithSecret, string, int, int, func(string) (*model.ConnectionWithSecret, error)) (*model.SQLResult, error) {
	return &model.SQLResult{Columns: []string{"one"}, Rows: [][]any{{1}}, RowCount: 1}, nil
}
func (c *mockConnector) SQLSchema(context.Context, model.ConnectionWithSecret, string, string, func(string) (*model.ConnectionWithSecret, error)) (*model.SchemaResult, error) {
	return &model.SchemaResult{Databases: []string{"default"}}, nil
}
func (c *mockConnector) RedisExec(context.Context, model.ConnectionWithSecret, []string, func(string) (*model.ConnectionWithSecret, error)) (*model.RedisResult, error) {
	return &model.RedisResult{Value: "PONG", Formatted: "PONG"}, nil
}

func newTestDaemon(t *testing.T) (*httptest.Server, *Server, *vault.SQLiteStore) {
	t.Helper()
	dir := t.TempDir()
	store, err := vault.NewStore(dir, vault.WithMemoryKeyring())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	st := model.DefaultGuardSettings()
	st.DefaultApprovalPolicy = string(model.ApprovalAuto)
	_ = store.SaveSettings(st)

	srv, err := NewServer(ServerConfig{
		Store: store, Guard: &mockGuard{}, Connector: &mockConnector{fileOp: &memFileOp{files: map[string][]byte{}}},
		Token: "test-session-token-123", Version: "0.1.0-test", DataDir: dir,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, srv, store
}

func doAuthHTTP(t *testing.T, method, rawURL, token, contentType string, body io.Reader) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, rawURL, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, rawURL, err)
	}
	return resp
}

func TestHealthAndAuthAndHostHeader(t *testing.T) {
	ts, srv, _ := newTestDaemon(t)
	for _, tc := range []struct {
		path string
		want int
	}{{"/health", http.StatusOK}, {"/api/connections", http.StatusUnauthorized}} {
		resp := doAuthHTTP(t, http.MethodGet, ts.URL+tc.path, "", "", nil)
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("GET %s: expected %d, got %d", tc.path, tc.want, resp.StatusCode)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "http://evil.com:8080/health", nil)
	req.Host = "evil.com:8080"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for evil Host header, got %d", rec.Code)
	}

	resp3 := doAuthHTTP(t, http.MethodGet, ts.URL+"/?token="+srv.Token(), "", "", nil)
	resp3.Body.Close()
	var tokenCookie *http.Cookie
	for _, c := range resp3.Cookies() {
		if c.Name == tokenCookieName {
			tokenCookie = c
		}
	}
	if tokenCookie == nil || !tokenCookie.HttpOnly || tokenCookie.Value != srv.Token() {
		t.Fatalf("expected HttpOnly %s cookie, got %+v", tokenCookieName, tokenCookie)
	}

	apiReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/connections", nil)
	apiReq.AddCookie(tokenCookie)
	resp4, err := http.DefaultClient.Do(apiReq)
	if err != nil {
		t.Fatalf("GET /api/connections with cookie: %v", err)
	}
	resp4.Body.Close()
	if resp4.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with cookie, got %d", resp4.StatusCode)
	}
}

func TestConnectionsGuardAuditAndVaultLocked(t *testing.T) {
	ts, srv, store := newTestDaemon(t)
	client := NewClient(ts.URL, srv.Token(), "cli")

	resp := doAuthHTTP(t, http.MethodPost, ts.URL+"/api/connections", srv.Token(), "application/json",
		strings.NewReader(`{"alias":"prod-web","type":"ssh","env":"prod","access_mode":"read-write","host":"10.0.0.1","port":22,"username":"ops"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}

	if conns, err := client.ListConnections(context.Background(), "ssh", "prod"); err != nil || len(conns) != 1 || conns[0].Alias != "prod-web" {
		t.Fatalf("unexpected ListConnections: %v, %+v", err, conns)
	}
	if execRes, err := client.SSHExec(context.Background(), "prod-web", "uptime", 10); err != nil || execRes.Stdout != "ok:uptime" {
		t.Fatalf("unexpected SSHExec: %v, %+v", err, execRes)
	}

	_, err := client.SSHExec(context.Background(), "prod-web", "rm -rf /", 10)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden || apiErr.Code != "GUARD_BLOCKED" {
		t.Fatalf("expected 403 GUARD_BLOCKED, got %v", err)
	}
	if logs, total, _ := store.ListAuditLogs(model.AuditFilter{Status: "blocked"}); total != 1 || len(logs) != 1 || logs[0].Source != "cli" || logs[0].Command != "rm -rf /" {
		t.Fatalf("expected 1 blocked audit log, got total=%d logs=%+v", total, logs)
	}

	if err := store.EnableMasterPassword("secret"); err != nil {
		t.Fatalf("EnableMasterPassword: %v", err)
	}
	if err := store.Lock(); err != nil {
		t.Fatalf("Lock: %v", err)
	}
	_, err = client.SSHExec(context.Background(), "prod-web", "uptime", 10)
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusLocked || apiErr.Code != "VAULT_LOCKED" {
		t.Fatalf("expected 423 VAULT_LOCKED, got %v", err)
	}
}

func TestFileUploadDownloadAndSettings(t *testing.T) {
	ts, srv, store := newTestDaemon(t)
	client := NewClient(ts.URL, srv.Token(), "web")

	_, _ = store.CreateConnection(model.ConnectionUpsertRequest{
		Alias: "ro-ssh", Type: model.ConnSSH, AccessMode: model.AccessReadOnly, Host: "10.0.0.2", Port: 22,
	})
	tmpDir := t.TempDir()
	localSrc := filepath.Join(tmpDir, "sample.txt")
	if err := os.WriteFile(localSrc, []byte("hello tunno"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := client.SFTPUpload(context.Background(), "ro-ssh", localSrc, "/tmp/sample.txt")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on read-only upload, got %v", err)
	}

	_, _ = store.UpdateAccessMode("ro-ssh", model.AccessReadWrite)
	n, err := client.SFTPUpload(context.Background(), "ro-ssh", localSrc, "/tmp/sample.txt")
	if err != nil || n != int64(len("hello tunno")) {
		t.Fatalf("expected successful upload, got n=%d err=%v", n, err)
	}
	localDst := filepath.Join(tmpDir, "downloaded.txt")
	if dn, err := client.SFTPDownload(context.Background(), "ro-ssh", "/tmp/sample.txt", localDst); err != nil || dn != n {
		t.Fatalf("expected successful download, got n=%d err=%v", dn, err)
	}
	if got, _ := os.ReadFile(localDst); string(got) != "hello tunno" {
		t.Fatalf("downloaded content mismatch: %q", string(got))
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "dirfile.txt")
	_, _ = part.Write([]byte("dir-content"))
	_ = mw.Close()
	upResp := doAuthHTTP(t, http.MethodPost, ts.URL+"/api/connections/ro-ssh/files/upload?path="+url.QueryEscape("/tmp"), srv.Token(), mw.FormDataContentType(), &buf)
	upResp.Body.Close()
	if upResp.StatusCode != http.StatusOK {
		t.Fatalf("directory upload failed: status=%d", upResp.StatusCode)
	}

	putResp := doAuthHTTP(t, http.MethodPut, ts.URL+"/api/settings", srv.Token(), "application/json",
		strings.NewReader(`{"ssh_default_timeout_sec":45,"ssh_max_timeout_sec":300,"ssh_max_output_bytes":32768,"sql_max_rows":100,"sql_max_output_bytes":65536,"idle_timeout_min":15}`))
	putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/settings failed: status=%d", putResp.StatusCode)
	}

	getResp := doAuthHTTP(t, http.MethodGet, ts.URL+"/api/settings", srv.Token(), "", nil)
	defer getResp.Body.Close()
	var gotSettings model.GuardSettings
	if getResp.StatusCode != http.StatusOK || json.NewDecoder(getResp.Body).Decode(&gotSettings) != nil ||
		gotSettings.SSHDefaultTimeoutSec != 45 || gotSettings.SQLMaxRows != 100 || gotSettings.IdleTimeoutMin != 15 {
		t.Fatalf("unexpected settings: status=%d settings=%+v", getResp.StatusCode, gotSettings)
	}
}
