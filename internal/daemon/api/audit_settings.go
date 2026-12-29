package api

import (
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/Eilo-Dit/Tunno/internal/model"
	"github.com/Eilo-Dit/Tunno/internal/prompts"
)

func (h *Handler) handleListAudit(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	items, total, err := h.deps.Store.ListAuditLogs(model.AuditFilter{
		ConnectionAlias: q.Get("alias"), Status: q.Get("status"), Source: q.Get("source"),
		CallerApp: q.Get("caller_app"), Keyword: q.Get("keyword"), Limit: limit, Offset: offset,
	})
	if items == nil {
		items = []model.AuditLog{}
	}
	writeResultOrErr(w, http.StatusOK, map[string]any{"items": items, "total": total}, err)
}

func (h *Handler) handleGetAudit(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid audit id", "BAD_REQUEST")
		return
	}
	item, err := h.deps.Store.GetAuditLog(id)
	writeResultOrErr(w, http.StatusOK, item, err)
}

func (h *Handler) handleListGuardRules(w http.ResponseWriter, _ *http.Request) {
	if !h.requireStore(w) {
		return
	}
	rules, err := h.deps.Store.ListGuardRules()
	if rules == nil {
		rules = []model.GuardRule{}
	}
	writeResultOrErr(w, http.StatusOK, rules, err)
}

func (h *Handler) handleCreateGuardRule(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	var b struct {
		Scope       string `json:"scope"`
		TargetType  string `json:"target_type"`
		Pattern     string `json:"pattern"`
		Description string `json:"description"`
		Enabled     *bool  `json:"enabled"`
	}
	if !decodeBody(w, r, &b) {
		return
	}
	if b.Scope == "" {
		b.Scope = "global"
	}
	if b.TargetType == "" || b.Pattern == "" {
		writeError(w, http.StatusBadRequest, "target_type and pattern are required", "BAD_REQUEST")
		return
	}
	rule, err := h.deps.Store.CreateGuardRule(model.GuardRule{
		Scope: b.Scope, TargetType: b.TargetType, Pattern: b.Pattern,
		Description: b.Description, Enabled: b.Enabled == nil || *b.Enabled,
	})
	writeResultOrErr(w, http.StatusCreated, rule, err)
}

func (h *Handler) handleUpdateGuardRule(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	var b struct {
		Enabled     *bool   `json:"enabled"`
		Pattern     *string `json:"pattern"`
		Description *string `json:"description"`
	}
	if !decodeBody(w, r, &b) {
		return
	}
	rule, err := h.deps.Store.UpdateGuardRule(r.PathValue("id"), b.Enabled, b.Pattern, b.Description)
	writeResultOrErr(w, http.StatusOK, rule, err)
}

func (h *Handler) handleDeleteGuardRule(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	if err := h.deps.Store.DeleteGuardRule(r.PathValue("id")); err != nil {
		writeMappedError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	if h.deps.Store == nil {
		writeJSON(w, http.StatusOK, model.DefaultGuardSettings())
		return
	}
	s, err := h.deps.Store.GetSettings()
	writeResultOrErr(w, http.StatusOK, s, err)
}

func (h *Handler) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	existing, _ := h.deps.Store.GetSettings()
	var s model.GuardSettings
	if !decodeBody(w, r, &s) {
		return
	}
	if s.Theme == "" {
		s.Theme = existing.Theme
	}
	if s.CustomGroups == nil {
		s.CustomGroups = existing.CustomGroups
	}
	if s.ConnOrder == nil {
		s.ConnOrder = existing.ConnOrder
	}
	if s.ViewMode == "" {
		s.ViewMode = existing.ViewMode
	}
	if s.CallerACLRules == nil {
		s.CallerACLRules = existing.CallerACLRules
	}
	if err := h.deps.Store.SaveSettings(s); err != nil {
		writeMappedError(w, err)
		return
	}
	if s.Language != "" && h.deps.OnSetLanguage != nil {
		h.deps.OnSetLanguage(s.Language)
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) handlePatchUIPrefs(w http.ResponseWriter, r *http.Request) {
	if !h.requireStore(w) {
		return
	}
	var b struct {
		Language     *string   `json:"language"`
		Theme        *string   `json:"theme"`
		CustomGroups *[]string `json:"custom_groups"`
		ConnOrder    *[]string `json:"conn_order"`
		ViewMode     *string   `json:"view_mode"`
	}
	if !decodeBody(w, r, &b) {
		return
	}
	s, err := h.deps.Store.GetSettings()
	if err != nil {
		writeMappedError(w, err)
		return
	}
	if b.Language != nil {
		s.Language = *b.Language
	}
	if b.Theme != nil {
		s.Theme = *b.Theme
	}
	if b.CustomGroups != nil {
		s.CustomGroups = *b.CustomGroups
	}
	if b.ConnOrder != nil {
		s.ConnOrder = *b.ConnOrder
	}
	if b.ViewMode != nil {
		s.ViewMode = *b.ViewMode
	}
	if err := h.deps.Store.SaveSettings(s); err != nil {
		writeMappedError(w, err)
		return
	}
	if b.Language != nil && h.deps.OnSetLanguage != nil {
		h.deps.OnSetLanguage(s.Language)
	}
	if b.Theme != nil && h.deps.OnSetTheme != nil {
		h.deps.OnSetTheme(s.Theme == "dark")
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) handleVaultStatus(w http.ResponseWriter, _ *http.Request) {
	if h.requireStore(w) {
		writeJSON(w, http.StatusOK, h.deps.Store.VaultStatus())
	}
}

func (h *Handler) handleVaultPasswordOp(w http.ResponseWriter, r *http.Request, requireNonEmpty bool, fn func(string) error) {
	if !h.requireStore(w) {
		return
	}
	var b struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &b) {
		return
	}
	if requireNonEmpty && b.Password == "" {
		writeError(w, http.StatusBadRequest, "password is required", "BAD_REQUEST")
		return
	}
	if err := fn(b.Password); err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.deps.Store.VaultStatus())
}

