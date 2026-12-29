package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Eilo-Dit/Tunno/internal/approval"
	"github.com/Eilo-Dit/Tunno/internal/caller"
	"github.com/Eilo-Dit/Tunno/internal/model"
)

type callerCtxKey struct{}

// WithCaller attaches caller attribution info to ctx.
func WithCaller(ctx context.Context, info caller.Info) context.Context {
	return context.WithValue(ctx, callerCtxKey{}, info)
}

// CallerFromContext retrieves caller attribution info from ctx.
func CallerFromContext(ctx context.Context) caller.Info {
	if ctx != nil {
		if v, ok := ctx.Value(callerCtxKey{}).(caller.Info); ok {
			return v
		}
	}
	return caller.Info{}
}

func withRequestCaller(r *http.Request) context.Context {
	if r == nil {
		return context.Background()
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(r.Header.Get("X-Caller-Pid")))
	info := caller.Info{
		App:  strings.TrimSpace(r.Header.Get("X-Caller-App")),
		Path: strings.TrimSpace(r.Header.Get("X-Caller-Path")),
		PID:  pid,
		Cwd:  strings.TrimSpace(r.Header.Get("X-Caller-Cwd")),
	}
	if info.App == "" && info.Path == "" && info.Cwd == "" && info.PID == 0 {
		return r.Context()
	}
	return WithCaller(r.Context(), info)
}

// ApprovalError represents a rejected or timed-out execution approval.
type ApprovalError struct{ Err error }

func (e *ApprovalError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return "execution approval failed"
}

func (e *ApprovalError) Unwrap() error { return e.Err }

func (h *Handler) requireApproval(ctx context.Context, conn model.Connection, source, action, command string, isWrite bool) (string, error) {
	if h.deps.Approval == nil || (source != "cli" && source != "mcp") {
		return "", nil
	}
	settings := h.getSettings()
	policy := approval.ResolvePolicy(conn, settings.DefaultApprovalPolicy)
	if policy == model.ApprovalAuto || (policy != model.ApprovalAlways && !isWrite) {
		return "auto", nil
	}
	ci := CallerFromContext(ctx)
	if ci.App == "" {
		if source == "mcp" {
			ci.App = "MCP Client"
		} else {
			ci.App = "CLI"
		}
	}
	timeoutSec := settings.ApprovalTimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 60
	}
	req := model.PendingApproval{
		ConnectionID: conn.ID, ConnectionAlias: conn.Alias, ConnectionType: string(conn.Type),
		ConnectionEnv: string(conn.Env), AccessMode: string(conn.AccessMode),
		Source: source, Action: action, Command: command, IsWrite: isWrite,
		CallerApp: ci.App, CallerPath: ci.Path, CallerPID: ci.PID, CallerCwd: ci.Cwd,
	}
	approvalStatus, err := h.deps.Approval.Request(ctx, req, time.Duration(timeoutSec)*time.Second)
	if err != nil {
		statusStr, reason := "denied", "execution denied by user"
		if errors.Is(err, approval.ErrTimeout) {
			statusStr, reason = "timeout", fmt.Sprintf("execution approval timed out after %ds", timeoutSec)
		} else if errors.Is(err, context.Canceled) {
			reason = "execution canceled while awaiting approval"
		}
		h.auditConn(ctx, conn, source, action, command, "blocked", statusStr, 0, "", reason, 0)
		return statusStr, &ApprovalError{Err: err}
	}
	return approvalStatus, nil
}

func readOnlyConn(conn model.Connection) model.Connection {
	conn.AccessMode = model.AccessReadOnly
	return conn
}

func (h *Handler) isSSHWrite(conn model.Connection, command string) bool {
	return h.deps.Guard == nil || !h.deps.Guard.CheckSSH(readOnlyConn(conn), command, nil).Allowed
}

func (h *Handler) isSQLWrite(conn model.Connection, query string) bool {
	return h.deps.Guard == nil || !h.deps.Guard.CheckSQL(readOnlyConn(conn), query, nil).Allowed
}

func (h *Handler) isRedisWrite(conn model.Connection, args []string) bool {
	return h.deps.Guard == nil || !h.deps.Guard.CheckRedis(readOnlyConn(conn), args, nil).Allowed
}

// recordAuditWithCaller populates CallerApp/CallerPath/CallerCwd from ctx before persisting.
func (h *Handler) recordAuditWithCaller(ctx context.Context, entry model.AuditLog) {
	ci := CallerFromContext(ctx)
	if entry.CallerApp == "" {
		entry.CallerApp = ci.App
	}
	if entry.CallerPath == "" {
		entry.CallerPath = ci.Path
	}
	if entry.CallerCwd == "" {
		entry.CallerCwd = ci.Cwd
	}
	h.recordAudit(entry)
}

// --- Approval & SSE HTTP Endpoints ---

func (h *Handler) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported", "INTERNAL_ERROR")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	pending := []model.PendingApproval{}
	if h.deps.Approval != nil {
		pending = h.deps.Approval.ListPending()
	}
	initPayload, _ := json.Marshal(map[string]any{"pending": pending})
	fmt.Fprintf(w, "event: connected\ndata: %s\n\n", initPayload)
	flusher.Flush()

	if h.deps.Approval == nil && h.deps.CallerACL == nil {
		<-r.Context().Done()
		return
	}

	var approvalCh <-chan approval.Event
	if h.deps.Approval != nil {
		ch, unsub := h.deps.Approval.Subscribe()
		defer unsub()
		approvalCh = ch
	}
	var callerCh <-chan struct{}
	if h.deps.CallerACL != nil {
		ch, unsub := h.deps.CallerACL.Subscribe()
		defer unsub()
		callerCh = ch
	}

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case ev, ok := <-approvalCh:
			if !ok {
				approvalCh = nil
				if callerCh == nil {
					return
				}
				continue
			}
			if b, err := json.Marshal(ev); err == nil {
				fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
				flusher.Flush()
			}
		case _, ok := <-callerCh:
			if !ok {
				callerCh = nil
				if approvalCh == nil {
					return
				}
				continue
			}
			fmt.Fprint(w, "event: caller_updated\ndata: {}\n\n")
			flusher.Flush()
		}
	}
}

func (h *Handler) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	if h.deps.Approval == nil {
		writeJSON(w, http.StatusOK, []model.PendingApproval{})
		return
	}
	writeJSON(w, http.StatusOK, h.deps.Approval.ListPending())
}

func (h *Handler) handleResolveApproval(w http.ResponseWriter, r *http.Request) {
	if h.deps.Approval == nil {
		writeError(w, http.StatusNotFound, "approval manager not configured", "NOT_FOUND")
		return
	}
	id := r.PathValue("id")
	var body struct {
		Decision model.ApprovalDecision `json:"decision"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	switch body.Decision {
	case model.DecisionApproveOnce, model.DecisionApproveSession, model.DecisionDeny:
	default:
		writeError(w, http.StatusBadRequest, "invalid decision (expected approve_once, approve_session, or deny)", "BAD_REQUEST")
		return
	}
	if err := h.deps.Approval.Resolve(id, body.Decision); err != nil {
		writeError(w, http.StatusNotFound, "approval request not found or already resolved", "NOT_FOUND")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "decision": body.Decision})
}

func (h *Handler) handleDaemonSetLanguage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Language string `json:"language"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "INVALID_JSON")
		return
	}
	if h.deps.OnSetLanguage != nil {
		h.deps.OnSetLanguage(body.Language)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
