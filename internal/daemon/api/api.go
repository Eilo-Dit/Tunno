package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Eilo-Dit/Tunno/internal/approval"
	"github.com/Eilo-Dit/Tunno/internal/calleracl"
	"github.com/Eilo-Dit/Tunno/internal/model"
)

type GuardBlockedError struct{ Reason, RuleID string }

func (e *GuardBlockedError) Error() string {
	if e.Reason != "" {
		return "blocked by guard: " + e.Reason
	}
	return "blocked by guard"
}

type Deps struct {
	Store         model.Store
	Guard         model.Guard
	Connector     model.ConnectorManager
	Approval      *approval.Manager
	CallerACL     *calleracl.Manager
	Version       string
	DataDir       string
	Token         string
	Port          func() int
	StartedAt     time.Time
	OnWSOpen      func()
	OnWSClose     func()
	OnStop        func()
	OnShowUI      func() bool
	OnSetTheme    func(isDark bool)
	OnSetLanguage func(lang string)
}

type Handler struct {
	deps       Deps
	ptyMu      sync.RWMutex
	activePTYs map[string]chan []byte
}

func NewHandler(deps Deps) *Handler {
	if deps.Version == "" {
		deps.Version = "0.1.0"
	}
	if deps.StartedAt.IsZero() {
		deps.StartedAt = time.Now()
	}
	if deps.Port == nil {
		deps.Port = func() int { return 0 }
	}
	return &Handler{deps: deps, activePTYs: map[string]chan []byte{}}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /health":                                  h.handleHealth,
		"GET /api/connections":                         h.handleListConnections,
		"POST /api/connections":                        h.handleCreateConnection,
		"POST /api/connections/test-draft":             h.handleTestDraftConnection,
		"GET /api/connections/{id}":                    h.handleGetConnection,
		"GET /api/connections/{id}/secret":             h.handleGetConnectionSecret,
		"PUT /api/connections/{id}":                    h.handleUpdateConnection,
		"PATCH /api/connections/{id}/access-mode":      h.handlePatchAccessMode,
		"DELETE /api/connections/{id}":                 h.handleDeleteConnection,
		"POST /api/connections/{id}/test":              h.handleTestConnection,
		"POST /api/connections/{id}/exec":              h.handleExec,
		"POST /api/connections/{id}/sql":               h.handleSQL,
		"GET /api/connections/{id}/schema":             h.handleSchema,
		"POST /api/connections/{id}/redis":             h.handleRedis,
		"GET /api/connections/{id}/terminal":           h.handleTerminal,
		"GET /api/connections/{id}/files":              h.handleFilesList,
		"POST /api/connections/{id}/files/upload":      h.handleFilesUpload,
		"GET /api/connections/{id}/files/download":     h.handleFilesDownload,
		"GET /api/connections/{id}/files/content":      h.handleFilesReadContent,
		"PUT /api/connections/{id}/files/content":      h.handleFilesWriteContent,
		"POST /api/connections/{id}/files/mkdir":       h.handleFilesMkdir,
		"POST /api/connections/{id}/files/rename":      h.handleFilesRename,
		"POST /api/connections/{id}/files/delete":      h.handleFilesDelete,
		"POST /api/connections/{id}/files/chmod":       h.handleFilesChmod,
		"GET /api/audit":                               h.handleListAudit,
		"GET /api/audit/{id}":                          h.handleGetAudit,
		"GET /api/guard-rules":                         h.handleListGuardRules,
		"POST /api/guard-rules":                        h.handleCreateGuardRule,
		"PATCH /api/guard-rules/{id}":                  h.handleUpdateGuardRule,
		"DELETE /api/guard-rules/{id}":                 h.handleDeleteGuardRule,
		"GET /api/settings":                            h.handleGetSettings,
		"PUT /api/settings":                            h.handlePutSettings,
		"PATCH /api/settings/ui":                       h.handlePatchUIPrefs,
		"GET /api/vault/status":                        h.handleVaultStatus,
		"POST /api/vault/master-password/enable":       h.handleVaultEnableMasterPassword,
		"POST /api/vault/master-password/disable":      h.handleVaultDisableMasterPassword,
		"POST /api/vault/lock":                         h.handleVaultLock,
		"POST /api/vault/unlock":                       h.handleVaultUnlock,
		"GET /api/daemon/status":                       h.handleDaemonStatus,
		"POST /api/daemon/stop":                        h.handleDaemonStop,
		"POST /api/daemon/show-ui":                     h.handleDaemonShowUI,
		"POST /api/daemon/theme":                       h.handleDaemonSetTheme,
		"POST /api/daemon/language":                    h.handleDaemonSetLanguage,
		"GET /api/events":                              h.handleEventsSSE,
		"GET /api/approvals":                           h.handleListApprovals,
		"POST /api/approvals/{id}/resolve":             h.handleResolveApproval,
		"GET /api/callers":                             h.handleListCallers,
		"PUT /api/callers/acl":                         h.handlePutCallerACL,
		"POST /api/callers/pause":                      h.handlePauseCaller,
		"DELETE /api/callers/acl":                      h.handleDeleteCallerACL,
		"GET /api/prompts":                             h.handleGetPrompts,
		"POST /api/prompts/generate-rule":              h.handleGenerateRule,
		"POST /api/transfer/export":                    h.handleTransferExport,
		"POST /api/transfer/import":                    h.handleTransferImport,
	} {
		mux.HandleFunc(pattern, fn)
	}
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	tunnels := 0
	if h.deps.Connector != nil {
		tunnels = h.deps.Connector.ActiveTunnels()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "pid": os.Getpid(), "uptime_sec": int64(time.Since(h.deps.StartedAt).Seconds()),
		"active_tunnels": tunnels, "port": h.deps.Port(),
	})
}

