package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/EiloPike/Tunno/internal/model"
)

var sqlConnTypes = []model.ConnectionType{model.ConnClickHouse, model.ConnMySQL, model.ConnPostgres, model.ConnSQLite}

func (h *Handler) loadConnForOp(ctx context.Context, idOrAlias, source, action, cmd string, allowedTypes ...model.ConnectionType) (*model.ConnectionWithSecret, error) {
	if h.deps.Store == nil || h.deps.Connector == nil {
		return nil, errors.New("service not configured")
	}
	cws, err := h.deps.Store.GetConnectionWithSecret(idOrAlias)
	if err != nil {
		return nil, err
	}
	if len(allowedTypes) > 0 && !slices.Contains(allowedTypes, cws.Type) {
		return nil, fmt.Errorf("invalid connection type %q for %s", cws.Type, action)
	}
	effectiveConn, err := h.applyCallerACL(ctx, cws.Connection, source, action, cmd)
	if err != nil {
		return nil, err
	}
	cws.Connection = effectiveConn
	return cws, nil
}

func (h *Handler) checkGuardDecision(ctx context.Context, conn model.Connection, source, action, cmd string, decision model.CheckDecision) error {
	if decision.Allowed {
		return nil
	}
	h.auditConn(ctx, conn, source, action, cmd, "blocked", "", 0, "", decision.Reason, 0)
	return &GuardBlockedError{Reason: decision.Reason, RuleID: decision.RuleID}
}

