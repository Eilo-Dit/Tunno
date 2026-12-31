package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/EiloPike/Tunno/internal/calleracl"
	"github.com/EiloPike/Tunno/internal/model"
)

// CallerDeniedError represents a request blocked by Live Caller Access Control.
type CallerDeniedError struct{ Reason string }

func (e *CallerDeniedError) Error() string {
	if e.Reason != "" {
		return e.Reason
	}
	return "access denied by caller ACL"
}

func (h *Handler) applyCallerACL(ctx context.Context, conn model.Connection, source, action, cmd string) (model.Connection, error) {
	if h.deps.CallerACL == nil || (source != "cli" && source != "mcp") {
		return conn, nil
	}
	ci := calleracl.NormalizeInfo(CallerFromContext(ctx), source)
	h.deps.CallerACL.RecordActivity(ci, source, conn.Alias, cmd)

	mode, paused := h.deps.CallerACL.Evaluate(ci, conn.ID)
	if paused || mode == model.CallerACLDeny {
		reason := "access denied by caller ACL"
		if paused {
			reason = "access denied by caller ACL (caller paused)"
		}
		h.auditConn(WithCaller(ctx, ci), conn, source, action, cmd, "blocked", "", 0, "", reason, 0)
		return conn, &CallerDeniedError{Reason: reason}
	}
	switch mode {
	case model.CallerACLReadOnly:
		conn.AccessMode = model.AccessReadOnly
	case model.CallerACLReadWrite:
		conn.AccessMode = model.AccessReadWrite
	}
	return conn, nil
}

// ListConnectionsForCaller lists connections and filters out denied/paused ones for cli/mcp callers.
func (h *Handler) ListConnectionsForCaller(ctx context.Context, typeFilter, envFilter, source string) ([]model.Connection, error) {
	if h.deps.Store == nil {
		return nil, errors.New("store not configured")
	}
	conns, err := h.deps.Store.ListConnections(typeFilter, envFilter)
	if err != nil {
		return nil, err
	}
	if conns == nil {
		conns = []model.Connection{}
	}
	if h.deps.CallerACL != nil && (source == "cli" || source == "mcp") {
		ci := calleracl.NormalizeInfo(CallerFromContext(ctx), source)
		h.deps.CallerACL.RecordActivity(ci, source, "", "list")
		filtered := make([]model.Connection, 0, len(conns))
		for _, c := range conns {
			if mode, paused := h.deps.CallerACL.Evaluate(ci, c.ID); !paused && mode != model.CallerACLDeny {
				filtered = append(filtered, c)
			}
		}
		conns = filtered
	}
	return conns, nil
}

func (h *Handler) requireCallerACL(w http.ResponseWriter) bool {
	if h.deps.CallerACL == nil {
		writeError(w, http.StatusInternalServerError, "caller ACL manager not configured", "INTERNAL_ERROR")
		return false
	}
	return true
}

func (h *Handler) handleListCallers(w http.ResponseWriter, r *http.Request) {
	if h.deps.CallerACL == nil {
		writeJSON(w, http.StatusOK, map[string]any{"callers": []model.ActiveCaller{}, "rules": []model.CallerACLRule{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"callers": h.deps.CallerACL.ListCallers(), "rules": h.deps.CallerACL.ListRules()})
}

func (h *Handler) handlePutCallerACL(w http.ResponseWriter, r *http.Request) {
	if !h.requireCallerACL(w) {
		return
	}
	var body struct {
		CallerKey    string              `json:"caller_key"`
		ConnectionID string              `json:"connection_id"`
		Mode         model.CallerACLMode `json:"mode"`
		Persist      bool                `json:"persist"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	body.CallerKey = strings.TrimSpace(body.CallerKey)
	if body.CallerKey == "" {
		writeError(w, http.StatusBadRequest, "caller_key is required", "BAD_REQUEST")
		return
	}
	switch body.Mode {
	case model.CallerACLInherit, model.CallerACLReadOnly, model.CallerACLReadWrite, model.CallerACLDeny:
	default:
		writeError(w, http.StatusBadRequest, "mode must be inherit, read-only, read-write, or deny", "BAD_REQUEST")
		return
	}
	h.deps.CallerACL.SetRule(model.CallerACLRule{
		CallerKey: body.CallerKey, ConnectionID: body.ConnectionID, Mode: body.Mode, Persist: body.Persist,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rules": h.deps.CallerACL.ListRules()})
}

func (h *Handler) handlePauseCaller(w http.ResponseWriter, r *http.Request) {
	if !h.requireCallerACL(w) {
		return
	}
	var body struct {
		CallerKey string `json:"caller_key"`
		Paused    bool   `json:"paused"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	body.CallerKey = strings.TrimSpace(body.CallerKey)
	if body.CallerKey == "" {
		writeError(w, http.StatusBadRequest, "caller_key is required", "BAD_REQUEST")
		return
	}
	h.deps.CallerACL.SetPaused(body.CallerKey, body.Paused)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "callers": h.deps.CallerACL.ListCallers()})
}

func (h *Handler) handleDeleteCallerACL(w http.ResponseWriter, r *http.Request) {
	if !h.requireCallerACL(w) {
		return
	}
	callerKey := strings.TrimSpace(r.URL.Query().Get("caller_key"))
	if callerKey == "" {
		writeError(w, http.StatusBadRequest, "caller_key query parameter is required", "BAD_REQUEST")
		return
	}
	h.deps.CallerACL.DeleteRule(callerKey, strings.TrimSpace(r.URL.Query().Get("connection_id")))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rules": h.deps.CallerACL.ListRules()})
}