func (h *Handler) requireStore(w http.ResponseWriter) bool {
	if h.deps.Store == nil {
		writeError(w, http.StatusInternalServerError, "store not configured", "INTERNAL_ERROR")
		return false
	}
	return true
}

func (h *Handler) bastionResolver() func(id string) (*model.ConnectionWithSecret, error) {
	return func(id string) (*model.ConnectionWithSecret, error) {
		if h.deps.Store == nil {
			return nil, errors.New("store not configured")
		}
		return h.deps.Store.GetConnectionWithSecret(id)
	}
}

func (h *Handler) getSettings() model.GuardSettings {
	if h.deps.Store != nil {
		if s, err := h.deps.Store.GetSettings(); err == nil {
			return s
		}
	}
	return model.DefaultGuardSettings()
}

func (h *Handler) getGuardRules() []model.GuardRule {
	if h.deps.Store == nil {
		return nil
	}
	rules, _ := h.deps.Store.ListGuardRules()
	return rules
}

func (h *Handler) recordAudit(entry model.AuditLog) {
	if h.deps.Store == nil {
		return
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if entry.OutputPreview == "" && entry.OutputFull != "" {
		entry.OutputPreview = entry.OutputFull[:min(len(entry.OutputFull), 4096)]
	}
	_, _ = h.deps.Store.InsertAuditLog(entry)
}

func (h *Handler) auditConn(ctx context.Context, conn model.Connection, source, action, cmd, status, approvalStatus string, durMs int64, out, reason string, exitCode int) {
	h.recordAuditWithCaller(ctx, model.AuditLog{
		ConnectionID: conn.ID, ConnectionAlias: conn.Alias, ConnectionType: string(conn.Type),
		Source: source, Action: action, Command: cmd, Status: status,
		ApprovalStatus: approvalStatus, DurationMs: durMs, OutputFull: out, BlockReason: reason, ExitCode: exitCode,
	})
}

func sourceFromRequest(r *http.Request) string {
	s := strings.TrimSpace(r.Header.Get("X-Source"))
	if s == "" {
		s = strings.TrimSpace(r.URL.Query().Get("source"))
	}
	switch strings.ToLower(s) {
	case "cli", "mcp", "web":
		return strings.ToLower(s)
	default:
		return "web"
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg, code string) {
	resp := map[string]any{"error": msg}
	if code != "" {
		resp["code"] = code
	}
	writeJSON(w, status, resp)
}

func writeMappedError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var callerDeniedErr *CallerDeniedError
	if errors.As(err, &callerDeniedErr) {
		writeError(w, http.StatusForbidden, callerDeniedErr.Error(), "CALLER_ACCESS_DENIED")
		return
	}
	var guardErr *GuardBlockedError
	if errors.As(err, &guardErr) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "command blocked by guard: " + guardErr.Reason, "code": "GUARD_BLOCKED", "reason": guardErr.Reason})
		return
	}
	var approvalErr *ApprovalError
	if errors.As(err, &approvalErr) {
		if errors.Is(err, approval.ErrTimeout) {
			writeError(w, http.StatusRequestTimeout, approvalErr.Error(), "APPROVAL_TIMEOUT")
		} else {
			writeError(w, http.StatusForbidden, approvalErr.Error(), "APPROVAL_DENIED")
		}
		return
	}
	msg, lower := err.Error(), strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "vault is locked") || strings.Contains(lower, "vault locked"):
		writeError(w, http.StatusLocked, msg, "VAULT_LOCKED")
	case strings.Contains(lower, "not found") || strings.Contains(lower, "no rows"):
		writeError(w, http.StatusNotFound, msg, "NOT_FOUND")
	case strings.Contains(lower, "already exists") || strings.Contains(lower, "unique constraint"):
		writeError(w, http.StatusConflict, msg, "CONFLICT")
	case strings.Contains(lower, "invalid") || strings.Contains(lower, "required") || strings.Contains(lower, "cycle") || strings.Contains(lower, "too deep"):
		writeError(w, http.StatusBadRequest, msg, "BAD_REQUEST")
	case strings.Contains(lower, "incorrect password") || strings.Contains(lower, "wrong password") || strings.Contains(lower, "invalid password"):
		writeError(w, http.StatusUnauthorized, msg, "INVALID_PASSWORD")
	default:
		writeError(w, http.StatusInternalServerError, msg, "INTERNAL_ERROR")
	}
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body is required")
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(dst); err != nil {
		return errors.New("invalid JSON body: " + err.Error())
	}
	return nil
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := decodeJSON(r, dst); err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "BAD_REQUEST")
		return false
	}
	return true
}

func writeResultOrErr(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, status, v)
}