func (h *Handler) handleExec(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Command) == "" {
		writeError(w, http.StatusBadRequest, "command is required", "BAD_REQUEST")
		return
	}
	res, err := h.ExecSSH(withRequestCaller(r), r.PathValue("id"), body.Command, body.Timeout, sourceFromRequest(r))
	if err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleSQL(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Query) == "" {
		writeError(w, http.StatusBadRequest, "query is required", "BAD_REQUEST")
		return
	}
	res, err := h.QuerySQL(withRequestCaller(r), r.PathValue("id"), body.Query, body.Limit, sourceFromRequest(r))
	if err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleSchema(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.GetSchema(withRequestCaller(r), r.PathValue("id"), q.Get("database"), q.Get("table"), sourceFromRequest(r))
	if err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleRedis(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Args []string `json:"args"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if len(body.Args) == 0 {
		writeError(w, http.StatusBadRequest, "args is required", "BAD_REQUEST")
		return
	}
	res, err := h.ExecRedis(withRequestCaller(r), r.PathValue("id"), body.Args, sourceFromRequest(r))
	if err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ExecSSH runs Guard check, SSH execution, truncation, and audit logging.
func (h *Handler) ExecSSH(ctx context.Context, idOrAlias, command string, timeoutSec int, source string) (*model.ExecResult, error) {
	cws, err := h.loadConnForOp(ctx, idOrAlias, source, "exec", command, model.ConnSSH)
	if err != nil {
		return nil, err
	}
	settings := h.getSettings()
	if timeoutSec <= 0 {
		if timeoutSec = settings.SSHDefaultTimeoutSec; timeoutSec <= 0 {
			timeoutSec = 30
		}
	}
	if settings.SSHMaxTimeoutSec > 0 && timeoutSec > settings.SSHMaxTimeoutSec {
		timeoutSec = settings.SSHMaxTimeoutSec
	}
	if h.deps.Guard != nil {
		if err := h.checkGuardDecision(ctx, cws.Connection, source, "exec", command, h.deps.Guard.CheckSSH(cws.Connection, command, h.getGuardRules())); err != nil {
			return nil, err
		}
	}
	approvalStatus, err := h.requireApproval(ctx, cws.Connection, source, "exec", command, h.isSSHWrite(cws.Connection, command))
	if err != nil {
		return nil, err
	}

	start := time.Now()
	res, err := h.deps.Connector.SSHExec(ctx, *cws, command, timeoutSec, h.bastionResolver())
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		h.auditConn(ctx, cws.Connection, source, "exec", command, "error", approvalStatus, elapsed, err.Error(), "", 0)
		return nil, err
	}
	if h.deps.Guard != nil && settings.SSHMaxOutputBytes > 0 {
		out, errOut, truncated, hint := h.deps.Guard.TruncateSSH(res.Stdout, res.Stderr, settings.SSHMaxOutputBytes)
		res.Stdout, res.Stderr = out, errOut
		if truncated {
			res.Truncated = true
			if hint != "" {
				res.Hint = hint
			}
		}
	}
	if res.DurationMs == 0 {
		res.DurationMs = elapsed
	}
	combined := res.Stdout
	if res.Stderr != "" {
		if combined != "" {
			combined += "\n--- stderr ---\n"
		}
		combined += res.Stderr
	}
	status := "success"
	if res.ExitCode != 0 {
		status = "error"
	}
	h.auditConn(ctx, cws.Connection, source, "exec", command, status, approvalStatus, res.DurationMs, combined, "", res.ExitCode)
	return res, nil
}

// QuerySQL runs Guard check, SQL query, truncation, and audit logging.
func (h *Handler) QuerySQL(ctx context.Context, idOrAlias, query string, limit int, source string) (*model.SQLResult, error) {
	cws, err := h.loadConnForOp(ctx, idOrAlias, source, "sql", query, sqlConnTypes...)
	if err != nil {
		return nil, err
	}
	settings := h.getSettings()
	maxRows := settings.SQLMaxRows
	if maxRows <= 0 {
		maxRows = 200
	}
	if limit > 0 && limit < maxRows {
		maxRows = limit
	}
	maxBytes := settings.SQLMaxOutputBytes
	if maxBytes <= 0 {
		maxBytes = 64 * 1024
	}
	if h.deps.Guard != nil {
		if err := h.checkGuardDecision(ctx, cws.Connection, source, "sql", query, h.deps.Guard.CheckSQL(cws.Connection, query, h.getGuardRules())); err != nil {
			return nil, err
		}
	}
	approvalStatus, err := h.requireApproval(ctx, cws.Connection, source, "sql", query, h.isSQLWrite(cws.Connection, query))
	if err != nil {
		return nil, err
	}

	start := time.Now()
	res, err := h.deps.Connector.SQLQuery(ctx, *cws, query, maxRows, maxBytes, h.bastionResolver())
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		h.auditConn(ctx, cws.Connection, source, "sql", query, "error", approvalStatus, elapsed, err.Error(), "", 0)
		return nil, err
	}
	if h.deps.Guard != nil {
		h.deps.Guard.TruncateSQL(res, maxRows, maxBytes)
	}
	if res.DurationMs == 0 {
		res.DurationMs = elapsed
	}
	outBytes, _ := json.Marshal(res)
	h.auditConn(ctx, cws.Connection, source, "sql", query, "success", approvalStatus, res.DurationMs, string(outBytes), "", 0)
	return res, nil
}

// GetSchema fetches SQL schema metadata and records an audit entry.
func (h *Handler) GetSchema(ctx context.Context, idOrAlias, database, table, source string) (*model.SchemaResult, error) {
	cmdDesc := fmt.Sprintf("schema database=%q table=%q", database, table)
	cws, err := h.loadConnForOp(ctx, idOrAlias, source, "schema", cmdDesc, sqlConnTypes...)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	res, err := h.deps.Connector.SQLSchema(ctx, *cws, database, table, h.bastionResolver())
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		h.auditConn(ctx, cws.Connection, source, "schema", cmdDesc, "error", "", elapsed, err.Error(), "", 0)
		return nil, err
	}
	outBytes, _ := json.Marshal(res)
	h.auditConn(ctx, cws.Connection, source, "schema", cmdDesc, "success", "", elapsed, string(outBytes), "", 0)
	return res, nil
}

// ExecRedis runs Guard check, Redis command execution, and audit logging.
func (h *Handler) ExecRedis(ctx context.Context, idOrAlias string, args []string, source string) (*model.RedisResult, error) {
	cmdStr := strings.Join(args, " ")
	cws, err := h.loadConnForOp(ctx, idOrAlias, source, "redis", cmdStr, model.ConnRedis)
	if err != nil {
		return nil, err
	}
	if h.deps.Guard != nil {
		if err := h.checkGuardDecision(ctx, cws.Connection, source, "redis", cmdStr, h.deps.Guard.CheckRedis(cws.Connection, args, h.getGuardRules())); err != nil {
			return nil, err
		}
	}
	approvalStatus, err := h.requireApproval(ctx, cws.Connection, source, "redis", cmdStr, h.isRedisWrite(cws.Connection, args))
	if err != nil {
		return nil, err
	}

	start := time.Now()
	res, err := h.deps.Connector.RedisExec(ctx, *cws, args, h.bastionResolver())
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		h.auditConn(ctx, cws.Connection, source, "redis", cmdStr, "error", approvalStatus, elapsed, err.Error(), "", 0)
		return nil, err
	}
	if res.DurationMs == 0 {
		res.DurationMs = elapsed
	}
	h.auditConn(ctx, cws.Connection, source, "redis", cmdStr, "success", approvalStatus, res.DurationMs, res.Formatted, "", 0)
	return res, nil
}

// UploadLocalFile uploads a local file to remotePath on an SSH/FTP connection (used by in-process MCP).
func (h *Handler) UploadLocalFile(ctx context.Context, idOrAlias, localPath, remotePath, source string) (int64, error) {
	cmd := fmt.Sprintf("upload %s -> %s", localPath, remotePath)
	cws, err := h.loadConnForOp(ctx, idOrAlias, source, "sftp_upload", cmd)
	if err != nil {
		return 0, err
	}
	if h.deps.Guard != nil {
		if err := h.checkGuardDecision(ctx, cws.Connection, source, "sftp_upload", cmd, h.deps.Guard.CheckFileWrite(cws.Connection, "sftp_upload", remotePath)); err != nil {
			return 0, err
		}
	}
	approvalStatus, err := h.requireApproval(ctx, cws.Connection, source, "sftp_upload", cmd, true)
	if err != nil {
		return 0, err
	}
	f, err := os.Open(localPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	start := time.Now()
	n, err := h.deps.Connector.SFTPUpload(ctx, *cws, f, remotePath, h.bastionResolver())
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		h.auditConn(ctx, cws.Connection, source, "sftp_upload", cmd, "error", approvalStatus, elapsed, err.Error(), "", 0)
		return 0, err
	}
	h.auditConn(ctx, cws.Connection, source, "sftp_upload", cmd, "success", approvalStatus, elapsed, fmt.Sprintf("uploaded %d bytes", n), "", 0)
	return n, nil
}

// DownloadToLocalFile downloads remotePath from an SSH/FTP connection to localPath (used by in-process MCP).
func (h *Handler) DownloadToLocalFile(ctx context.Context, idOrAlias, remotePath, localPath, source string) (int64, error) {
	cmd := fmt.Sprintf("download %s -> %s", remotePath, localPath)
	cws, err := h.loadConnForOp(ctx, idOrAlias, source, "sftp_download", cmd)
	if err != nil {
		return 0, err
	}
	f, err := os.Create(localPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	start := time.Now()
	n, err := h.deps.Connector.SFTPDownload(ctx, *cws, remotePath, f, h.bastionResolver())
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		h.auditConn(ctx, cws.Connection, source, "sftp_download", cmd, "error", "", elapsed, err.Error(), "", 0)
		return 0, err
	}
	h.auditConn(ctx, cws.Connection, source, "sftp_download", cmd, "success", "", elapsed, fmt.Sprintf("downloaded %d bytes", n), "", 0)
	return n, nil
}
