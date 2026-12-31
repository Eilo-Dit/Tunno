package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/EiloPike/Tunno/internal/caller"
	"github.com/EiloPike/Tunno/internal/model"
)

type APIError struct {
	StatusCode int
	Message    string `json:"error"`
	Code       string `json:"code"`
	Reason     string `json:"reason"`
}

func (e *APIError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("%s (%s)", e.Message, e.Reason)
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("daemon returned HTTP %d", e.StatusCode)
}

type DaemonStatusResponse struct {
	PID           int    `json:"pid"`
	Port          int    `json:"port"`
	UptimeSec     int64  `json:"uptime_sec"`
	ActiveTunnels int    `json:"active_tunnels"`
	Version       string `json:"version"`
	DataDir       string `json:"data_dir"`
}

type Client struct {
	baseURL, token, source string
	callerInfo             caller.Info
	httpClient             *http.Client
}

func NewClient(baseURL, token, source string) *Client {
	if source == "" {
		source = "cli"
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"), token: token, source: source,
		callerInfo: caller.Detect(), httpClient: &http.Client{Timeout: 10 * time.Minute, Transport: localHTTPTransport},
	}
}

func (c *Client) SetCallerApp(app string) {
	if app = strings.TrimSpace(app); app != "" {
		c.callerInfo.App = app
	}
}

func Connect(ctx context.Context, dataDir, source string) (*Client, error) {
	st, err := EnsureRunning(ctx, dataDir)
	if err != nil {
		return nil, err
	}
	return NewClient(fmt.Sprintf("http://127.0.0.1:%d", st.Port), st.Token, source), nil
}

func (c *Client) BaseURL() string { return c.baseURL }
func (c *Client) Token() string   { return c.token }

