package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/EiloPike/Tunno/internal/model"
)

func (h *Handler) handleListConnections(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	q := r.URL.Query()
	conns, err := h.ListConnectionsForCaller(withRequestCaller(r), q.Get("type"), q.Get("env"), sourceFromRequest(r))
	writeResultOrErr(w, http.StatusOK, conns, err)
}

func normalizeSQLiteRequest(req *model.ConnectionUpsertRequest) {
	if req.Type == model.ConnSQLite && strings.TrimSpace(req.Host) == "" {
		req.Host = "local"
	}
}

func (h *Handler) handleCreateConnection(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	var req model.ConnectionUpsertRequest
	if !decodeBody(w, r, &req) {
		return
	}
	normalizeSQLiteRequest(&req)
	conn, err := h.deps.Store.CreateConnection(req)
	writeResultOrErr(w, http.StatusCreated, conn, err)
}

func (h *Handler) handleGetConnection(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	conn, err := h.deps.Store.GetConnection(r.PathValue("id"))
	writeResultOrErr(w, http.StatusOK, conn, err)
}

func (h *Handler) handleGetConnectionSecret(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	if src := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Source"))); src == "cli" || src == "mcp" {
		writeError(w, http.StatusForbidden, "secret reveal is only allowed from the local Web UI", "FORBIDDEN")
		return
	}
	conn, err := h.deps.Store.GetConnectionWithSecret(r.PathValue("id"))
	if err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conn.Secret)
}

func (h *Handler) handleUpdateConnection(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	var req model.ConnectionUpsertRequest
	if !decodeBody(w, r, &req) {
		return
	}
	normalizeSQLiteRequest(&req)
	conn, err := h.deps.Store.UpdateConnection(r.PathValue("id"), req)
	if err != nil {
		writeMappedError(w, err)
		return
	}
	if h.deps.Connector != nil {
		h.deps.Connector.InvalidateConnection(conn.ID)
	}
	writeJSON(w, http.StatusOK, conn)
}

func (h *Handler) handlePatchAccessMode(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	var body struct {
		AccessMode model.AccessMode `json:"access_mode"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.AccessMode != model.AccessReadOnly && body.AccessMode != model.AccessReadWrite {
		writeError(w, http.StatusBadRequest, "access_mode must be read-only or read-write", "BAD_REQUEST")
		return
	}
	conn, err := h.deps.Store.UpdateAccessMode(r.PathValue("id"), body.AccessMode)
	writeResultOrErr(w, http.StatusOK, conn, err)
}

func (h *Handler) handleDeleteConnection(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	id := r.PathValue("id")
	existing, _ := h.deps.Store.GetConnection(id)
	if err := h.deps.Store.DeleteConnection(id); err != nil {
		writeMappedError(w, err)
		return
	}
	if h.deps.Connector != nil {
		if existing != nil {
			h.deps.Connector.InvalidateConnection(existing.ID)
		} else {
			h.deps.Connector.InvalidateConnection(id)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) writeTestConnResult(w http.ResponseWriter, r *http.Request, cws model.ConnectionWithSecret) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	latency, err := h.deps.Connector.TestConnection(ctx, cws, h.bastionResolver())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "latency_ms": latency, "message": "Connected"})
}

func (h *Handler) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	if h.deps.Store == nil || h.deps.Connector == nil {
		writeError(w, http.StatusInternalServerError, "service not configured", "INTERNAL_ERROR")
		return
	}
	cws, err := h.deps.Store.GetConnectionWithSecret(r.PathValue("id"))
	if err != nil {
		writeMappedError(w, err)
		return
	}
	h.writeTestConnResult(w, r, *cws)
}

func (h *Handler) handleTestDraftConnection(w http.ResponseWriter, r *http.Request) {
	if h.deps.Connector == nil {
		writeError(w, http.StatusInternalServerError, "connector not configured", "INTERNAL_ERROR")
		return
	}
	var req model.ConnectionUpsertRequest
	if !decodeBody(w, r, &req) {
		return
	}
	normalizeSQLiteRequest(&req)
	cws := model.ConnectionWithSecret{
		Connection: model.Connection{
			Alias: req.Alias, Type: req.Type, Env: req.Env, AccessMode: req.AccessMode,
			Host: req.Host, Port: req.Port, Username: req.Username, DatabaseName: req.DatabaseName,
			BastionID: req.BastionID, Options: req.Options, Description: req.Description,
		},
	}
	if req.Secret != nil {
		cws.Secret = *req.Secret
	}
	h.writeTestConnResult(w, r, cws)
}