func (h *Handler) handleVaultEnableMasterPassword(w http.ResponseWriter, r *http.Request) {
	h.handleVaultPasswordOp(w, r, true, h.deps.Store.EnableMasterPassword)
}
func (h *Handler) handleVaultDisableMasterPassword(w http.ResponseWriter, r *http.Request) {
	h.handleVaultPasswordOp(w, r, false, h.deps.Store.DisableMasterPassword)
}
func (h *Handler) handleVaultUnlock(w http.ResponseWriter, r *http.Request) {
	h.handleVaultPasswordOp(w, r, false, h.deps.Store.Unlock)
}
func (h *Handler) handleVaultLock(w http.ResponseWriter, _ *http.Request) {
	if !h.requireStore(w) {
		return
	}
	if err := h.deps.Store.Lock(); err != nil {
		writeMappedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.deps.Store.VaultStatus())
}

func (h *Handler) handleDaemonStatus(w http.ResponseWriter, _ *http.Request) {
	tunnels := 0
	if h.deps.Connector != nil {
		tunnels = h.deps.Connector.ActiveTunnels()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pid": os.Getpid(), "port": h.deps.Port(), "uptime_sec": int64(time.Since(h.deps.StartedAt).Seconds()),
		"active_tunnels": tunnels, "version": h.deps.Version, "data_dir": h.deps.DataDir,
	})
}

func (h *Handler) handleDaemonStop(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if h.deps.OnStop != nil {
		go func() { time.Sleep(50 * time.Millisecond); h.deps.OnStop() }()
	}
}

func (h *Handler) handleDaemonShowUI(w http.ResponseWriter, _ *http.Request) {
	if h.deps.OnShowUI != nil && h.deps.OnShowUI() {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": "native"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": false, "mode": "browser"})
}

func (h *Handler) handleDaemonSetTheme(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Theme string `json:"theme"`
	}
	if err := decodeJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "INVALID_JSON")
		return
	}
	if h.deps.OnSetTheme != nil {
		h.deps.OnSetTheme(b.Theme == "dark")
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) handleGetPrompts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"cli_prompt": prompts.CLIZeroConfigPrompt(), "mcp_prompt": prompts.MCPAutoConfigPrompt(),
		"mcp_config_stdio": prompts.MCPConfigStdio(), "mcp_config_http": prompts.MCPConfigHTTP(h.deps.Port(), h.deps.Token),
		"rule_targets": prompts.RuleTargets(),
	})
}

func (h *Handler) handleGenerateRule(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Target string `json:"target"`
		Dir    string `json:"dir"`
	}
	if !decodeBody(w, r, &b) {
		return
	}
	if b.Target == "" {
		writeError(w, http.StatusBadRequest, "target is required", "BAD_REQUEST")
		return
	}
	fullPath, content, err := prompts.WriteRule(b.Target, b.Dir)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "BAD_REQUEST")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": fullPath, "content": content})
}