func (c *Client) doHTTP(ctx context.Context, method, ep, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+ep, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Source", c.source)
	for k, v := range map[string]string{
		"X-Caller-App": c.callerInfo.App, "X-Caller-Path": c.callerInfo.Path, "X-Caller-Cwd": c.callerInfo.Cwd,
	} {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	if c.callerInfo.PID > 0 {
		req.Header.Set("X-Caller-Pid", strconv.Itoa(c.callerInfo.PID))
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		apiErr := &APIError{StatusCode: resp.StatusCode}
		if json.Unmarshal(raw, apiErr) != nil || apiErr.Message == "" {
			apiErr.Message = strings.TrimSpace(string(raw))
		}
		return nil, apiErr
	}
	return resp, nil
}

func (c *Client) doJSON(ctx context.Context, method, ep string, reqBody, respBody any) error {
	var body io.Reader
	ct := ""
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		body, ct = bytes.NewReader(b), "application/json"
	}
	resp, err := c.doHTTP(ctx, method, ep, ct, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if respBody != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(resp.Body).Decode(respBody); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func doJSONResult[T any](c *Client, ctx context.Context, method, ep string, reqBody any) (*T, error) {
	var out T
	if err := c.doJSON(ctx, method, ep, reqBody, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func withQuery(ep string, kv ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	if enc := q.Encode(); enc != "" {
		return ep + "?" + enc
	}
	return ep
}

func connEP(alias, suffix string) string {
	return fmt.Sprintf("/api/connections/%s/%s", url.PathEscape(alias), suffix)
}

func (c *Client) ListConnections(ctx context.Context, typeFilter, envFilter string) ([]model.Connection, error) {
	var out []model.Connection
	return out, c.doJSON(ctx, http.MethodGet, withQuery("/api/connections", "type", typeFilter, "env", envFilter), nil, &out)
}

func (c *Client) SSHExec(ctx context.Context, alias, command string, timeoutSec int) (*model.ExecResult, error) {
	p := map[string]any{"command": command}
	if timeoutSec > 0 {
		p["timeout"] = timeoutSec
	}
	return doJSONResult[model.ExecResult](c, ctx, http.MethodPost, connEP(alias, "exec"), p)
}

func (c *Client) SFTPUpload(ctx context.Context, alias, localPath, remotePath string) (int64, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, err := mw.CreateFormFile("file", filepath.Base(localPath))
		if err == nil {
			_, err = io.Copy(part, f)
		}
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
	}()

	resp, err := c.doHTTP(ctx, http.MethodPost, withQuery(connEP(alias, "files/upload"), "path", remotePath, "exact", "1"), mw.FormDataContentType(), pr)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	var res struct {
		Uploaded []struct{ Bytes int64 } `json:"uploaded"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return 0, err
	}
	var total int64
	for _, u := range res.Uploaded {
		total += u.Bytes
	}
	return total, nil
}

func (c *Client) SFTPDownload(ctx context.Context, alias, remotePath, localPath string) (int64, error) {
	resp, err := c.doHTTP(ctx, http.MethodGet, withQuery(connEP(alias, "files/download"), "path", remotePath), "", nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if dir := filepath.Dir(localPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return 0, err
		}
	}
	f, err := os.Create(localPath)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(f, resp.Body)
	if closeErr := f.Close(); copyErr == nil {
		return n, closeErr
	}
	return n, copyErr
}

func (c *Client) SQLQuery(ctx context.Context, alias, query string, limit int) (*model.SQLResult, error) {
	p := map[string]any{"query": query}
	if limit > 0 {
		p["limit"] = limit
	}
	return doJSONResult[model.SQLResult](c, ctx, http.MethodPost, connEP(alias, "sql"), p)
}

func (c *Client) SQLSchema(ctx context.Context, alias, database, table string) (*model.SchemaResult, error) {
	return doJSONResult[model.SchemaResult](c, ctx, http.MethodGet, withQuery(connEP(alias, "schema"), "database", database, "table", table), nil)
}

func (c *Client) RedisExec(ctx context.Context, alias string, args []string) (*model.RedisResult, error) {
	return doJSONResult[model.RedisResult](c, ctx, http.MethodPost, connEP(alias, "redis"), map[string]any{"args": args})
}

func (c *Client) DaemonStatus(ctx context.Context) (*DaemonStatusResponse, error) {
	return doJSONResult[DaemonStatusResponse](c, ctx, http.MethodGet, "/api/daemon/status", nil)
}

func (c *Client) DaemonStop(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/api/daemon/stop", nil, nil)
}

func (c *Client) ShowUI(ctx context.Context) (bool, error) {
	out, err := doJSONResult[struct{ OK bool }](c, ctx, http.MethodPost, "/api/daemon/show-ui", nil)
	return out != nil && out.OK, err
}

func (c *Client) VaultStatus(ctx context.Context) (*model.VaultStatus, error) {
	return doJSONResult[model.VaultStatus](c, ctx, http.MethodGet, "/api/vault/status", nil)
}

func (c *Client) VaultUnlock(ctx context.Context, password string) (*model.VaultStatus, error) {
	return doJSONResult[model.VaultStatus](c, ctx, http.MethodPost, "/api/vault/unlock", map[string]string{"password": password})
}

// MCPBackendAdapter adapts *Client to the internal/mcp.Backend interface for stdio MCP mode.
type MCPBackendAdapter struct{ *Client }

func (a *MCPBackendAdapter) ListConnections(ctx context.Context, connType string) ([]model.Connection, error) {
	return a.Client.ListConnections(ctx, connType, "")
}
func (a *MCPBackendAdapter) SSHUpload(ctx context.Context, alias, localPath, remotePath string) (int64, error) {
	return a.Client.SFTPUpload(ctx, alias, localPath, remotePath)
}
func (a *MCPBackendAdapter) SSHDownload(ctx context.Context, alias, remotePath, localPath string) (int64, error) {
	return a.Client.SFTPDownload(ctx, alias, remotePath, localPath)
}
